package webapi

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/bot"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

//go:embed static/*
var staticFS embed.FS

// Server serves the Telegram webhook, Mini App static SPA, and authenticated REST API.
type Server struct {
	addr          string
	botToken      string
	webhookSecret string
	devMode       bool
	aiDailyLimit  int
	store         *db.Store
	catalog       *curriculum.Catalog
	gemini        *ai.Client
	tts           *ai.TTSCache
	router        *bot.Router
	logger        *slog.Logger
	rl            *rateLimiter
	httpServer    *http.Server
	listener      net.Listener
}

// NewServer configures all routes and timeouts for the HTTP server.
func NewServer(
	addr string,
	botToken string,
	webhookSecret string,
	devMode bool,
	aiDailyLimit int,
	store *db.Store,
	catalog *curriculum.Catalog,
	gemini *ai.Client,
	tts *ai.TTSCache,
	router *bot.Router,
	logger *slog.Logger,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if aiDailyLimit < 1 {
		aiDailyLimit = 40
	}
	s := &Server{
		addr:          addr,
		botToken:      botToken,
		webhookSecret: webhookSecret,
		devMode:       devMode,
		aiDailyLimit:  aiDailyLimit,
		store:         store,
		catalog:       catalog,
		gemini:        gemini,
		tts:           tts,
		router:        router,
		logger:        logger,
		rl:            newRateLimiter(25, 10),
	}

	mux := s.buildMux()
	s.httpServer = &http.Server{
		Addr:              addr,
		Handler:           withSecurityHeaders(s.withRecover(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s
}

// Handler returns the configured HTTP handler (used in tests).
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// Listen binds the HTTP address. Calling it before Start makes a busy port fail at startup,
// before the bot changes anything on Telegram's side.
func (s *Server) Listen() error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	s.listener = ln
	return nil
}

// Start serves HTTP until the server is shut down, on the listener from Listen if it was called.
func (s *Server) Start() error {
	var err error
	if s.listener != nil {
		s.logger.Info("http server listening", "addr", s.listener.Addr().String(), "dev_mode", s.devMode)
		err = s.httpServer.Serve(s.listener)
	} else {
		s.logger.Info("http server listening", "addr", s.addr, "dev_mode", s.devMode)
		err = s.httpServer.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully drains HTTP connections.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) buildMux() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/version", s.handleVersion)
	mux.HandleFunc("POST /telegram/webhook", s.handleTelegramWebhook)

	// Authenticated Mini App API endpoints.
	mux.Handle("GET /api/v1/me", s.withAuth(s.handleGetMe))
	mux.Handle("GET /api/v1/me/dashboard", s.withAuth(s.handleGetDashboard))
	mux.Handle("POST /api/v1/me/level", s.withAuth(s.handleSetLevel))
	mux.Handle("POST /api/v1/me/settings", s.withAuth(s.handleUpdateSettings))
	mux.Handle("POST /api/v1/quests/{id}/claim", s.withAuth(s.handleClaimQuest))
	mux.Handle("GET /api/v1/lessons", s.withAuth(s.handleListLessons))
	mux.Handle("GET /api/v1/lessons/{id}", s.withAuth(s.handleGetLesson))
	mux.Handle("GET /api/v1/lessons/{id}/dialogue-audio", s.withAuth(s.handleGetDialogueAudio))
	mux.Handle("POST /api/v1/lessons/{id}/complete", s.withAuth(s.handleCompleteLesson))
	mux.Handle("GET /api/v1/stories", s.withAuth(s.handleListStories))
	mux.Handle("GET /api/v1/stories/{id}", s.withAuth(s.handleGetStory))
	mux.Handle("GET /api/v1/stories/{id}/audio", s.withAuth(s.handleGetStoryAudio))
	mux.Handle("POST /api/v1/stories/{id}/submit", s.withAuth(s.handleSubmitStory))

	mux.Handle("GET /api/v1/srs/due", s.withAuth(s.handleSRSDue))
	mux.Handle("POST /api/v1/srs/enroll", s.withAuth(s.handleSRSEnroll))
	mux.Handle("POST /api/v1/srs/enroll-word", s.withAuth(s.handleSRSEnrollWord))
	mux.Handle("POST /api/v1/srs/review", s.withAuth(s.handleSRSReview))
	mux.Handle("GET /api/v1/vocab", s.withAuth(s.handleBrowseVocab))
	mux.Handle("POST /api/v1/vocab/analyze", s.withAuth(s.withRateLimit(s.rl, s.handleAnalyzeWord)))
	mux.Handle("GET /api/v1/vocab/custom", s.withAuth(s.handleListCustomWords))
	mux.Handle("POST /api/v1/vocab/custom", s.withAuth(s.handleCreateCustomWord))
	mux.Handle("DELETE /api/v1/vocab/custom/{word_id}", s.withAuth(s.handleDeleteCustomWord))

	mux.Handle("GET /api/v1/quiz/placement", s.withAuth(s.handleGetPlacement))
	mux.Handle("POST /api/v1/quiz/placement/submit", s.withAuth(s.handleSubmitPlacement))
	mux.Handle("GET /api/v1/quiz/daily", s.withAuth(s.handleGetDailyQuiz))
	mux.Handle("POST /api/v1/quiz/daily/submit", s.withAuth(s.handleSubmitDailyQuiz))
	mux.Handle("GET /api/v1/quiz/mistakes", s.withAuth(s.handleGetQuizMistakes))
	mux.Handle("POST /api/v1/quiz/mistakes/submit", s.withAuth(s.handleSubmitQuizMistakes))
	mux.Handle("GET /api/v1/exam/start", s.withAuth(s.withRateLimit(s.rl, s.handleStartExam)))
	mux.Handle("POST /api/v1/exam/submit", s.withAuth(s.withRateLimit(s.rl, s.handleSubmitExam)))
	mux.Handle("POST /api/v1/duel/create", s.withAuth(s.handleCreateDuel))
	mux.Handle("GET /api/v1/duel/{code}", s.withAuth(s.handleGetDuel))
	mux.Handle("POST /api/v1/duel/{code}/submit", s.withAuth(s.handleSubmitDuel))

	mux.Handle("GET /api/v1/practice/listening", s.withAuth(s.handleGetListening))
	mux.Handle("POST /api/v1/practice/listening/submit", s.withAuth(s.handleSubmitListening))
	mux.Handle("GET /api/v1/practice/builder", s.withAuth(s.handleGetBuilder))
	mux.Handle("POST /api/v1/practice/builder/submit", s.withAuth(s.handleSubmitBuilder))
	mux.Handle("GET /api/v1/practice/dictation", s.withAuth(s.handleGetDictation))
	mux.Handle("POST /api/v1/practice/dictation/submit", s.withAuth(s.handleSubmitDictation))

	mux.Handle("GET /api/v1/cases", s.withAuth(s.handleListCases))
	mux.Handle("POST /api/v1/cases/start", s.withAuth(s.handleStartCases))
	mux.Handle("POST /api/v1/cases/submit", s.withAuth(s.handleSubmitCases))
	mux.Handle("GET /api/v1/verbs", s.withAuth(s.handleListVerbs))
	mux.Handle("POST /api/v1/verbs/start", s.withAuth(s.handleStartVerbs))
	mux.Handle("POST /api/v1/verbs/submit", s.withAuth(s.handleSubmitVerbs))

	mux.Handle("GET /api/v1/leaderboard", s.withAuth(s.handleLeaderboard))
	mux.Handle("POST /api/v1/streak/freeze", s.withAuth(s.handleBuyStreakFreeze))
	mux.Handle("GET /api/v1/ai/history", s.withAuth(s.handleGetAIHistory))
	mux.Handle("POST /api/v1/ai/chat", s.withAuth(s.withRateLimit(s.rl, s.handleAIChat)))
	mux.Handle("POST /api/v1/ai/chat/audio", s.withAuth(s.withRateLimit(s.rl, s.handleAIChatAudio)))
	mux.Handle("DELETE /api/v1/ai/history", s.withAuth(s.handleClearAIHistory))

	mux.Handle("GET /api/v1/roleplay", s.withAuth(s.handleListRolePlays))
	mux.Handle("POST /api/v1/roleplay/{id}/start", s.withAuth(s.handleStartRolePlay))
	mux.Handle("GET /api/v1/roleplay/{id}/history", s.withAuth(s.handleGetRolePlayHistory))
	mux.Handle("POST /api/v1/roleplay/{id}/message", s.withAuth(s.handleRolePlayMessage))
	mux.Handle("POST /api/v1/roleplay/{id}/audio", s.withAuth(s.handleRolePlayAudio))
	mux.Handle("POST /api/v1/roleplay/{id}/finish", s.withAuth(s.handleFinishRolePlay))

	mux.Handle("GET /api/v1/pronunciation/drills", s.withAuth(s.handleGetDrills))
	mux.Handle("POST /api/v1/pronunciation/evaluate", s.withAuth(s.withRateLimit(s.rl, s.handleEvaluatePronunciation)))
	mux.Handle("GET /api/v1/tts", s.withAuth(s.withRateLimit(s.rl, s.handleTTS)))

	sub, _ := fs.Sub(staticFS, "static")
	fileServer := http.FileServer(http.FS(sub))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/sw.js" {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		fileServer.ServeHTTP(w, r)
	})

	return mux
}

// serverError answers 500 and logs the cause at Error level, which also alerts the admins.
// A request the client gave up on is only a warning.
func (s *Server) serverError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	level := slog.LevelError
	if errors.Is(err, context.Canceled) {
		level = slog.LevelWarn
	}
	s.logger.Log(r.Context(), level, "api request failed", "route", r.Pattern, "error", msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": msg})
}

// withRecover turns a handler panic into a 500 and an Error log instead of a bare stderr line.
func (s *Server) withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			s.logger.Error("panic in http handler", "method", r.Method, "path", r.URL.Path, "recover", rec, "stack", string(debug.Stack()))
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		}()
		next.ServeHTTP(w, r)
	})
}

type ctxKey string

const userCtxKey ctxKey = "auth_user"

func (s *Server) withAuth(next func(http.ResponseWriter, *http.Request, db.User)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		initData := strings.TrimSpace(r.Header.Get("X-Telegram-Init-Data"))
		var tgUser telegram.WebAppUser
		if initData != "" {
			u, err := telegram.ValidateInitData(initData, s.botToken, 24*time.Hour)
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid telegram initData"})
				return
			}
			tgUser = u
		} else if s.devMode {
			tgUser = telegram.WebAppUser{
				ID:        100001,
				FirstName: "Demo O‘quvchi",
				Username:  "demo_learner",
			}
		} else {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Telegram-Init-Data"})
			return
		}

		user, err := s.store.UpsertUser(r.Context(), tgUser.ID, tgUser.Username, tgUser.FirstName)
		if err != nil {
			s.serverError(w, r, "failed to load user", err)
			return
		}
		next(w, r, user)
	})
}
