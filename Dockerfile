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

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata wget

WORKDIR /app
COPY --from=builder /out/rus-tili-bot /app/rus-tili-bot
RUN mkdir -p /data

ENV HTTP_ADDR=:8080 \
    DATA_DIR=/data \
    GOMEMLIMIT=96MiB

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/rus-tili-bot"]
