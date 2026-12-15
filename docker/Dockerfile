# Stage 1: Build Vue 3 + Vite SPA
FROM node:22-slim AS web-builder
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
RUN corepack enable && pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# Stage 2: Build Go single binary with embedded SPA (//go:embed all:dist)
FROM golang:1.26 AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/internal/api/dist ./internal/api/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/preview-server ./cmd/server

# Stage 3: Single lightweight image based on Gotenberg 9 LibreOffice variant
FROM gotenberg/gotenberg:9-libreoffice

USER root
RUN apt-get update && \
    apt-get install -y --no-install-recommends fonts-noto-cjk && \
    rm -rf /var/lib/apt/lists/* && \
    fc-cache -f && \
    mkdir -p /data/cache && \
    chown -R gotenberg:gotenberg /data/cache

COPY --from=go-builder /out/preview-server /usr/local/bin/preview-server
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/preview-server /usr/local/bin/entrypoint.sh

USER gotenberg
VOLUME ["/data/cache"]
EXPOSE 8080

ENV API_BIND_IP=127.0.0.1 \
    API_PORT=3000 \
    API_TIMEOUT=60s \
    API_BODY_LIMIT=50MB \
    API_DISABLE_DOWNLOAD_FROM=true \
    WEBHOOK_DISABLE=true \
    LIBREOFFICE_AUTO_START=false \
    LIBREOFFICE_IDLE_SHUTDOWN_TIMEOUT=3m \
    LIBREOFFICE_MAX_MEMORY=512MB \
    LIBREOFFICE_RESTART_AFTER=10 \
    LIBREOFFICE_DOWNSCALE_IMAGES_TO=2048 \
    LIBREOFFICE_DENY_PRIVATE_IPS=true \
    LIBREOFFICE_MAX_QUEUE_SIZE=2 \
    GOMEMLIMIT=256MiB \
    PREVIEW_PORT=8080 \
    CACHE_DIR=/data/cache \
    CACHE_TTL=24h \
    CACHE_MAX_SIZE_MB=2048 \
    MAX_UPLOAD_SIZE_MB=50 \
    ENABLE_URL_FETCH=false

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["/usr/local/bin/entrypoint.sh"]
