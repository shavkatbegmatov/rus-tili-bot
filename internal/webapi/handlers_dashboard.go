package webapi

import (
	"fmt"
	"net/http"
	"time"

	"rus_tili_bot/internal/bot"
	"rus_tili_bot/internal/db"
)

type recommendationCard struct {
	Emoji    string `json:"emoji"`
	TitleUz  string `json:"title_uz"`
	DescUz   string `json:"desc_uz"`
	ActionUz string `json:"action_uz"`
	Target   string `json:"target"` // srs | mistakes | lesson | cases | verbs | stories | quiz
	LessonID string `json:"lesson_id,omitempty"`
}

func (s *Server) handleGetDashboard(w http.ResponseWriter, r *http.Request, user db.User) {
	now := time.Now()
	ctx := r.Context()

	activity, err := s.store.GetActivityHistory(ctx, user.TelegramID, 14, now)
	if err != nil {
		s.serverError(w, r, "failed to load activity history", err)
		return
	}
	totalByLevel := map[string]int{
		"A1": len(s.catalog.LessonsByLevel["A1"]),
		"A2": len(s.catalog.LessonsByLevel["A2"]),
		"B1": len(s.catalog.LessonsByLevel["B1"]),
		"B2": len(s.catalog.LessonsByLevel["B2"]),
	}
	achievements, completedLevels, err := s.store.SyncAndListAchievements(ctx, user.TelegramID, totalByLevel, now)
	if err != nil {
		s.serverError(w, r, "failed to load achievements", err)
		return
	}
	weekKey, quests, err := s.store.GetWeeklyQuests(ctx, user.TelegramID, now)
	if err != nil {
		s.serverError(w, r, "failed to load weekly quests", err)
		return
	}
	refCount, _ := s.store.CountReferrals(ctx, user.TelegramID)
	refLink := ""
	if s.router != nil {
		if uname := s.router.BotUsername(); uname != "" {
			refLink = fmt.Sprintf("https://t.me/%s?start=ref_%d", uname, user.TelegramID)
		}
	}

	rec := s.buildRecommendation(r, user, now)
	writeJSON(w, http.StatusOK, map[string]any{
		"activity_14d":      activity,
		"achievements":      achievements,
		"completed_levels":  completedLevels,
		"week_key":          weekKey,
		"weekly_quests":     quests,
		"recommendation":    rec,
		"referral_count":    refCount,
		"referral_link":     refLink,
		"referral_bonus_xp": db.ReferralBonusXP,
	})
}

func (s *Server) buildRecommendation(r *http.Request, user db.User, now time.Time) recommendationCard {
	ctx := r.Context()
	if srsStats, err := s.store.GetSRSStats(ctx, user.TelegramID, now); err == nil && srsStats.DueNow > 0 {
		return recommendationCard{
			Emoji:    "🃏",
			TitleUz:  "So‘zlarni takrorlash vaqti keldi",
			DescUz:   fmt.Sprintf("%d ta kartochka navbatda kutmoqda — xotirangizni mustahkamlang.", srsStats.DueNow),
			ActionUz: "Takrorlashni boshlash",
			Target:   "srs",
		}
	}
	if mCount, err := s.store.CountQuizMistakes(ctx, user.TelegramID); err == nil && mCount > 0 {
		return recommendationCard{
			Emoji:    "🔁",
			TitleUz:  "Xato qilingan savollarni tuzatish",
			DescUz:   fmt.Sprintf("%d ta xato savol saqlangan — qayta yechib eslab qoling.", mCount),
			ActionUz: "Xatolarni yechish",
			Target:   "mistakes",
		}
	}
	completed, _ := s.store.ListCompletedLessons(ctx, user.TelegramID)
	doneSet := make(map[string]bool, len(completed))
	for _, id := range completed {
		doneSet[id] = true
	}
	for _, l := range s.catalog.LessonsByLevel[user.Level] {
		if !doneSet[l.ID] {
			return recommendationCard{
				Emoji:    "📚",
				TitleUz:  fmt.Sprintf("Keyingi dars: %s", l.TitleUz),
				DescUz:   fmt.Sprintf("%s darajasidagi %d-dars (+%d XP).", l.Level, l.Order, l.XPReward),
				ActionUz: "Darsni ochish",
				Target:   "lesson",
				LessonID: l.ID,
			}
		}
	}
	if rev, err := s.store.CaseReviewItems(ctx, user.TelegramID, 1); err == nil && len(rev) > 0 {
		return recommendationCard{
			Emoji:    "🧩",
			TitleUz:  "Kelishiklarni mustahkamlash",
			DescUz:   "Avvalgi xato qilingan kelishik gaplarini qayta mashq qiling.",
			ActionUz: "Kelishiklarni ochish",
			Target:   "cases",
		}
	}
	if rev, err := s.store.VerbReviewItems(ctx, user.TelegramID, 1); err == nil && len(rev) > 0 {
		return recommendationCard{
			Emoji:    "📖",
			TitleUz:  "Fe’llarni qayta mashq qilish",
			DescUz:   "Qiyin tuyulgan fe’l tuslanishlarini yana bir bor sinab ko‘ring.",
			ActionUz: "Fe’llarni ochish",
			Target:   "verbs",
		}
	}
	doneStories, _ := s.store.ListCompletedStories(ctx, user.TelegramID)
	if len(doneStories) < len(s.catalog.Stories) {
		return recommendationCard{
			Emoji:    "🌙",
			TitleUz:  "Qisqa hikoya o‘qish",
			DescUz:   "Yangi so‘zlar va audio bilan tushunish mahoratingizni oshiring.",
			ActionUz: "Hikoyalarni ochish",
			Target:   "stories",
		}
	}
	return recommendationCard{
		Emoji:    "🎯",
		TitleUz:  "Kunlik testni yeching",
		DescUz:   "Bilimlaringizni 5 ta tezkor savol bilan sinab ko‘ring.",
		ActionUz: "Testni boshlash",
		Target:   "quiz",
	}
}

func (s *Server) handleClaimQuest(w http.ResponseWriter, r *http.Request, user db.User) {
	questID := r.PathValue("id")
	now := time.Now()
	weekKey, quests, err := s.store.GetWeeklyQuests(r.Context(), user.TelegramID, now)
	if err != nil {
		s.serverError(w, r, "failed to load quests", err)
		return
	}
	var target *db.WeeklyQuest
	for i := range quests {
		if quests[i].ID == questID {
			target = &quests[i]
			break
		}
	}
	if target == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "topshiriq topilmadi"})
		return
	}
	if !target.Completed {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "topshiriq hali bajarilmagan"})
		return
	}
	if target.Claimed {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "mukofot allaqachon olingan"})
		return
	}
	claimed, updated, err := s.store.ClaimWeeklyQuest(
		r.Context(), user.TelegramID, weekKey, target.ID,
		target.XPReward, target.GrantFreeze, bot.MaxStreakFreezes, now,
	)
	if err != nil {
		s.serverError(w, r, "failed to claim quest", err)
		return
	}
	if !claimed {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "mukofot allaqachon olingan"})
		return
	}
	updated.StreakDays = updated.CurrentStreak(now)
	writeJSON(w, http.StatusOK, map[string]any{
		"claimed":      true,
		"xp_awarded":   target.XPReward,
		"grant_freeze": target.GrantFreeze,
		"user":         updated,
	})
}
