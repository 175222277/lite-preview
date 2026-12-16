#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

revision="$(git rev-parse HEAD)"
if [[ -n "$(git status --porcelain)" ]]; then
  revision="$revision-dirty"
fi
mode="${1:-load}"
builder="${BUILDX_BUILDER:-}"
image="${LITE_PREVIEW_IMAGE:-lite-preview:local}"
mtu_dev="${LITE_PREVIEW_MTU_DEV:-}"
mtu_value="${LITE_PREVIEW_MTU:-1320}"

# ---------------------- 内网专线 MTU 兜底 ----------------------
# 规避部分链路（如手机热点）下 PMTU 黑洞导致 BuildKit TLS ClientHello 超时。
resolve_mtu_dev() {
  local registry_host="${registry%%:*}"
  ip route get "$registry_host" 2>/dev/null |
    sed -n 's/.*[[:space:]]dev[[:space:]]\+\([^[:space:]]\+\).*/\1/p' |
    head -n1 || true
}

ensure_mtu() {
  local registry_host="${registry%%:*}"
  if [[ -z "$mtu_dev" ]]; then
    mtu_dev="$(resolve_mtu_dev)"
    if [[ -z "$mtu_dev" ]]; then
      printf '!!! 无法推导到 %s 的出口接口，跳过 MTU 调整\n' "$registry_host" >&2
      return 0
    fi
    printf '==> 到 %s 的出口接口：%s\n' "$registry_host" "$mtu_dev"
  fi

  if ! ip link show "$mtu_dev" >/dev/null 2>&1; then
    printf '==> 跳过 MTU 调整：接口 %s 不存在\n' "$mtu_dev"
    return 0
  fi

  local current
  current="$(cat "/sys/class/net/${mtu_dev}/mtu")"
  if (( current <= mtu_value )); then
    printf '==> %s MTU 已为 %s（<= %s），无需调整\n' "$mtu_dev" "$current" "$mtu_value"
    return 0
  fi

  printf '==> 将 %s MTU 由 %s 调整为 %s（规避 PMTU 黑洞）\n' "$mtu_dev" "$current" "$mtu_value"
  if ! sudo ip link set dev "$mtu_dev" mtu "$mtu_value"; then
    printf '!!! %s MTU 调整失败，构建可能因 TLS 握手超时而失败\n' "$mtu_dev" >&2
  fi
}

case "$mode" in
  load) ;;
  internal)
    registry="${LITE_PREVIEW_REGISTRY_HOST:-10.1.230.20}"
    image="${LITE_PREVIEW_IMAGE:-$registry/ljwang0518/lite-preview:latest}"
    NODE_IMAGE="${NODE_IMAGE:-$registry/library/node:24.14.1-slim}"
    GO_IMAGE="${GO_IMAGE:-$registry/library/golang:1.27.4}"
    RUNTIME_IMAGE="${RUNTIME_IMAGE:-gotenberg/gotenberg:9-libreoffice}"
    GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
    NPM_REGISTRY="${NPM_REGISTRY:-https://registry.npmmirror.com}"
    DEBIAN_MIRROR="${DEBIAN_MIRROR:-https://mirrors.tuna.tsinghua.edu.cn}"
    builder="${builder:-harborbuilder-user}"
    if ! docker buildx inspect "$builder" >/dev/null 2>&1; then
      printf '无法访问 Buildx builder「%s」，请先配置当前用户的 builder。\n' "$builder" >&2
      exit 1
    fi
    ;;
  *)
    printf 'Usage: %s [load|internal] [linux/amd64|linux/arm64 ...]\n' "$0" >&2
    exit 2
    ;;
esac

if (( $# )); then
  shift
fi
if (( $# == 0 )); then
  if [[ "$mode" == load ]]; then
    set -- "linux/$(docker version --format '{{.Server.Arch}}')"
  else
    set -- linux/amd64 linux/arm64
  fi
fi
for platform in "$@"; do
  case "$platform" in
    linux/amd64|linux/arm64) ;;
    *) printf 'Unsupported platform: %s\n' "$platform" >&2; exit 2 ;;
  esac
done

build_args=(--build-arg "VCS_REF=$revision")
if [[ -n "$builder" ]]; then
  build_args+=(--builder "$builder")
fi
for arg in NODE_IMAGE GO_IMAGE RUNTIME_IMAGE NPM_REGISTRY GOPROXY DEBIAN_MIRROR; do
  if [[ -n "${!arg:-}" ]]; then
    build_args+=(--build-arg "$arg=${!arg}")
  fi
done

if [[ "$mode" == internal ]]; then
  platforms=$(IFS=,; printf '%s' "$*")
  ensure_mtu
  docker buildx build -f docker/Dockerfile --platform "$platforms" \
    --output "type=registry" "${build_args[@]}" --tag "$image" .
  printf '==> Pushed: %s (%s)\n' "$image" "$platforms"
  exit 0
fi

for platform in "$@"; do
  docker buildx build -f docker/Dockerfile --platform "$platform" \
    --load "${build_args[@]}" --tag "$image" .
done
