#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${LITE_PREVIEW_URL:-http://10.1.100.98/lite-preview}"
BASE_URL="${BASE_URL%/}"

if [[ $# -lt 1 ]]; then
  printf '用法: %s <文件路径> [水印文字]\n' "$0" >&2
  printf '示例: %s ./test-docs/sample.docx\n' "$0" >&2
  exit 2
fi

FILE_PATH="$1"
WATERMARK="${2:-}"

if [[ ! -f "$FILE_PATH" ]]; then
  printf '文件不存在: %s\n' "$FILE_PATH" >&2
  exit 1
fi

curl_args=(
  -sS
  -w $'\n%{http_code}'
  -X POST
  "${BASE_URL}/api/v1/upload"
  -F "file=@${FILE_PATH}"
)

if [[ -n "$WATERMARK" ]]; then
  curl_args+=(-F "watermark=${WATERMARK}")
fi

if [[ -n "${API_SECRET:-}" ]]; then
  curl_args+=(-H "X-API-Key: ${API_SECRET}")
fi

resp="$(curl "${curl_args[@]}")"
http_code="${resp##*$'\n'}"
body="${resp%$'\n'*}"

if [[ "$http_code" -lt 200 || "$http_code" -ge 300 ]]; then
  printf '上传失败 (HTTP %s): %s\n' "$http_code" "$body" >&2
  exit 1
fi

origin="$(printf '%s' "$BASE_URL" | sed -E 's#^(https?://[^/]+).*#\1#')"

python3 - "$body" "$BASE_URL" "$origin" <<'PY'
import json, sys

body, base_url, origin = sys.argv[1], sys.argv[2], sys.argv[3]
data = json.loads(body)
preview_path = data.get("previewUrl") or f"/view/{data['id']}"
if preview_path.startswith("http://") or preview_path.startswith("https://"):
    full_url = preview_path
elif preview_path.startswith("/view/"):
    full_url = f"{base_url}{preview_path}"
else:
    full_url = f"{origin}{preview_path}"

print(f"文件: {data.get('filename')} (mode={data.get('mode')}, id={data.get('id')})")
print(f"预览地址: {full_url}")
PY
