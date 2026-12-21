package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const defaultTelegramAPIBase = "https://api.telegram.org"

// MaxUploadBytes is the Bot API limit for files uploaded with multipart/form-data.
const MaxUploadBytes = 50 << 20

// Client communicates with the Telegram Bot REST API without external dependencies.
type Client struct {
	token      string
	baseURL    string
	http       *http.Client
	pollHTTP   *http.Client
	uploadHTTP *http.Client
}

// NewClient creates a Telegram Bot API client.
func NewClient(token string) *Client {
	return &Client{
		token:      strings.TrimSpace(token),
		baseURL:    defaultTelegramAPIBase,
		http:       &http.Client{Timeout: 25 * time.Second},
		pollHTTP:   &http.Client{Timeout: 45 * time.Second},
		uploadHTTP: &http.Client{Timeout: 5 * time.Minute},
	}
}

// SetBaseURL overrides the Telegram API base URL (used in tests).
func (c *Client) SetBaseURL(u string) {
	c.baseURL = strings.TrimRight(u, "/")
}

// IsConfigured reports whether a bot token is set.
func (c *Client) IsConfigured() bool {
	return c != nil && c.token != ""
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result,omitempty"`
	Description string          `json:"description,omitempty"`
	ErrorCode   int             `json:"error_code,omitempty"`
	Parameters  *struct {
		RetryAfter int `json:"retry_after,omitempty"`
	} `json:"parameters,omitempty"`
}

// APIError is an error answer from the Bot API (ok=false).
type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  time.Duration // set for 429 Too Many Requests
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s error %d: %s", e.Method, e.Code, e.Description)
}

func (r apiResponse) err(method string) *APIError {
	e := &APIError{Method: method, Code: r.ErrorCode, Description: r.Description}
	if r.Parameters != nil && r.Parameters.RetryAfter > 0 {
		e.RetryAfter = time.Duration(r.Parameters.RetryAfter) * time.Second
	}
	return e
}

// IsUnreachable reports whether err means the bot can no longer message this chat: the user
// blocked the bot, deleted their account, never started it, or the chat does not exist.
func IsUnreachable(err error) bool {
	var e *APIError
	if !errors.As(err, &e) {
		return false
	}
	if e.Code == http.StatusForbidden {
		return true
	}
	return e.Code == http.StatusBadRequest && strings.Contains(strings.ToLower(e.Description), "chat not found")
}

// RetryAfter returns how long Telegram asked to wait when err is a 429 Too Many Requests.
func RetryAfter(err error) (time.Duration, bool) {
	var e *APIError
	if errors.As(err, &e) && e.Code == http.StatusTooManyRequests {
		if e.RetryAfter > 0 {
			return e.RetryAfter, true
		}
		return time.Second, true
	}
	return 0, false
}

// GetMe verifies the bot token and returns bot identity.
func (c *Client) GetMe(ctx context.Context) (User, error) {
	var u User
	err := c.callJSON(ctx, c.http, "getMe", nil, &u)
	return u, err
}

// GetUpdates performs long-polling for Telegram updates.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeoutSec int) ([]Update, error) {
	payload := map[string]any{
		"offset":          offset,
		"timeout":         timeoutSec,
		"allowed_updates": []string{"message", "callback_query", "inline_query"},
	}
	var updates []Update
	err := c.callJSON(ctx, c.pollHTTP, "getUpdates", payload, &updates)
	return updates, err
}

// SetWebhook configures Telegram webhook delivery.
func (c *Client) SetWebhook(ctx context.Context, webhookURL, secretToken string) error {
	payload := map[string]any{
		"url":             webhookURL,
		"allowed_updates": []string{"message", "callback_query", "inline_query"},
	}
	if secretToken != "" {
		payload["secret_token"] = secretToken
	}
	return c.callJSON(ctx, c.http, "setWebhook", payload, nil)
}

// DeleteWebhook switches the bot back to getUpdates polling mode.
func (c *Client) DeleteWebhook(ctx context.Context) error {
	return c.callJSON(ctx, c.http, "deleteWebhook", map[string]any{"drop_pending_updates": false}, nil)
}

// SetMyCommands sets the bot slash command list. A nil scope sets the default list for every chat.
func (c *Client) SetMyCommands(ctx context.Context, commands []BotCommand, scope *BotCommandScope) error {
	payload := map[string]any{"commands": commands}
	if scope != nil {
		payload["scope"] = scope
	}
	return c.callJSON(ctx, c.http, "setMyCommands", payload, nil)
}

// SetChatMenuButton sets the default Mini App menu button for private chats.
func (c *Client) SetChatMenuButton(ctx context.Context, btn MenuButtonWebApp) error {
	return c.callJSON(ctx, c.http, "setChatMenuButton", map[string]any{"menu_button": btn}, nil)
}

// AnswerInlineQuery responds to an incoming inline search query with article results.
func (c *Client) AnswerInlineQuery(ctx context.Context, inlineQueryID string, results []InlineQueryResultArticle, cacheTime int) error {
	if cacheTime < 0 {
		cacheTime = 0
	}
	payload := map[string]any{
		"inline_query_id": inlineQueryID,
		"results":         results,
		"cache_time":      cacheTime,
	}
	return c.callJSON(ctx, c.http, "answerInlineQuery", payload, nil)
}

// SendMessage sends an HTML-formatted message with optional inline keyboard.
func (c *Client) SendMessage(ctx context.Context, chatID int64, text string, markup *InlineKeyboardMarkup) (Message, error) {
	payload := map[string]any{
		"chat_id":              chatID,
		"text":                 truncateRunes(text, 4000),
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	var msg Message
	err := c.callJSON(ctx, c.http, "sendMessage", payload, &msg)
	return msg, err
}

// EditMessageText updates an existing message's HTML text and optional inline keyboard.
func (c *Client) EditMessageText(ctx context.Context, chatID, messageID int64, text string, markup *InlineKeyboardMarkup) error {
	payload := map[string]any{
		"chat_id":              chatID,
		"message_id":           messageID,
		"text":                 truncateRunes(text, 4000),
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	err := c.callJSON(ctx, c.http, "editMessageText", payload, nil)
	if err != nil && strings.Contains(err.Error(), "message is not modified") {
		return nil
	}
	return err
}

// AnswerCallbackQuery acknowledges an inline button press.
func (c *Client) AnswerCallbackQuery(ctx context.Context, callbackID, text string) error {
	payload := map[string]any{
		"callback_query_id": callbackID,
	}
	if text != "" {
		payload["text"] = truncateRunes(text, 190)
	}
	return c.callJSON(ctx, c.http, "answerCallbackQuery", payload, nil)
}

// SendChatAction sends a typing or upload_voice indicator.
func (c *Client) SendChatAction(ctx context.Context, chatID int64, action string) error {
	return c.callJSON(ctx, c.http, "sendChatAction", map[string]any{
		"chat_id": chatID,
		"action":  action,
	}, nil)
}

// SendAudio uploads WAV audio bytes to Telegram via multipart/form-data.
func (c *Client) SendAudio(ctx context.Context, chatID int64, filename string, audioBytes []byte, title, caption string) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	_ = mw.WriteField("chat_id", fmt.Sprintf("%d", chatID))
	_ = mw.WriteField("performer", "Rus Tili Bot")
	if title != "" {
		_ = mw.WriteField("title", truncateRunes(title, 64))
	}
	if caption != "" {
		_ = mw.WriteField("caption", truncateRunes(caption, 900))
		_ = mw.WriteField("parse_mode", "HTML")
	}

	fw, err := mw.CreateFormFile("audio", filename)
	if err != nil {
		return err
	}
	if _, err := fw.Write(audioBytes); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/bot%s/sendAudio", c.baseURL, c.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.http.Do(req)
	if err != nil {
		// The request error would include the endpoint URL, which holds the bot token.
		return fmt.Errorf("telegram sendAudio request failed")
	}
	defer resp.Body.Close()
	return readUploadResult("sendAudio", resp)
}

// SendDocument uploads a file as a document, streaming it from r so large files are not held
// in memory. Telegram accepts at most MaxUploadBytes this way.
func (c *Client) SendDocument(ctx context.Context, chatID int64, filename string, r io.Reader, caption string) error {
	pr, pw := io.Pipe()
	defer pr.Close() // unblocks the writer if the request ends before the whole body was sent
	mw := multipart.NewWriter(pw)
	go func() {
		pw.CloseWithError(func() error {
			if err := mw.WriteField("chat_id", strconv.FormatInt(chatID, 10)); err != nil {
				return err
			}
			if caption != "" {
				if err := mw.WriteField("caption", truncateRunes(caption, 900)); err != nil {
					return err
				}
				if err := mw.WriteField("parse_mode", "HTML"); err != nil {
					return err
				}
			}
			fw, err := mw.CreateFormFile("document", filename)
			if err != nil {
				return err
			}
			if _, err := io.Copy(fw, r); err != nil {
				return err
			}
			return mw.Close()
		}())
	}()

	endpoint := fmt.Sprintf("%s/bot%s/sendDocument", c.baseURL, c.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		return fmt.Errorf("telegram sendDocument: build request failed")
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.uploadHTTP.Do(req)
	if err != nil {
		// The request error would include the endpoint URL, which holds the bot token.
		return fmt.Errorf("telegram sendDocument request failed")
	}
	defer resp.Body.Close()
	return readUploadResult("sendDocument", resp)
}

func readUploadResult(method string, resp *http.Response) error {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return fmt.Errorf("telegram %s read failed: %w", method, err)
	}
	var parsed apiResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("telegram %s status %d: invalid json", method, resp.StatusCode)
	}
	if !parsed.OK {
		return parsed.err(method)
	}
	return nil
}

// GetFile fetches Telegram file path metadata for downloading a voice/audio message.
func (c *Client) GetFile(ctx context.Context, fileID string) (File, error) {
	var f File
	err := c.callJSON(ctx, c.http, "getFile", map[string]any{"file_id": fileID}, &f)
	return f, err
}

// DownloadFile downloads a Telegram file up to maxBytes.
func (c *Client) DownloadFile(ctx context.Context, filePath string, maxBytes int64) ([]byte, error) {
	endpoint := fmt.Sprintf("%s/file/bot%s/%s", c.baseURL, c.token, strings.TrimLeft(filePath, "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("telegram file download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("telegram file download status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("audio file exceeds %d bytes limit", maxBytes)
	}
	return data, nil
}

func (c *Client) callJSON(ctx context.Context, httpClient *http.Client, method string, payload any, out any) error {
	var reader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader([]byte("{}"))
	}

	endpoint := fmt.Sprintf("%s/bot%s/%s", c.baseURL, c.token, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		// Never leak token in endpoint URL.
		return fmt.Errorf("telegram %s request failed", method)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return fmt.Errorf("telegram %s read failed: %w", method, err)
	}

	var parsed apiResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("telegram %s status %d: invalid json", method, resp.StatusCode)
	}
	if !parsed.OK {
		return parsed.err(method)
	}
	if out != nil && len(parsed.Result) > 0 {
		if err := json.Unmarshal(parsed.Result, out); err != nil {
			return fmt.Errorf("telegram %s decode result: %w", method, err)
		}
	}
	return nil
}

// EscapeHTML escapes special HTML characters for Telegram HTML parse_mode.
func EscapeHTML(s string) string {
	return html.EscapeString(s)
}

var (
	reBold = regexp.MustCompile(`\*\*([^\n*][^*]*?)\*\*`)
	reCode = regexp.MustCompile("`([^`\n]+)`")
)

// FormatAITextHTML safely escapes AI output for Telegram HTML and converts simple **bold** and `code` spans.
func FormatAITextHTML(s string) string {
	escaped := html.EscapeString(strings.TrimSpace(s))
	escaped = reBold.ReplaceAllString(escaped, "<b>$1</b>")
	escaped = reCode.ReplaceAllString(escaped, "<code>$1</code>")
	return truncateRunes(escaped, 3900)
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-3]) + "..."
}
