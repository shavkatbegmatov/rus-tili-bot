FROM golang:alpine AS builder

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

WORKDIR /app
COPY --from=builder /out/rus-tili-bot /app/rus-tili-bot

# Open-source MIT Piper neural Russian TTS ($0 unlimited Tier-3 fallback, 0 MB idle RAM)
RUN curl -fsSL "https://github.com/rhasspy/piper/releases/download/2023.11.14-2/piper_linux_x86_64.tar.gz" -o /tmp/piper.tar.gz \
    && tar -xzf /tmp/piper.tar.gz -C /app \
    && rm -f /tmp/piper.tar.gz \
    && curl -fsSL "https://huggingface.co/rhasspy/piper-voices/resolve/main/ru/ru_RU/irina/medium/ru_RU-irina-medium.onnx" -o /app/piper/ru_RU-irina-medium.onnx \
    && curl -fsSL "https://huggingface.co/rhasspy/piper-voices/resolve/main/ru/ru_RU/irina/medium/ru_RU-irina-medium.onnx.json" -o /app/piper/ru_RU-irina-medium.onnx.json \
    && jq '.phoneme_id_map |= with_entries(select((.key | length) == 1))' /app/piper/ru_RU-irina-medium.onnx.json > /tmp/irina.json \
    && mv /tmp/irina.json /app/piper/ru_RU-irina-medium.onnx.json \
    && printf 'Привет\n' | /app/piper/piper --model /app/piper/ru_RU-irina-medium.onnx --output_file /tmp/test.wav \
    && test -s /tmp/test.wav \
    && rm -f /tmp/test.wav

RUN mkdir -p /data

ENV HTTP_ADDR=:8080 \
    DATA_DIR=/data \
    GOMEMLIMIT=96MiB \
    PIPER_BIN=/app/piper/piper \
    PIPER_MODEL=/app/piper/ru_RU-irina-medium.onnx

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/rus-tili-bot"]
