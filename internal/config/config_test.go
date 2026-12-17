package config

import "testing"

func setBaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TELEGRAM_BOT_TOKEN", "test-token")
	t.Setenv("DEV_MODE", "false")
	t.Setenv("TELEGRAM_WEBHOOK_URL", "")
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "")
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
