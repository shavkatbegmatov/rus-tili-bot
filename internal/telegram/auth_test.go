package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signTestInitData(botToken string, authDate int64, user WebAppUser) string {
	uBytes, _ := json.Marshal(user)
	vals := url.Values{}
	vals.Set("auth_date", strconv.FormatInt(authDate, 10))
	vals.Set("query_id", "AAHdF6IQAAAAAN0XohDhrOrc")
	vals.Set("user", string(uBytes))

	lines := []string{
		"auth_date=" + vals.Get("auth_date"),
		"query_id=" + vals.Get("query_id"),
		"user=" + vals.Get("user"),
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(botToken))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return vals.Encode()
}

func TestValidateInitData(t *testing.T) {
	token := "123456:ABCDEF_TEST_TOKEN"
	now := time.Now().Unix()
	raw := signTestInitData(token, now, WebAppUser{ID: 42, FirstName: "Ali", Username: "ali_uz"})

	u, err := ValidateInitData(raw, token, 24*time.Hour)
	if err != nil {
		t.Fatalf("expected valid initData, got %v", err)
	}
	if u.ID != 42 || u.FirstName != "Ali" {
		t.Fatalf("unexpected user: %+v", u)
	}

	// Tampered data must fail.
	tampered := strings.Replace(raw, "Ali", "Vali", 1)
	if _, err := ValidateInitData(tampered, token, 24*time.Hour); err == nil {
		t.Fatal("expected tampered initData to fail")
	}

	// Expired initData must fail.
	old := signTestInitData(token, now-48*3600, WebAppUser{ID: 42, FirstName: "Ali"})
	if _, err := ValidateInitData(old, token, 24*time.Hour); err == nil {
		t.Fatal("expected expired initData to fail")
	}
}

func TestClientSendMessageAndAudio(t *testing.T) {
	var sawSendMsg, sawSendAudio bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sawSendMsg = true
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":7,"chat":{"id":10,"type":"private"}}}`))
		case strings.HasSuffix(r.URL.Path, "/sendAudio"):
			sawSendAudio = true
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("parse multipart: %v", err)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":8}}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClient("secret-token")
	c.SetBaseURL(srv.URL)

	if _, err := c.SendMessage(t.Context(), 10, "Salom", nil); err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if err := c.SendAudio(t.Context(), 10, "test.wav", []byte("RIFF0000WAVE"), "Test", "Caption"); err != nil {
		t.Fatalf("SendAudio failed: %v", err)
	}
	if !sawSendMsg || !sawSendAudio {
		t.Fatalf("expected both endpoints called: msg=%v audio=%v", sawSendMsg, sawSendAudio)
	}
}
