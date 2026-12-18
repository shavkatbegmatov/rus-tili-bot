package telegram

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAPIErrorsClassifyBlockedAndRateLimited(t *testing.T) {
	answers := map[int64]string{
		1: `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`,
		2: `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`,
		3: `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 7","parameters":{"retry_after":7}}`,
		4: `{"ok":false,"error_code":400,"description":"Bad Request: can't parse entities"}`,
		5: `{"ok":true,"result":{"message_id":1}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		for id, answer := range answers {
			if strings.Contains(string(raw), fmt.Sprintf(`"chat_id":%d,`, id)) {
				_, _ = w.Write([]byte(answer))
				return
			}
		}
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewClient("test-token")
	c.SetBaseURL(srv.URL)
	send := func(chatID int64) error {
		_, err := c.SendMessage(t.Context(), chatID, "hi", nil)
		return err
	}

	if err := send(1); !IsUnreachable(err) {
		t.Fatalf("403 should be unreachable: %v", err)
	}
	if err := send(2); !IsUnreachable(err) {
		t.Fatalf("chat not found should be unreachable: %v", err)
	}
	err := send(3)
	if wait, ok := RetryAfter(err); !ok || wait != 7*time.Second || IsUnreachable(err) {
		t.Fatalf("429: wait=%v ok=%v unreachable=%v", wait, ok, IsUnreachable(err))
	}
	err = send(4)
	if IsUnreachable(err) {
		t.Fatalf("a bad message is not an unreachable chat: %v", err)
	}
	if _, ok := RetryAfter(err); ok {
		t.Fatalf("400 is not a rate limit")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 400 || !strings.Contains(err.Error(), "can't parse entities") {
		t.Fatalf("expected APIError 400 with description, got %v", err)
	}
	if strings.Contains(err.Error(), "test-token") {
		t.Fatalf("error leaks the token: %v", err)
	}
	if err := send(5); err != nil || IsUnreachable(err) {
		t.Fatalf("ok answer: %v", err)
	}
	if IsUnreachable(errors.New("telegram sendMessage request failed")) {
		t.Fatalf("network errors are not unreachable chats")
	}
}
