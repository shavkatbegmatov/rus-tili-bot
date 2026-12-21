package webapi

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

func (s *Server) handleBrowseVocab(w http.ResponseWriter, r *http.Request, user db.User) {
	level := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	topic := strings.TrimSpace(r.URL.Query().Get("topic"))
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	topicSet := map[string]bool{}
	for _, wd := range s.catalog.AllVocab {
		if level == "" || level == "ALL" || wd.Level == level {
			topicSet[wd.Topic] = true
		}
	}
	topics := make([]string, 0, len(topicSet))
	for t := range topicSet {
		topics = append(topics, t)
	}
	sort.Strings(topics)

	type vocabEntry struct {
		curriculum.VocabWord
		Enrolled bool `json:"enrolled"`
		Mastered bool `json:"mastered"`
	}
	out := make([]vocabEntry, 0, 64)
	for _, wd := range s.catalog.AllVocab {
		if level != "" && level != "ALL" && wd.Level != level {
			continue
		}
		if topic != "" && topic != "ALL" && wd.Topic != topic {
			continue
		}
		if query != "" {
			if !strings.Contains(strings.ToLower(wd.Ru), query) &&
				!strings.Contains(strings.ToLower(wd.Uz), query) &&
				!strings.Contains(strings.ToLower(wd.Topic), query) {
				continue
			}
		}
		enrolled, mastered := false, false
		if card, err := s.store.GetSRSCard(r.Context(), user.TelegramID, wd.ID); err == nil {
			enrolled = true
			mastered = card.IntervalDays >= 21
		}
		out = append(out, vocabEntry{VocabWord: wd, Enrolled: enrolled, Mastered: mastered})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"words":  out,
		"topics": topics,
	})
}

func (s *Server) handleSRSEnrollWord(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		WordID string `json:"word_id"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if _, ok := s.catalog.VocabByID[body.WordID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "so‘z topilmadi"})
		return
	}
	added, err := s.store.EnrollWords(r.Context(), user.TelegramID, []string{body.WordID}, 1, time.Now())
	if err != nil {
		s.serverError(w, r, "enroll word failed", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added})
}

func (s *Server) handleListCustomWords(w http.ResponseWriter, r *http.Request, user db.User) {
	words, err := s.store.ListCustomWords(r.Context(), user.TelegramID)
	if err != nil {
		s.serverError(w, r, "failed to load custom words", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"words": words,
		"max":   db.MaxCustomWordsPerUser,
	})
}

func (s *Server) handleCreateCustomWord(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Ru        string `json:"ru"`
		Uz        string `json:"uz"`
		ExampleRu string `json:"example_ru"`
		ExampleUz string `json:"example_uz"`
	}
	if err := decodeJSON(w, r, &body, 8192); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	ru := strings.TrimSpace(body.Ru)
	uz := strings.TrimSpace(body.Uz)
	if ru == "" || uz == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Ruscha va o‘zbekcha maydonlar majburiy"})
		return
	}
	if utf8.RuneCountInString(ru) > 120 || utf8.RuneCountInString(uz) > 200 ||
		utf8.RuneCountInString(body.ExampleRu) > 240 || utf8.RuneCountInString(body.ExampleUz) > 240 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Matn juda uzun"})
		return
	}
	cw, err := s.store.CreateCustomWord(r.Context(), user.TelegramID, ru, uz, body.ExampleRu, body.ExampleUz, time.Now())
	if err != nil {
		if errors.Is(err, db.ErrCustomWordLimit) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Shaxsiy lug‘at limiti to‘lgan (200 ta so‘z)"})
			return
		}
		s.serverError(w, r, "failed to create custom word", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"word": cw})
}

func (s *Server) handleDeleteCustomWord(w http.ResponseWriter, r *http.Request, user db.User) {
	wordID := strings.TrimSpace(r.PathValue("word_id"))
	deleted, err := s.store.DeleteCustomWord(r.Context(), user.TelegramID, wordID)
	if err != nil {
		s.serverError(w, r, "failed to delete custom word", err)
		return
	}
	if !deleted {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "so‘z topilmadi"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAnalyzeWord(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Word string `json:"word"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	word := strings.TrimSpace(body.Word)
	if word == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "so‘z kiritilmadi"})
		return
	}
	if utf8.RuneCountInString(word) > 60 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "so‘z 60 belgidan oshmasin"})
		return
	}
	key := strings.ToLower(word)
	if cached, ok, err := s.store.GetWordAnalysis(r.Context(), key); err == nil && ok {
		writeJSON(w, http.StatusOK, map[string]any{"word": word, "analysis": cached, "cached": true})
		return
	}
	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI tahlil hozircha o‘chiq (GEMINI_API_KEY kerak)"})
		return
	}
	now := time.Now()
	allowed, _, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, now)
	if err != nil {
		s.serverError(w, r, "failed to check ai quota", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "bugungi AI limitingiz tugadi"})
		return
	}
	analysis, err := s.gemini.AnalyzeWord(r.Context(), word, user.Level)
	if err != nil {
		_ = s.store.RefundAIRequest(r.Context(), user.TelegramID, now)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}
	_ = s.store.SaveWordAnalysis(r.Context(), key, analysis)
	writeJSON(w, http.StatusOK, map[string]any{"word": word, "analysis": analysis, "cached": false})
}
