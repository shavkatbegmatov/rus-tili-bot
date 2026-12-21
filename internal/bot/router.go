package bot

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

// Router dispatches Telegram updates across a bounded worker pool.
type Router struct {
	tg          *telegram.Client
	store       *db.Store
	catalog     *curriculum.Catalog
	gemini      *ai.Client
	tts         *ai.TTSCache
	webAppURL   string
	botUsername string
	aiLimit     int
	workerCnt   int
	updates     chan telegram.Update
	logger      *slog.Logger
	wg          sync.WaitGroup

	// Per-user active pronunciation drill phrase for voice evaluation in Telegram chat.
	// Short-lived and bounded; the "🔊 Javobni tinglash" button reads the last AI reply from the DB.
	drillState *ttlMap[int64, string]

	// Admin broadcast drafts waiting for explicit confirmation.
	pendingBroadcast *ttlMap[int64, string]

	// admins may use /stats and /broadcast; set once at startup with SetAdmins.
	admins map[int64]bool
}

// SetAdmins sets the Telegram user IDs allowed to use admin commands such as /stats.
// Call it before StartWorkers.
func (r *Router) SetAdmins(ids []int64) {
	r.admins = make(map[int64]bool, len(ids))
	for _, id := range ids {
		r.admins[id] = true
	}
}

func (r *Router) isAdmin(telegramID int64) bool {
	return r.admins[telegramID]
}

// markReachable clears the blocked flag once the user writes to the bot again, so reminders resume.
func (r *Router) markReachable(ctx context.Context, user *db.User) {
	if !user.BotBlocked {
		return
	}
	if err := r.store.SetBotBlocked(ctx, user.TelegramID, false); err != nil {
		r.logger.Warn("clear bot blocked failed", "err", err)
		return
	}
	user.BotBlocked = false
}

const (
	drillStateTTL = 24 * time.Hour
	drillStateMax = 10000
)

// NewRouter constructs a Telegram bot update router.
func NewRouter(
	tg *telegram.Client,
	store *db.Store,
	catalog *curriculum.Catalog,
	gemini *ai.Client,
	tts *ai.TTSCache,
	webAppURL string,
	aiLimit int,
	workerCnt int,
	logger *slog.Logger,
) *Router {
	if workerCnt < 1 {
		workerCnt = 8
	}
	if aiLimit < 1 {
		aiLimit = 40
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Router{
		tg:               tg,
		store:            store,
		catalog:          catalog,
		gemini:           gemini,
		tts:              tts,
		webAppURL:        strings.TrimRight(webAppURL, "/"),
		aiLimit:          aiLimit,
		workerCnt:        workerCnt,
		updates:          make(chan telegram.Update, 256),
		logger:           logger,
		drillState:       newTTLMap[int64, string](drillStateTTL, drillStateMax),
		pendingBroadcast: newTTLMap[int64, string](10*time.Minute, 64),
	}
}

// StartWorkers launches bounded worker goroutines until ctx is cancelled.
func (r *Router) StartWorkers(ctx context.Context) {
	for i := 0; i < r.workerCnt; i++ {
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case upd := <-r.updates:
					r.safeHandle(ctx, upd)
				}
			}
		}()
	}
}

// Wait blocks until all workers finish exiting.
func (r *Router) Wait() {
	r.wg.Wait()
}

// Enqueue pushes an update to the worker pool without blocking indefinitely.
func (r *Router) Enqueue(upd telegram.Update) bool {
	select {
	case r.updates <- upd:
		return true
	default:
		r.logger.Warn("bot update queue full, dropping update", "update_id", upd.UpdateID)
		return false
	}
}

// SetupCommands registers Telegram slash commands and the persistent Mini App menu button.
func (r *Router) SetupCommands(ctx context.Context) {
	cmds := []telegram.BotCommand{
		{Command: "start", Description: "Bosh menyu va Mini Ilova"},
		{Command: "lessons", Description: "A1–B2 rus tili darslari"},
		{Command: "stories", Description: "Qisqa hikoyalar (o‘qish va tinglash)"},
		{Command: "words", Description: "So‘z yodlash kartochkalari (SRS)"},
		{Command: "word", Description: "So‘z tahlili (kelishik va tuslanish)"},
		{Command: "quiz", Description: "Kunlik 5 savolli test"},
		{Command: "duel", Description: "Do‘st bilan 1v1 bellashuv"},
		{Command: "listen", Description: "Tinglab tushunish mashqi"},
		{Command: "cases", Description: "Kelishik trenajyori: 6 kelishik bo‘yicha mashq"},
		{Command: "verbs", Description: "Fe’l trenajyori: tuslanish va НСВ/СВ"},
		{Command: "placement", Description: "Darajani aniqlash testi"},
		{Command: "tutor", Description: "AI Repetitor (suhbat / xato tekshirish)"},
		{Command: "roleplay", Description: "Rol o‘yinlari: hayotiy vaziyatlarda AI bilan suhbat"},
		{Command: "pronounce", Description: "Ovozli talaffuz mashqi"},
		{Command: "profile", Description: "Natijalar, XP va streak"},
		{Command: "leaderboard", Description: "Haftalik va umumiy reyting"},
		{Command: "streak", Description: "Streak va muzlatish"},
		{Command: "reminder", Description: "Kunlik eslatma vaqti"},
		{Command: "help", Description: "Yordam va qo‘llanma"},
	}
	if err := r.tg.SetMyCommands(ctx, cmds, nil); err != nil {
		r.logger.Warn("setMyCommands failed", "err", err)
	}
	// Admins get the same list plus /stats and /broadcast, only in their own private chat with the bot.
	if len(r.admins) > 0 {
		adminCmds := append(slices.Clone(cmds),
			telegram.BotCommand{Command: "stats", Description: "Bot statistikasi (admin)"},
			telegram.BotCommand{Command: "broadcast", Description: "Barcha foydalanuvchilarga xabar (admin)"},
		)
		for id := range r.admins {
			scope := &telegram.BotCommandScope{Type: "chat", ChatID: id}
			if err := r.tg.SetMyCommands(ctx, adminCmds, scope); err != nil {
				r.logger.Warn("setMyCommands for admin failed; the admin must /start the bot, then redeploy", "err", err)
			}
		}
	}
	if r.webAppURL != "" {
		btn := telegram.MenuButtonWebApp{
			Type:   "web_app",
			Text:   "Ilovani ochish",
			WebApp: telegram.WebAppInfo{URL: r.webAppURL},
		}
		if err := r.tg.SetChatMenuButton(ctx, btn); err != nil {
			r.logger.Warn("setChatMenuButton failed", "err", err)
		}
	}
}

func (r *Router) safeHandle(parent context.Context, upd telegram.Update) {
	defer func() {
		if rec := recover(); rec != nil {
			r.logger.Error("panic in update handler", "recover", rec)
		}
	}()
	ctx, cancel := context.WithTimeout(parent, 85*time.Second)
	defer cancel()
	r.HandleUpdate(ctx, upd)
}

// HandleUpdate processes one Telegram update synchronously (also callable directly in tests).
func (r *Router) HandleUpdate(ctx context.Context, upd telegram.Update) {
	if upd.InlineQuery != nil {
		r.handleInlineQuery(ctx, upd.InlineQuery)
		return
	}
	if upd.CallbackQuery != nil {
		r.handleCallback(ctx, upd.CallbackQuery)
		return
	}
	if upd.Message == nil || upd.Message.From == nil || upd.Message.From.IsBot {
		return
	}
	msg := upd.Message
	user, err := r.store.UpsertUser(ctx, msg.From.ID, msg.From.Username, msg.From.FirstName)
	if err != nil {
		if ctx.Err() == nil { // not a failure when shutting down
			r.logger.Error("upsert user failed", "err", err)
		}
		return
	}
	r.markReachable(ctx, &user)

	if msg.Voice != nil || msg.Audio != nil {
		r.handleVoiceMessage(ctx, user, msg)
		return
	}

	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}

	if strings.HasPrefix(text, "/") {
		cmd := strings.Fields(text)[0]
		if idx := strings.IndexByte(cmd, '@'); idx > 0 {
			cmd = cmd[:idx]
		}
		switch cmd {
		case "/start":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			fields := strings.Fields(text)
			if len(fields) >= 2 {
				payload := fields[1]
				if strings.HasPrefix(payload, "duel_") {
					code := strings.TrimPrefix(payload, "duel_")
					r.startExistingDuel(ctx, msg.Chat.ID, 0, user, code)
					return
				}
				if strings.HasPrefix(payload, "ref_") {
					if refID, parseErr := strconv.ParseInt(strings.TrimPrefix(payload, "ref_"), 10, 64); parseErr == nil {
						if set, _ := r.store.SetReferredBy(ctx, user.TelegramID, refID); set {
							_, _ = r.tg.SendMessage(ctx, msg.Chat.ID,
								fmt.Sprintf("🎁 Do‘stingiz taklifi bilan qo‘shildingiz! Birinchi mashqdan so‘ng ikkalangizga <b>+%d XP</b> beriladi.", db.ReferralBonusXP), nil)
						}
					}
				}
			}
			r.sendMainMenu(ctx, msg.Chat.ID, user)
		case "/duel":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.createAndStartDuel(ctx, msg.Chat.ID, 0, user)
		case "/lessons":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendLessonsMenu(ctx, msg.Chat.ID, 0, user, user.Level)
		case "/stories":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendStoriesMenu(ctx, msg.Chat.ID, 0, user, user.Level)
		case "/words":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendSRSCard(ctx, msg.Chat.ID, 0, user, false)
		case "/word":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			body := strings.TrimSpace(strings.TrimPrefix(text, strings.Fields(text)[0]))
			r.handleWordCommand(ctx, msg.Chat.ID, user, body)
		case "/quiz":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.startQuiz(ctx, msg.Chat.ID, 0, user, "daily")
		case "/listen":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.startListeningQuiz(ctx, msg.Chat.ID, 0, user)
		case "/placement":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.startQuiz(ctx, msg.Chat.ID, 0, user, "placement")
		case "/cases":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendCaseMenu(ctx, msg.Chat.ID, 0, user)
		case "/verbs":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendVerbMenu(ctx, msg.Chat.ID, 0, user)
		case "/tutor":
			r.enterTutorMode(ctx, msg.Chat.ID, 0, user, "chat")
		case "/roleplay":
			r.sendRolePlayMenu(ctx, msg.Chat.ID, 0, user)
		case "/pronounce":
			r.enterPronounceMode(ctx, msg.Chat.ID, 0, user, 0)
		case "/profile":
			r.sendProfile(ctx, msg.Chat.ID, 0, user)
		case "/leaderboard":
			r.sendLeaderboard(ctx, msg.Chat.ID, 0, user, "week")
		case "/streak":
			r.sendStreak(ctx, msg.Chat.ID, 0, user)
		case "/help":
			r.sendHelp(ctx, msg.Chat.ID, 0)
		case "/reminder":
			r.sendReminderSettings(ctx, msg.Chat.ID, 0, user)
		case "/stats":
			// Unlisted admin command; everyone else gets the usual unknown-command answer.
			if msg.Chat.Type == "private" && r.isAdmin(user.TelegramID) {
				r.sendStats(ctx, msg.Chat.ID, 0)
			} else {
				r.sendUnknownCommand(ctx, msg.Chat.ID)
			}
		case "/broadcast":
			if msg.Chat.Type == "private" && r.isAdmin(user.TelegramID) {
				body := strings.TrimSpace(strings.TrimPrefix(text, strings.Fields(text)[0]))
				r.handleBroadcastCommand(ctx, msg.Chat.ID, user.TelegramID, body)
			} else {
				r.sendUnknownCommand(ctx, msg.Chat.ID)
			}
		case "/chatid":
			// Unlisted helper: shows this chat's own ID (needed for BACKUP_TELEGRAM_CHAT_ID).
			_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, fmt.Sprintf("Bu chatning ID raqami: <code>%d</code>", msg.Chat.ID), nil)
		default:
			r.sendUnknownCommand(ctx, msg.Chat.ID)
		}
		return
	}

	// Plain text: route to active AI mode or suggest menu.
	if user.AIMode == "chat" || user.AIMode == "fix" || user.AIMode == "translate" {
		r.handleAITextMessage(ctx, user, msg.Chat.ID, text)
		return
	}
	if sc, ok := r.catalog.RolePlayByID[user.AIMode]; ok {
		r.handleRolePlayText(ctx, user, msg.Chat.ID, sc, text)
		return
	}

	_, _ = r.tg.SendMessage(
		ctx,
		msg.Chat.ID,
		"Menyudan bo‘lim tanlang (/start) yoki AI Repetitor bilan gaplashish uchun /tutor buyrug‘ini bosing.",
		r.mainMenuMarkup(),
	)
}

func (r *Router) handleCallback(ctx context.Context, cb *telegram.CallbackQuery) {
	user, err := r.store.UpsertUser(ctx, cb.From.ID, cb.From.Username, cb.From.FirstName)
	if err != nil {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xatolik yuz berdi")
		return
	}
	r.markReachable(ctx, &user)
	chatID := cb.From.ID
	var messageID int64
	if cb.Message != nil {
		chatID = cb.Message.Chat.ID
		messageID = cb.Message.MessageID
	}

	data := cb.Data
	parts := strings.Split(data, ":")
	prefix := parts[0]

	switch prefix {
	case "menu":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) < 2 {
			return
		}
		switch parts[1] {
		case "home":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.editOrSend(ctx, chatID, messageID, r.welcomeText(user), r.mainMenuMarkup())
		case "lessons":
			r.sendLessonsMenu(ctx, chatID, messageID, user, user.Level)
		case "stories":
			r.sendStoriesMenu(ctx, chatID, messageID, user, user.Level)
		case "words":
			r.sendSRSCard(ctx, chatID, messageID, user, false)
		case "quiz":
			r.startQuiz(ctx, chatID, messageID, user, "daily")
		case "duel":
			r.createAndStartDuel(ctx, chatID, messageID, user)
		case "placement":
			r.startQuiz(ctx, chatID, messageID, user, "placement")
		case "cases":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendCaseMenu(ctx, chatID, messageID, user)
		case "verbs":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.sendVerbMenu(ctx, chatID, messageID, user)
		case "listen":
			_ = r.store.SetAIMode(ctx, user.TelegramID, "")
			r.startListeningQuiz(ctx, chatID, messageID, user)
		case "tutor":
			r.enterTutorMode(ctx, chatID, messageID, user, "chat")
		case "roleplay":
			r.sendRolePlayMenu(ctx, chatID, messageID, user)
		case "pronounce":
			r.enterPronounceMode(ctx, chatID, messageID, user, 0)
		case "profile":
			r.sendProfile(ctx, chatID, messageID, user)
		case "leaderboard":
			r.sendLeaderboard(ctx, chatID, messageID, user, "week")
		case "help":
			r.sendHelp(ctx, chatID, messageID)
		}

	case "lvl":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) >= 2 {
			r.sendLessonsMenu(ctx, chatID, messageID, user, parts[1])
		}

	case "lesson":
		r.handleLessonCallback(ctx, cb, chatID, messageID, user, parts)

	case "story":
		r.handleStoryCallback(ctx, cb, chatID, messageID, user, parts)

	case "srs":
		r.handleSRSCallback(ctx, cb, chatID, messageID, user, parts)

	case "quiz":
		r.handleQuizCallback(ctx, cb, chatID, messageID, user, parts)

	case "duel":
		r.handleDuelCallback(ctx, cb, chatID, messageID, user, parts)

	case "case":
		r.handleCaseCallback(ctx, cb, chatID, messageID, user, parts)

	case "verb":
		r.handleVerbCallback(ctx, cb, chatID, messageID, user, parts)

	case "listen":
		r.handleListenCallback(ctx, cb, chatID, messageID, user, parts)

	case "ai":
		r.handleAICallback(ctx, cb, chatID, messageID, user, parts)

	case "rp":
		r.handleRolePlayCallback(ctx, cb, chatID, messageID, user, parts)

	case "rem":
		r.handleReminderCallback(ctx, cb, chatID, messageID, user, parts)

	case "lb":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		period := "week"
		if len(parts) >= 2 {
			period = parts[1]
		}
		r.sendLeaderboard(ctx, chatID, messageID, user, period)

	case "streak":
		r.handleStreakCallback(ctx, cb, chatID, messageID, user, parts)

	case "admin":
		r.handleAdminCallback(ctx, cb, chatID, messageID, user, parts)

	default:
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
	}
}

func (r *Router) sendUnknownCommand(ctx context.Context, chatID int64) {
	_, _ = r.tg.SendMessage(ctx, chatID, "Noma'lum buyruq. Asosiy menyu uchun /start yoki /help bosing.", nil)
}

func (r *Router) editOrSend(ctx context.Context, chatID, messageID int64, text string, markup *telegram.InlineKeyboardMarkup) {
	if messageID > 0 {
		if err := r.tg.EditMessageText(ctx, chatID, messageID, text, markup); err == nil {
			return
		}
	}
	_, _ = r.tg.SendMessage(ctx, chatID, text, markup)
}
