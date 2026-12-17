#!/usr/bin/env bash
# Image smoke test, run in CI before the image is pushed and deployed.
#
# Starts the image the way production does: as root, on a /data volume that an older
# root-run image already wrote to. Then checks that the bot dropped to the "app" user,
# took over the old files, answers /healthz and can synthesize speech with Piper.
#
# Usage: smoke-test-image.sh <image>
set -euo pipefail

image="${1:?usage: smoke-test-image.sh <image>}"
name="rus-tili-bot-smoke-$$"
volume="rus-tili-bot-smoke-data-$$"
port=18080

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "--- container logs ---"
    docker logs "$name" 2>&1 | tail -50 || true
  fi
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$volume" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

fail() {
  echo "::error::$*"
  exit 1
}

# A volume as left behind by the previous (root) image.
docker volume create "$volume" >/dev/null
docker run --rm -v "$volume:/data" --entrypoint sh "$image" \
  -c 'mkdir -p /data/tts_cache && echo legacy > /data/legacy-root-file && chown -R root:root /data'

docker run -d --name "$name" -p "127.0.0.1:${port}:8080" -v "$volume:/data" \
  -e DEV_MODE=true -e TELEGRAM_BOT_TOKEN= -e GEMINI_API_KEY= \
  "$image" >/dev/null

base="http://127.0.0.1:${port}"
for _ in $(seq 1 30); do
  if curl -fsS --max-time 2 "$base/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 1
done
health=$(curl -fsS --max-time 5 "$base/healthz") || fail "/healthz did not answer"
echo "healthz: $health"
echo "$health" | jq -e '.status == "ok" and .sqlite == "wal"' >/dev/null || fail "unexpected /healthz: $health"

uid=$(docker exec "$name" grep '^Uid:' /proc/1/status | awk '{print $2}')
[ "$uid" = "10001" ] || fail "bot runs as uid $uid, expected 10001 (app)"
echo "bot process uid: $uid"

for f in /data/legacy-root-file /data/tts_cache /data/rus_tili_bot.db; do
  owner=$(docker exec "$name" stat -c '%U' "$f") || fail "$f is missing"
  [ "$owner" = "app" ] || fail "$f is owned by $owner, expected app"
done
echo "data volume owned by app"

# Piper must work as the unprivileged user and write into the cache volume.
phrase=$(curl -fsS "$base/api/v1/pronunciation/drills" | jq -r '.drills[0].ru')
[ -n "$phrase" ] && [ "$phrase" != "null" ] || fail "no drill phrase to synthesize"
ctype=$(curl -fsS -G --max-time 60 -o /tmp/smoke-tts.wav -w '%{content_type}' --data-urlencode "text=${phrase}" "$base/api/v1/tts") \
  || fail "TTS request failed for: $phrase"
[ "$ctype" = "audio/wav" ] && [ "$(head -c 4 /tmp/smoke-tts.wav)" = "RIFF" ] || fail "TTS did not return WAV (content-type: $ctype)"
echo "piper tts ok: $(stat -c %s /tmp/smoke-tts.wav) bytes for \"$phrase\""
rm -f /tmp/smoke-tts.wav

echo "smoke test passed"
