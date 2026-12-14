package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ValidateInitData verifies Telegram WebApp initData HMAC-SHA256 signature and expiration.
func ValidateInitData(initData, botToken string, maxAge time.Duration) (WebAppUser, error) {
	if strings.TrimSpace(initData) == "" {
		return WebAppUser{}, errors.New("missing initData")
	}
	if strings.TrimSpace(botToken) == "" {
		return WebAppUser{}, errors.New("bot token is not configured")
	}

	values, err := url.ParseQuery(initData)
	if err != nil {
		return WebAppUser{}, fmt.Errorf("parse initData: %w", err)
	}

	hashHex := values.Get("hash")
	if hashHex == "" {
		return WebAppUser{}, errors.New("missing hash in initData")
	}
	receivedHash, err := hex.DecodeString(hashHex)
	if err != nil {
		return WebAppUser{}, errors.New("invalid hash encoding")
	}

	var keys []string
	for k := range values {
		if k == "hash" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+values.Get(k))
	}
	dataCheckString := strings.Join(lines, "\n")

	secretMAC := hmac.New(sha256.New, []byte("WebAppData"))
	secretMAC.Write([]byte(botToken))
	secretKey := secretMAC.Sum(nil)

	checkMAC := hmac.New(sha256.New, secretKey)
	checkMAC.Write([]byte(dataCheckString))
	expectedHash := checkMAC.Sum(nil)

	if !hmac.Equal(receivedHash, expectedHash) {
		return WebAppUser{}, errors.New("invalid initData signature")
	}

	authDateStr := values.Get("auth_date")
	authUnix, err := strconv.ParseInt(authDateStr, 10, 64)
	if err != nil || authUnix <= 0 {
		return WebAppUser{}, errors.New("invalid auth_date")
	}
	if maxAge > 0 && time.Since(time.Unix(authUnix, 0)) > maxAge {
		return WebAppUser{}, errors.New("initData expired")
	}

	userJSON := values.Get("user")
	if userJSON == "" {
		return WebAppUser{}, errors.New("missing user in initData")
	}
	var user WebAppUser
	if err := json.Unmarshal([]byte(userJSON), &user); err != nil {
		return WebAppUser{}, fmt.Errorf("decode user json: %w", err)
	}
	if user.ID == 0 {
		return WebAppUser{}, errors.New("invalid user id")
	}
	return user, nil
}
