# ==============================================================================
# Stage 1: 將官方 @discord/embedded-app-sdk 打包為零外部依賴的瀏覽器單檔
# ==============================================================================
FROM node:22-alpine AS sdk-builder
WORKDIR /sdk
RUN npm init -y >/dev/null 2>&1 \
 && npm install --no-audit --no-fund @discord/embedded-app-sdk esbuild >/dev/null 2>&1 \
 && printf 'export * from "@discord/embedded-app-sdk";\n' > entry.js \
 && npx esbuild entry.js --bundle --minify --format=iife --global-name=DiscordSDKLib --outfile=/sdk/discord-sdk.min.js

# ==============================================================================
# Stage 2: 靜態編譯純 Go 後端（CGO_ENABLED=0）
# ==============================================================================
FROM golang:1.24-alpine AS go-builder
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ARG APP_VERSION="DA-UI 0.6.1 (2026-12-07)"
RUN go mod tidy \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X 'github.com/sudo-brew-tea/DA-UI/internal/config.AppVersion=${APP_VERSION}'" \
    -o /out/daui ./cmd/daui

# ==============================================================================
# Stage 3: 極簡非 root 執行環境
# ==============================================================================
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata curl sqlite \
 && addgroup -g 10001 -S daui \
 && adduser -u 10001 -S -G daui -h /app daui

WORKDIR /app
RUN mkdir -p /app/data /app/uploads /app/portal /app/web/activity \
 && chown -R daui:daui /app

COPY --from=go-builder --chown=daui:daui /out/daui /app/daui
COPY --chown=daui:daui web /app/web
COPY --from=sdk-builder --chown=daui:daui /sdk/discord-sdk.min.js /app/web/activity/discord-sdk.min.js

ENV DAUI_LISTEN_HOST=0.0.0.0 \
    DAUI_LISTEN_PORT=20960 \
    DAUI_DATA_DIR=/app/data \
    DAUI_UPLOAD_DIR=/app/uploads \
    DAUI_PORTAL_FILE=/app/portal/index.html \
    DAUI_WEB_DIR=/app/web

USER daui
EXPOSE 20960

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS "http://127.0.0.1:${DAUI_LISTEN_PORT}/api/health" >/dev/null || exit 1

ENTRYPOINT ["/app/daui"]

