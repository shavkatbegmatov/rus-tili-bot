FROM golang:1.27-alpine AS builder

ENV GOTOOLCHAIN=auto \
    CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN go build -trimpath -ldflags="-s -w -X rus_tili_bot/internal/version.Commit=${VERSION}" -o /out/rus-tili-bot ./cmd/bot

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates tzdata wget curl jq \
    && rm -rf /var/lib/apt/lists/*

# Unprivileged runtime user. The entrypoint starts as root only to hand /data over to it,
# then drops privileges with setpriv (util-linux, part of the base image).
RUN groupadd --system --gid 10001 app \
    && useradd --system --uid 10001 --gid app --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin app \
    && command -v setpriv

WORKDIR /app

# Open-source MIT Piper neural Russian TTS ($0 unlimited Tier-3 fallback, 0 MB idle RAM).
# The release tag and the Hugging Face commit are pinned and every download is checked by
# sha256, so a changed upstream file fails the build instead of shipping silently.
# This layer comes before the app binary so it stays cached between commits.
ARG PIPER_RELEASE=2023.11.14-2
ARG PIPER_SHA256=a50cb45f355b7af1f6d758c1b360717877ba0a398cc8cbe6d2a7a3a26e225992
ARG VOICE_REV=614fc090ceb399b07c52e6c9e4c8cc6523a44b9f
ARG VOICE_ONNX_SHA256=4b728cb782e535c3042df35a7f29c08a720e72ceb3ad681d5bc786db4011fadd
ARG VOICE_JSON_SHA256=f525573fbc96f2f8c07cb4a1299496bd1aee3b807c81a27f408a6a282310491f
RUN set -eu; \
    voice="https://huggingface.co/rhasspy/piper-voices/resolve/${VOICE_REV}/ru/ru_RU/irina/medium"; \
    curl -fsSL "https://github.com/rhasspy/piper/releases/download/${PIPER_RELEASE}/piper_linux_x86_64.tar.gz" -o /tmp/piper.tar.gz; \
    curl -fsSL "${voice}/ru_RU-irina-medium.onnx" -o /tmp/irina.onnx; \
    curl -fsSL "${voice}/ru_RU-irina-medium.onnx.json" -o /tmp/irina.onnx.json; \
    printf '%s  %s\n' \
      "${PIPER_SHA256}" /tmp/piper.tar.gz \
      "${VOICE_ONNX_SHA256}" /tmp/irina.onnx \
      "${VOICE_JSON_SHA256}" /tmp/irina.onnx.json \
      | sha256sum -c -; \
    tar -xzf /tmp/piper.tar.gz -C /app; \
    mv /tmp/irina.onnx /app/piper/ru_RU-irina-medium.onnx; \
    jq '.phoneme_id_map |= with_entries(select((.key | length) == 1))' /tmp/irina.onnx.json > /app/piper/ru_RU-irina-medium.onnx.json; \
    rm -f /tmp/piper.tar.gz /tmp/irina.onnx.json; \
    printf 'Привет\n' | /app/piper/piper --model /app/piper/ru_RU-irina-medium.onnx --output_file /tmp/test.wav; \
    test -s /tmp/test.wav; \
    rm -f /tmp/test.wav

COPY --from=builder /out/rus-tili-bot /app/rus-tili-bot
COPY deploy/docker-entrypoint.sh /app/docker-entrypoint.sh

RUN chmod 755 /app/docker-entrypoint.sh \
    && mkdir -p /data && chown app:app /data

ENV HTTP_ADDR=:8080 \
    DATA_DIR=/data \
    GOMEMLIMIT=96MiB \
    PIPER_BIN=/app/piper/piper \
    PIPER_MODEL=/app/piper/ru_RU-irina-medium.onnx

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/docker-entrypoint.sh"]
CMD ["/app/rus-tili-bot"]
