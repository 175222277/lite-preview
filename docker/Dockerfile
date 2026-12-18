ARG NODE_IMAGE=node:24.14.1-slim
ARG GO_IMAGE=golang:1.27.4
ARG RUNTIME_IMAGE=gotenberg/gotenberg:9-libreoffice

# Stage 1: Build Vue 3 + Vite SPA
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web-builder
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
ARG NPM_REGISTRY=https://registry.npmjs.org
ENV npm_config_registry=${NPM_REGISTRY} COREPACK_NPM_REGISTRY=${NPM_REGISTRY}
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    corepack enable && pnpm install --frozen-lockfile --registry="${NPM_REGISTRY}"
COPY web/ ./
RUN pnpm build

# Stage 2: Build Go single binary with embedded SPA (//go:embed all:dist)
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go-builder
WORKDIR /src
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY} GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/internal/api/dist ./internal/api/dist
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /out/preview-server ./cmd/server

# Stage 3: Single lightweight image based on Gotenberg 9 LibreOffice variant
FROM ${RUNTIME_IMAGE}
ARG VCS_REF=unknown
ARG DEBIAN_MIRROR=""
LABEL org.opencontainers.image.title="LitePreview" org.opencontainers.image.revision="${VCS_REF}"

USER root
RUN if [ -n "${DEBIAN_MIRROR}" ]; then \
      sed -i "s|http://deb.debian.org|${DEBIAN_MIRROR}|g; s|https://deb.debian.org|${DEBIAN_MIRROR}|g" \
        /etc/apt/sources.list /etc/apt/sources.list.d/*.sources /etc/apt/sources.list.d/*.list 2>/dev/null || true; \
    fi && \
    apt-get update && \
    apt-get install -y --no-install-recommends \
      fonts-noto-cjk \
      poppler-utils \
      tesseract-ocr \
      tesseract-ocr-chi-sim \
      tesseract-ocr-eng && \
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
    API_TIMEOUT=180s \
    API_BODY_LIMIT=1024MB \
    API_DISABLE_DOWNLOAD_FROM=true \
    WEBHOOK_DISABLE=true \
    LIBREOFFICE_AUTO_START=false \
    LIBREOFFICE_IDLE_SHUTDOWN_TIMEOUT=10m \
    LIBREOFFICE_MAX_MEMORY=1024MB \
    LIBREOFFICE_RESTART_AFTER=10 \
    LIBREOFFICE_DOWNSCALE_IMAGES_TO=1280 \
    LIBREOFFICE_DENY_PRIVATE_IPS=true \
    LIBREOFFICE_MAX_QUEUE_SIZE=2 \
    GOMEMLIMIT=256MiB \
    PREVIEW_PORT=8080 \
    CACHE_DIR=/data/cache \
    CACHE_TTL=72h \
    CACHE_MAX_SIZE_MB=12288 \
    MAX_UPLOAD_SIZE_MB=1024 \
    MAX_ARCHIVE_ENTRY_SIZE_MB=300 \
    MAX_ARCHIVE_TOTAL_SIZE_MB=1024 \
    ENABLE_URL_FETCH=false \
    ENABLE_OCR=true \
    OCR_LANGS=chi_sim+eng \
    OCR_DPI=150 \
    OCR_CONCURRENCY=1 \
    OCR_MAX_PAGES=200

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["/usr/local/bin/entrypoint.sh"]
