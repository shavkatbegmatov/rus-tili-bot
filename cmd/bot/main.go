package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/alert"
	"rus_tili_bot/internal/bot"
	"rus_tili_bot/internal/config"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/offsite"
	"rus_tili_bot/internal/telegram"
	"rus_tili_bot/internal/version"
	"rus_tili_bot/internal/webapi"
)

func main() {
	os.Exit(run())
}

// run starts the bot and returns the process exit code: 0 after a normal shutdown, 1 when it
// could not start or the HTTP server failed. Returning instead of calling os.Exit lets deferred
// cleanup (closing the database) run on every path.
func run() int {
	baseLog := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(baseLog)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("config load failed", "err", err)
		return 1
	}
	tgClient := telegram.NewClient(cfg.TelegramBotToken)
	if notifier := newAlertNotifier(cfg, tgClient, baseLog); notifier != nil {
		// Deferred first, so it runs last: errors logged while shutting down are still sent.
		defer notifier.Close(5 * time.Second)
		logger = slog.New(alert.NewHandler(baseLog, notifier))
		logger.Info("error alerts to admins enabled", "admins", len(cfg.AdminTelegramIDs))
	}
	if cfg.WebhookSecretGenerated {
		logger.Warn("TELEGRAM_WEBHOOK_SECRET is empty: generated a random secret for this process")
	}

	store, err := db.Open(cfg.DataDir)
	if err != nil {
		logger.Error("open sqlite store failed", "err", err)
		return 1
	}
	defer store.Close()

	catalog, err := curriculum.Load()
	if err != nil {
		logger.Error("load embedded curriculum failed", "err", err)
		return 1
	}

	geminiClient := ai.NewClient(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiTTSModel, cfg.GeminiTTSVoice)
	ttsCache, err := ai.NewTTSCache(cfg.DataDir, geminiClient)
	if err != nil {
		logger.Error("init tts cache failed", "err", err)
		return 1
	}
	ttsCache.SetMaxBytes(int64(cfg.TTSCacheMaxMB) << 20)
	piperTTS := ai.NewPiperTTS(cfg.PiperBin, cfg.PiperModel)
	ttsCache.SetLocalFallback(piperTTS)
	logger.Info("tts initialized", "gemini_enabled", geminiClient.IsEnabled(), "piper_enabled", piperTTS.IsEnabled())

	offsiteSinks, err := buildOffsiteSinks(cfg, tgClient, logger)
	if err != nil {
		logger.Error("offsite backup config failed", "err", err)
		return 1
	}
	router := bot.NewRouter(
		tgClient,
		store,
		catalog,
		geminiClient,
		ttsCache,
		cfg.WebAppURL,
		cfg.AIDailyLimit,
		cfg.WorkerCount,
		logger,
	)
	router.SetAdmins(cfg.AdminTelegramIDs)

	srv := webapi.NewServer(
		cfg.HTTPAddr,
		cfg.TelegramBotToken,
		cfg.TelegramWebhookSecret,
		cfg.DevMode,
		cfg.AIDailyLimit,
		store,
		catalog,
		geminiClient,
		ttsCache,
		router,
		logger,
	)
	// Bind the port before talking to Telegram, so an instance that cannot serve does not
	// change the webhook or start polling.
	if err := srv.Listen(); err != nil {
		logger.Error("http listen failed", "addr", cfg.HTTPAddr, "err", err)
		return 1
	}

	rootCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	router.StartWorkers(rootCtx)
	if piperTTS.IsEnabled() {
		warm := make([]string, 0, 60)
		for _, w := range catalog.VocabByLevel["A1"] {
			warm = append(warm, w.Ru)
			if len(warm) >= 45 {
				break
			}
		}
		for _, l := range catalog.LessonsByLevel["A1"] {
			for _, p := range l.PracticePhrases {
				warm = append(warm, p.Ru)
				if len(warm) >= 60 {
					break
				}
			}
			if len(warm) >= 60 {
				break
			}
		}
		go ttsCache.WarmupLocal(rootCtx, warm, logger)
	}

	if cfg.BackupIntervalHours > 0 {
		backupDir := filepath.Join(cfg.DataDir, "backups")
		var afterCheck func(context.Context)
		names := make([]string, 0, len(offsiteSinks))
		for _, s := range offsiteSinks {
			names = append(names, s.Name())
		}
		if len(offsiteSinks) > 0 {
			syncer := offsite.NewSyncer(backupDir, offsiteSinks, logger)
			afterCheck = func(ctx context.Context) { _ = syncer.Sync(ctx) }
		}
		go store.RunBackups(rootCtx, backupDir, time.Duration(cfg.BackupIntervalHours)*time.Hour, cfg.BackupKeep, logger, afterCheck)
		logger.Info("database backups enabled", "dir", backupDir, "every_hours", cfg.BackupIntervalHours, "keep", cfg.BackupKeep, "offsite", names)
		if len(offsiteSinks) == 0 {
			logger.Warn("database backups stay on this server only: set BACKUP_S3_* or BACKUP_TELEGRAM_CHAT_ID to copy them off it")
		}
	} else {
		logger.Warn("database backups are disabled (BACKUP_INTERVAL_HOURS=0)")
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Start(); err != nil {
			errCh <- err
		}
	}()

	if tgClient.IsConfigured() {
		meCtx, cancel := context.WithTimeout(rootCtx, 10*time.Second)
		me, err := tgClient.GetMe(meCtx)
		cancel()
		if err != nil {
			logger.Error("telegram getMe failed", "err", err)
		} else {
			logger.Info("telegram bot connected", "username", me.Username, "id", me.ID)
			router.SetBotUsername(me.Username)
			cmdCtx, cmdCancel := context.WithTimeout(rootCtx, 10*time.Second)
			router.SetupCommands(cmdCtx)
			cmdCancel()

			if cfg.RemindersEnabled {
				router.StartReminders(rootCtx)
				logger.Info("daily reminders enabled")
			} else {
				logger.Warn("daily reminders are disabled (REMINDERS_ENABLED=false)")
			}
			if len(cfg.AdminTelegramIDs) == 0 {
				logger.Info("no ADMIN_TELEGRAM_IDS set: /stats and error alerts are off")
			}

			if cfg.TelegramWebhookURL != "" {
				whURL := cfg.TelegramWebhookURL + "/telegram/webhook"
				whCtx, whCancel := context.WithTimeout(rootCtx, 10*time.Second)
				if err := tgClient.SetWebhook(whCtx, whURL, cfg.TelegramWebhookSecret); err != nil {
					logger.Error("setWebhook failed", "err", err)
				} else {
					logger.Info("telegram webhook configured", "url", whURL)
				}
				whCancel()
			} else {
				delCtx, delCancel := context.WithTimeout(rootCtx, 10*time.Second)
				_ = tgClient.DeleteWebhook(delCtx)
				delCancel()
				go runPolling(rootCtx, tgClient, router, logger)
			}
		}
	} else {
		logger.Info("TELEGRAM_BOT_TOKEN empty in DEV_MODE: running Mini App HTTP server only")
	}

	exitCode := 0
	select {
	case <-rootCtx.Done():
		logger.Info("shutting down gracefully...")
	case err := <-errCh:
		logger.Error("http server stopped unexpectedly", "err", err)
		exitCode = 1
		stopSignals()
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Warn("http shutdown error", "err", err)
	}
	router.Wait()
	if exitCode != 0 {
		logger.Error("stopped after a failure", "exit_code", exitCode)
		return exitCode
	}
	logger.Info("stopped cleanly")
	return 0
}

// newAlertNotifier returns the Telegram error alerter, or nil when it is off or has nobody to write to.
func newAlertNotifier(cfg config.Config, tg *telegram.Client, base slog.Handler) *alert.Notifier {
	if !cfg.AlertsEnabled || len(cfg.AdminTelegramIDs) == 0 || !tg.IsConfigured() {
		return nil
	}
	send := func(ctx context.Context, chatID int64, text string) error {
		_, err := tg.SendMessage(ctx, chatID, text, nil)
		return err
	}
	return alert.NewNotifier(cfg.AdminTelegramIDs, send, base, db.TashkentTZ, version.Commit)
}

// buildOffsiteSinks returns the off-server backup destinations configured in cfg.
func buildOffsiteSinks(cfg config.Config, tg *telegram.Client, logger *slog.Logger) ([]offsite.Sink, error) {
	var sinks []offsite.Sink
	if cfg.BackupS3Endpoint != "" {
		s3, err := offsite.NewS3(cfg.BackupS3Endpoint, cfg.BackupS3Region, cfg.BackupS3Bucket, cfg.BackupS3Prefix,
			cfg.BackupS3AccessKeyID, cfg.BackupS3SecretAccessKey)
		if err != nil {
			return nil, err
		}
		sinks = append(sinks, s3)
	}
	if cfg.BackupTelegramChatID != 0 {
		if tg.IsConfigured() {
			sinks = append(sinks, offsite.NewTelegram(tg, cfg.BackupTelegramChatID))
		} else {
			logger.Warn("BACKUP_TELEGRAM_CHAT_ID is set but TELEGRAM_BOT_TOKEN is empty: Telegram backups are off")
		}
	}
	return sinks, nil
}

func runPolling(ctx context.Context, tg *telegram.Client, router *bot.Router, logger *slog.Logger) {
	logger.Info("telegram long polling started")
	var offset int64
	backoff := time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		updates, err := tg.GetUpdates(ctx, offset, 30)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Warn("getUpdates error", "err", err, "retry_in", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 15*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		for _, upd := range updates {
			if upd.UpdateID >= offset {
				offset = upd.UpdateID + 1
			}
			router.Enqueue(upd)
		}
	}
}
