package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration loaded from environment variables and optional .env file.
type Config struct {
	TelegramBotToken      string
	TelegramWebhookURL    string
	TelegramWebhookSecret string
	WebAppURL             string
	HTTPAddr              string
	DataDir               string
	GeminiAPIKey          string
	GeminiModel           string
	GeminiTTSModel        string
	GeminiTTSVoice        string
	AIDailyLimit          int
	WorkerCount           int
	DevMode               bool
	PiperBin              string
	PiperModel            string
}

// Load reads .env (if present, without overriding existing OS environment variables) and parses Config.
func Load() (Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return Config{}, err
	}
	return LoadFromEnv()
}

// LoadFromEnv parses Config solely from current process environment variables.
func LoadFromEnv() (Config, error) {
	cfg := Config{
		TelegramBotToken:      strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		TelegramWebhookURL:    strings.TrimRight(strings.TrimSpace(os.Getenv("TELEGRAM_WEBHOOK_URL")), "/"),
		TelegramWebhookSecret: strings.TrimSpace(os.Getenv("TELEGRAM_WEBHOOK_SECRET")),
		WebAppURL:             strings.TrimRight(strings.TrimSpace(os.Getenv("WEBAPP_URL")), "/"),
		HTTPAddr:              getEnvDefault("HTTP_ADDR", ":8080"),
		DataDir:               getEnvDefault("DATA_DIR", "./data"),
		GeminiAPIKey:          strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		GeminiModel:           getEnvDefault("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		GeminiTTSModel:        getEnvDefault("GEMINI_TTS_MODEL", "gemini-3.8-flash-tts"),
		GeminiTTSVoice:        getEnvDefault("GEMINI_TTS_VOICE", "Kore"),
		AIDailyLimit:          getEnvInt("AI_DAILY_LIMIT", 40),
		WorkerCount:           getEnvInt("WORKER_COUNT", 8),
		DevMode:               getEnvBool("DEV_MODE", false),
		PiperBin:              getEnvDefault("PIPER_BIN", "/app/piper/piper"),
		PiperModel:            getEnvDefault("PIPER_MODEL", "/app/piper/ru_RU-irina-medium.onnx"),
	}

	if cfg.TelegramBotToken == "" && !cfg.DevMode {
		return Config{}, errors.New("TELEGRAM_BOT_TOKEN is required unless DEV_MODE=true")
	}
	if cfg.AIDailyLimit < 1 {
		cfg.AIDailyLimit = 40
	}
	if cfg.WorkerCount < 1 {
		cfg.WorkerCount = 8
	}
	return cfg, nil
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		} else if hashIdx := strings.Index(val, " #"); hashIdx >= 0 {
			val = strings.TrimSpace(val[:hashIdx])
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func getEnvDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
