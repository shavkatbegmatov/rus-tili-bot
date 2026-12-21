package webapi

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"rus_tili_bot/internal/db"
)

type rlBucket struct {
	tokens   float64
	lastFill time.Time
}

// rateLimiter is a small concurrency-safe per-user token bucket limiter.
type rateLimiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	buckets map[string]*rlBucket
	now     func() time.Time
}

func newRateLimiter(perMinute int, burst int) *rateLimiter {
	if perMinute < 1 {
		perMinute = 25
	}
	if burst < 1 {
		burst = 10
	}
	return &rateLimiter{
		rate:    float64(perMinute) / 60.0,
		burst:   float64(burst),
		buckets: make(map[string]*rlBucket),
		now:     time.Now,
	}
}

func (rl *rateLimiter) allow(key string) bool {
	if rl == nil {
		return true
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	if len(rl.buckets) > 4096 {
		cutoff := now.Add(-10 * time.Minute)
		for k, b := range rl.buckets {
			if b.lastFill.Before(cutoff) {
				delete(rl.buckets, k)
			}
		}
	}
	b, ok := rl.buckets[key]
	if !ok {
		rl.buckets[key] = &rlBucket{tokens: rl.burst - 1, lastFill: now}
		return true
	}
	elapsed := now.Sub(b.lastFill).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rl.rate
		if b.tokens > rl.burst {
			b.tokens = rl.burst
		}
		b.lastFill = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (s *Server) withRateLimit(rl *rateLimiter, next func(http.ResponseWriter, *http.Request, db.User)) func(http.ResponseWriter, *http.Request, db.User) {
	return func(w http.ResponseWriter, r *http.Request, user db.User) {
		key := fmt.Sprintf("u:%d:%s", user.TelegramID, r.Pattern)
		if !rl.allow(key) {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{
				"error": "juda ko‘p so‘rov yuborildi, biroz kuting",
			})
			return
		}
		next(w, r, user)
	}
}
