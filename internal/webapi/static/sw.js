const SHELL_CACHE = "rusedu-shell-v1.20.0";
const TTS_CACHE = "rusedu-tts-v1";
const MAX_TTS_ITEMS = 120;

self.addEventListener("install", (event) => {
  self.skipWaiting();
  event.waitUntil(
    caches.open(SHELL_CACHE).then((cache) =>
      cache.addAll(["/", "/styles.css?v=1.20.0", "/app.js?v=1.20.0", "/manifest.webmanifest"]).catch(() => {})
    )
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys
          .filter((k) => k !== SHELL_CACHE && k !== TTS_CACHE)
          .map((k) => caches.delete(k))
      )
    ).then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Cache-first for immutable TTS audio responses (bounded to MAX_TTS_ITEMS).
  if (url.pathname === "/api/v1/tts") {
    event.respondWith(
      caches.open(TTS_CACHE).then(async (cache) => {
        const hit = await cache.match(req);
        if (hit) return hit;
        const res = await fetch(req);
        if (res.ok) {
          await cache.put(req, res.clone());
          const keys = await cache.keys();
          if (keys.length > MAX_TTS_ITEMS) {
            await cache.delete(keys[0]);
          }
        }
        return res;
      })
    );
    return;
  }

  // Never cache dynamic API endpoints.
  if (url.pathname.startsWith("/api/") || url.pathname === "/healthz") return;

  // Network-first for static app shell so updates deploy quickly.
  event.respondWith(
    fetch(req)
      .then((res) => {
        if (res.ok) {
          const clone = res.clone();
          caches.open(SHELL_CACHE).then((cache) => cache.put(req, clone)).catch(() => {});
        }
        return res;
      })
      .catch(() => caches.match(req))
  );
});
