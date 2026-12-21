package webapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/bot"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

// publicRolePlay omits PersonaRu so private character instructions are never sent to the client.
type publicRolePlay struct {
	ID        string                      `json:"id"`
	Level     string                      `json:"level"`
	Emoji     string                      `json:"emoji"`
	TitleUz   string                      `json:"title_uz"`
	RoleUz    string                      `json:"role_uz"`
	RoleRu    string                      `json:"role_ru"`
	SettingUz string                      `json:"setting_uz"`
	GoalsUz   []string                    `json:"goals_uz"`
	OpeningRu string                      `json:"opening_ru"`
	OpeningUz string                      `json:"opening_uz"`
	NoteUz    string                      `json:"note_uz,omitempty"`
	Phrases   []curriculum.RolePlayPhrase `json:"phrases"`
}

func toPublicRolePlay(sc curriculum.RolePlay) publicRolePlay {
	goals := sc.GoalsUz
	if goals == nil {
		goals = []string{}
	}
	phrases := sc.Phrases
	if phrases == nil {
		phrases = []curriculum.RolePlayPhrase{}
	}
	return publicRolePlay{
		ID:        sc.ID,
		Level:     sc.Level,
		Emoji:     sc.Emoji,
		TitleUz:   sc.TitleUz,
		RoleUz:    sc.RoleUz,
		RoleRu:    sc.RoleRu,
		SettingUz: sc.SettingUz,
		GoalsUz:   goals,
		OpeningRu: sc.OpeningRu,
		OpeningUz: sc.OpeningUz,
		NoteUz:    sc.NoteUz,
		Phrases:   phrases,
	}
}

func (s *Server) handleListRolePlays(w http.ResponseWriter, r *http.Request, user db.User) {
	type rolePlaySummary struct {
		publicRolePlay
		Active    bool `json:"active"`
		TurnsUsed int  `json:"turns_used"`
	}
	out := make([]rolePlaySummary, 0, len(s.catalog.RolePlays))
	for _, sc := range s.catalog.RolePlays {
		msgs, _ := s.store.ListAIMessages(r.Context(), user.TelegramID, sc.ID, bot.RolePlayMaxTurns*2+1)
		out = append(out, rolePlaySummary{
			publicRolePlay: toPublicRolePlay(sc),
			Active:         len(msgs) > 0,
			TurnsUsed:      bot.CountUserTurns(msgs),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenarios":  out,
		"max_turns":  bot.RolePlayMaxTurns,
		"ai_enabled": s.gemini.IsEnabled(),
	})
}

func (s *Server) handleStartRolePlay(w http.ResponseWriter, r *http.Request, user db.User) {
	id := strings.TrimSpace(r.PathValue("id"))
	sc, ok := s.catalog.RolePlayByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "role-play topilmadi"})
		return
	}
	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Rol o‘yinlari uchun GEMINI_API_KEY sozlanmagan"})
		return
	}

	opening := sc.OpeningRu + "\n🇺🇿 " + sc.OpeningUz
	if err := s.store.ClearAIMessages(r.Context(), user.TelegramID, sc.ID); err != nil {
		s.serverError(w, r, "failed to reset roleplay", err)
		return
	}
	if err := s.store.AddAIMessage(r.Context(), user.TelegramID, sc.ID, "model", opening); err != nil {
		s.serverError(w, r, "failed to start roleplay", err)
		return
	}
	msgs, _ := s.store.ListAIMessages(r.Context(), user.TelegramID, sc.ID, bot.RolePlayMaxTurns*2+1)
	if msgs == nil {
		msgs = []db.AIMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenario":   toPublicRolePlay(sc),
		"messages":   msgs,
		"turns_used": 0,
		"max_turns":  bot.RolePlayMaxTurns,
	})
}

func (s *Server) handleGetRolePlayHistory(w http.ResponseWriter, r *http.Request, user db.User) {
	id := strings.TrimSpace(r.PathValue("id"))
	sc, ok := s.catalog.RolePlayByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "role-play topilmadi"})
		return
	}
	msgs, err := s.store.ListAIMessages(r.Context(), user.TelegramID, sc.ID, bot.RolePlayMaxTurns*2+1)
	if err != nil {
		s.serverError(w, r, "failed to load roleplay history", err)
		return
	}
	if msgs == nil {
		msgs = []db.AIMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenario":   toPublicRolePlay(sc),
		"messages":   msgs,
		"turns_used": bot.CountUserTurns(msgs),
		"max_turns":  bot.RolePlayMaxTurns,
	})
}

func (s *Server) handleRolePlayMessage(w http.ResponseWriter, r *http.Request, user db.User) {
	aiCtx, cancel := context.WithTimeout(r.Context(), aiRequestTimeout)
	defer cancel()

	id := strings.TrimSpace(r.PathValue("id"))
	sc, ok := s.catalog.RolePlayByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "role-play topilmadi"})
		return
	}
	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Rol o‘yinlari uchun GEMINI_API_KEY sozlanmagan"})
		return
	}

	var body struct {
		Message string `json:"message"`
	}
	if err := decodeJSON(w, r, &body, 16384); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}
	if utf8.RuneCountInString(msg) > bot.RolePlayMaxInputRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("Javob juda uzun (%d belgigacha)", bot.RolePlayMaxInputRunes),
		})
		return
	}

	historyRows, err := s.store.ListAIMessages(r.Context(), user.TelegramID, sc.ID, bot.RolePlayMaxTurns*2+1)
	if err != nil {
		s.serverError(w, r, "failed to load roleplay history", err)
		return
	}
	if len(historyRows) == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Avval rol o‘yinini boshlang"})
		return
	}
	turns := bot.CountUserTurns(historyRows)
	if turns >= bot.RolePlayMaxTurns {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Suhbat yakuniga yetdi. Tahlil olish uchun «Yakunlash» ni bosing."})
		return
	}

	chargedAt := time.Now()
	allowed, remaining, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, chargedAt)
	if err != nil {
		s.serverError(w, r, "rate limit check failed", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Bugungi AI limitingiz tugadi"})
		return
	}

	chat := make([]ai.ChatMessage, 0, len(historyRows))
	for _, h := range historyRows {
		chat = append(chat, ai.ChatMessage{Role: h.Role, Content: h.Content})
	}
	reply, err := s.gemini.RolePlayReply(aiCtx, bot.RolePlaySetup(sc), user.Level, chat, msg)
	if err != nil {
		s.refundAIRequest(r.Context(), user.TelegramID, chargedAt)
		s.logger.Warn("gemini roleplay reply failed", "scenario", sc.ID, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}

	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, sc.ID, "user", msg)
	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, sc.ID, "model", reply)
	updatedUser, _ := s.store.AddXPAndUpdateStreak(r.Context(), user.TelegramID, bot.RolePlayTurnXP, 0, 0, time.Now())
	updatedUser.StreakDays = updatedUser.CurrentStreak(time.Now())

	writeJSON(w, http.StatusOK, map[string]any{
		"reply":        reply,
		"turns_used":   turns + 1,
		"max_turns":    bot.RolePlayMaxTurns,
		"ai_remaining": remaining,
		"xp_awarded":   bot.RolePlayTurnXP,
		"user":         updatedUser,
	})
}

func (s *Server) handleRolePlayAudio(w http.ResponseWriter, r *http.Request, user db.User) {
	aiCtx, cancel := context.WithTimeout(r.Context(), aiRequestTimeout)
	defer cancel()

	id := strings.TrimSpace(r.PathValue("id"))
	sc, ok := s.catalog.RolePlayByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "role-play topilmadi"})
		return
	}
	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Rol o‘yinlari uchun GEMINI_API_KEY sozlanmagan"})
		return
	}
	audioBytes, mimeType, err := readUploadedAudio(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	historyRows, err := s.store.ListAIMessages(r.Context(), user.TelegramID, sc.ID, bot.RolePlayMaxTurns*2+1)
	if err != nil {
		s.serverError(w, r, "failed to load roleplay history", err)
		return
	}
	if len(historyRows) == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Avval rol o‘yinini boshlang"})
		return
	}
	turns := bot.CountUserTurns(historyRows)
	if turns >= bot.RolePlayMaxTurns {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Suhbat yakuniga yetdi. Tahlil olish uchun «Yakunlash» ni bosing."})
		return
	}

	chargedAt := time.Now()
	allowed, remaining, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, chargedAt)
	if err != nil {
		s.serverError(w, r, "rate limit check failed", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Bugungi AI limitingiz tugadi"})
		return
	}

	chat := make([]ai.ChatMessage, 0, len(historyRows))
	for _, h := range historyRows {
		chat = append(chat, ai.ChatMessage{Role: h.Role, Content: h.Content})
	}
	transcript, reply, err := s.gemini.RolePlayReplyAudio(aiCtx, bot.RolePlaySetup(sc), user.Level, chat, audioBytes, mimeType)
	if err != nil {
		s.refundAIRequest(r.Context(), user.TelegramID, chargedAt)
		s.logger.Warn("gemini roleplay audio failed", "scenario", sc.ID, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}
	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, sc.ID, "user", transcript)
	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, sc.ID, "model", reply)
	updatedUser, _ := s.store.AddXPAndUpdateStreak(r.Context(), user.TelegramID, bot.RolePlayTurnXP, 0, 0, time.Now())
	updatedUser.StreakDays = updatedUser.CurrentStreak(time.Now())

	writeJSON(w, http.StatusOK, map[string]any{
		"transcript":   transcript,
		"reply":        reply,
		"turns_used":   turns + 1,
		"max_turns":    bot.RolePlayMaxTurns,
		"ai_remaining": remaining,
		"xp_awarded":   bot.RolePlayTurnXP,
		"user":         updatedUser,
	})
}

func (s *Server) handleFinishRolePlay(w http.ResponseWriter, r *http.Request, user db.User) {
	aiCtx, cancel := context.WithTimeout(r.Context(), aiRequestTimeout)
	defer cancel()

	id := strings.TrimSpace(r.PathValue("id"))
	sc, ok := s.catalog.RolePlayByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "role-play topilmadi"})
		return
	}
	historyRows, err := s.store.ListAIMessages(r.Context(), user.TelegramID, sc.ID, bot.RolePlayMaxTurns*2+1)
	if err != nil {
		s.serverError(w, r, "failed to load roleplay history", err)
		return
	}
	turns := bot.CountUserTurns(historyRows)
	if turns == 0 {
		_, _ = s.store.DeleteAIMessages(r.Context(), user.TelegramID, sc.ID)
		user.StreakDays = user.CurrentStreak(time.Now())
		writeJSON(w, http.StatusOK, map[string]any{
			"review":     "",
			"turns":      0,
			"xp_awarded": 0,
			"user":       user,
		})
		return
	}
	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Tahlil uchun GEMINI_API_KEY sozlanmagan"})
		return
	}

	chargedAt := time.Now()
	allowed, remaining, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, chargedAt)
	if err != nil {
		s.serverError(w, r, "rate limit check failed", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Bugungi AI limitingiz tugadi"})
		return
	}

	review, err := s.gemini.RolePlayReview(aiCtx, bot.RolePlaySetup(sc), user.Level, bot.RolePlayTranscript(sc, historyRows))
	if err != nil {
		s.refundAIRequest(r.Context(), user.TelegramID, chargedAt)
		s.logger.Warn("gemini roleplay review failed", "scenario", sc.ID, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}

	removed, err := s.store.DeleteAIMessages(r.Context(), user.TelegramID, sc.ID)
	if err != nil {
		s.logger.Error("roleplay cleanup failed", "scenario", sc.ID, "err", err)
	}
	xpEarned := 0
	updatedUser := user
	if removed > 0 && turns >= bot.RolePlayMinTurnsForXP {
		xpEarned = bot.RolePlayFinishXP
		if u, err := s.store.AddXPAndUpdateStreak(r.Context(), user.TelegramID, xpEarned, 0, 0, time.Now()); err == nil {
			updatedUser = u
		}
	}
	updatedUser.StreakDays = updatedUser.CurrentStreak(time.Now())

	writeJSON(w, http.StatusOK, map[string]any{
		"review":       review,
		"turns":        turns,
		"xp_awarded":   xpEarned,
		"ai_remaining": remaining,
		"user":         updatedUser,
	})
}
