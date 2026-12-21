package webapi

import "net/http"

// contentSecurityPolicy limits the Mini App to its own code plus Telegram's WebApp SDK, so an
// injected <script> or a script from another origin cannot run.
//   - style-src 'unsafe-inline': the UI renders style="" attributes through innerHTML and the
//     Telegram SDK adds <style> elements.
//   - media-src blob: TTS audio is fetched and played from an object URL.
//   - frame-ancestors: Telegram Web (web.telegram.org) shows Mini Apps in an iframe; the mobile
//     and desktop apps use a webview and are not affected by it.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' https://telegram.org/js/telegram-web-app.js; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"media-src 'self' blob:; " +
	"connect-src 'self'; " +
	"worker-src 'self'; " +
	"manifest-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'self' https://*.telegram.org"

// withSecurityHeaders adds browser hardening headers to every response.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		// The page URL carries Telegram's launch parameters in its fragment; send no referrer.
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
