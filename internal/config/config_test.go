package config

import (
	"fmt"
	"strings"
	"testing"
)

func setBaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TELEGRAM_BOT_TOKEN", "test-token")
	t.Setenv("DEV_MODE", "false")
	t.Setenv("TELEGRAM_WEBHOOK_URL", "")
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "")
	for _, k := range []string{"BACKUP_S3_ENDPOINT", "BACKUP_S3_REGION", "BACKUP_S3_BUCKET", "BACKUP_S3_PREFIX",
		"BACKUP_S3_ACCESS_KEY_ID", "BACKUP_S3_SECRET_ACCESS_KEY", "BACKUP_TELEGRAM_CHAT_ID",
		"ADMIN_TELEGRAM_IDS", "REMINDERS_ENABLED", "ALERTS_ENABLED"} {
		t.Setenv(k, "")
	}
}

func TestWebhookSecretGeneratedInWebhookMode(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("TELEGRAM_WEBHOOK_URL", "https://bot.example.com/")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if !cfg.WebhookSecretGenerated || len(cfg.TelegramWebhookSecret) != 64 || !validWebhookSecret(cfg.TelegramWebhookSecret) {
		t.Fatalf("expected generated 64-char secret, got generated=%v len=%d", cfg.WebhookSecretGenerated, len(cfg.TelegramWebhookSecret))
	}

	other, _ := LoadFromEnv()
	if other.TelegramWebhookSecret == cfg.TelegramWebhookSecret {
		t.Fatal("generated secrets must be random")
	}
}

func TestWebhookSecretKeptWhenConfigured(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("TELEGRAM_WEBHOOK_URL", "https://bot.example.com")
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "my_Secret-123")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if cfg.WebhookSecretGenerated || cfg.TelegramWebhookSecret != "my_Secret-123" {
		t.Fatalf("expected configured secret to be kept, got %+v", cfg)
	}
}

func TestWebhookSecretClearedInPollingMode(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "my_Secret-123")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if cfg.TelegramWebhookSecret != "" || cfg.WebhookSecretGenerated {
		t.Fatalf("polling mode must keep the webhook closed, got secret=%q", cfg.TelegramWebhookSecret)
	}
}

func TestInvalidWebhookSecretRejected(t *testing.T) {
	setBaseEnv(t)
	t.Setenv("TELEGRAM_WEBHOOK_URL", "https://bot.example.com")
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "bad secret!")

	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("expected error for secret with invalid characters")
	}
}

func TestOffsiteBackupConfig(t *testing.T) {
	setBaseEnv(t)
	cfg, err := LoadFromEnv()
	if err != nil || cfg.BackupS3Endpoint != "" || cfg.BackupTelegramChatID != 0 {
		t.Fatalf("offsite backups are off by default: cfg=%+v err=%v", cfg, err)
	}

	// A half-filled S3 configuration fails loudly instead of silently not backing up.
	t.Setenv("BACKUP_S3_ENDPOINT", "https://acc.r2.cloudflarestorage.com/")
	t.Setenv("BACKUP_S3_BUCKET", "rus-tili-bot-backups")
	_, err = LoadFromEnv()
	if err == nil || !strings.Contains(err.Error(), "BACKUP_S3_ACCESS_KEY_ID") || !strings.Contains(err.Error(), "BACKUP_S3_SECRET_ACCESS_KEY") {
		t.Fatalf("want missing-keys error, got %v", err)
	}

	t.Setenv("BACKUP_S3_ACCESS_KEY_ID", "test-access-key")
	t.Setenv("BACKUP_S3_SECRET_ACCESS_KEY", "test-secret-key")
	t.Setenv("BACKUP_S3_PREFIX", "/prod")
	t.Setenv("BACKUP_TELEGRAM_CHAT_ID", "-1001234567890")
	cfg, err = LoadFromEnv()
	if err != nil {
		t.Fatalf("full config: %v", err)
	}
	if cfg.BackupS3Endpoint != "https://acc.r2.cloudflarestorage.com" || cfg.BackupS3Region != "auto" ||
		cfg.BackupS3Prefix != "prod/" || cfg.BackupTelegramChatID != -1001234567890 {
		t.Fatalf("unexpected config: endpoint=%q region=%q prefix=%q chat=%d",
			cfg.BackupS3Endpoint, cfg.BackupS3Region, cfg.BackupS3Prefix, cfg.BackupTelegramChatID)
	}

	t.Setenv("BACKUP_TELEGRAM_CHAT_ID", "@admin")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("a non-numeric chat ID must be rejected")
	}
	t.Setenv("BACKUP_TELEGRAM_CHAT_ID", "")
	t.Setenv("BACKUP_S3_ENDPOINT", "acc.r2.cloudflarestorage.com")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("an endpoint without https:// must be rejected")
	}
}

func TestAdminIDsAndRemindersConfig(t *testing.T) {
	setBaseEnv(t)
	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if len(cfg.AdminTelegramIDs) != 0 || !cfg.RemindersEnabled || !cfg.AlertsEnabled {
		t.Fatalf("defaults: admins=%v reminders=%v alerts=%v", cfg.AdminTelegramIDs, cfg.RemindersEnabled, cfg.AlertsEnabled)
	}

	t.Setenv("ADMIN_TELEGRAM_IDS", " 111, 222 ;333 ")
	t.Setenv("REMINDERS_ENABLED", "false")
	t.Setenv("ALERTS_ENABLED", "false")
	cfg, err = LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if fmt.Sprint(cfg.AdminTelegramIDs) != "[111 222 333]" || cfg.RemindersEnabled || cfg.AlertsEnabled {
		t.Fatalf("got admins=%v reminders=%v alerts=%v", cfg.AdminTelegramIDs, cfg.RemindersEnabled, cfg.AlertsEnabled)
	}

	for _, bad := range []string{"@admin", "111,abc", "-100123"} {
		t.Setenv("ADMIN_TELEGRAM_IDS", bad)
		if _, err := LoadFromEnv(); err == nil || !strings.Contains(err.Error(), "ADMIN_TELEGRAM_IDS") {
			t.Fatalf("%q: expected ADMIN_TELEGRAM_IDS error, got %v", bad, err)
		}
	}
}
