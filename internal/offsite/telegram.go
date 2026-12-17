package offsite

import (
	"context"
	"fmt"
	"os"

	"rus_tili_bot/internal/telegram"
)

// Telegram sends snapshots as documents to one chat (usually the admin's private chat with the bot).
type Telegram struct {
	client *telegram.Client
	chatID int64
}

// NewTelegram returns a sink that posts snapshots to chatID.
func NewTelegram(client *telegram.Client, chatID int64) *Telegram {
	return &Telegram{client: client, chatID: chatID}
}

// Name identifies the sink in logs and in the sync state.
func (t *Telegram) Name() string { return "telegram" }

// Upload sends obj as a document. Snapshots over Telegram's 50 MB upload limit are skipped
// after telling the chat once.
func (t *Telegram) Upload(ctx context.Context, obj Object) error {
	if obj.Size > telegram.MaxUploadBytes {
		_, _ = t.client.SendMessage(ctx, t.chatID, fmt.Sprintf(
			"⚠️ Baza zaxirasi <b>%s</b> (%s) Telegram'ning 50 MB chegarasidan katta, shuning uchun bu yerga yuborilmadi.",
			telegram.EscapeHTML(obj.Name), humanSize(obj.Size)), nil)
		return fmt.Errorf("%w: %s exceeds the 50 MB Telegram upload limit", ErrSkip, humanSize(obj.Size))
	}
	f, err := os.Open(obj.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	caption := fmt.Sprintf("🗄 <b>Baza zaxirasi</b>\n%s · %s", telegram.EscapeHTML(obj.Name), humanSize(obj.Size))
	return t.client.SendDocument(ctx, t.chatID, obj.Name, f, caption)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
