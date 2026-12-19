#!/usr/bin/env bash
# autobot GitHub Release 预编译产物打包与上传
#
# 用法：
#   scripts/upload-release-assets.sh --version 0.2.14 [--release-id 123456 | --tag v0.2.14]
#        [--server-file dist/server/agent-go]
#        [--runtime-file .ws-agents/runtime-artifacts/autoai-runtime-linux-x64]
#        [--web-dir dist/web]
#        [--out-dir dist/release-assets]
#        [--repo songzhang-coder/autobot]
#        [--token-file ~/.autoai/github-token]
#        [--dry-run]
#
# 产物命名（固定）：
#   autobot-server-linux-x64
#   autoai-runtime-linux-x64
#   autobot-web-<version>.tar.gz
#   SHA256SUMS.txt
#
# 行为：
#   - 从本地构建产物生成 tar/SHA256SUMS（不打印 token；token 只由 python 读文件）；
#   - 通过 GitHub API 上传到指定 release；
#   - 幂等：同名 asset 已存在且大小一致则 SKIP；大小不同则删除旧 asset 后重新上传；
#   - --dry-run 只打包并打印将上传的文件与大小，不调用网络。
#
# 依赖：bash、tar、sha256sum（或 shasum）、python3（标准库 urllib）。
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION=""
RELEASE_ID=""
TAG=""
REPO="songzhang-coder/autobot"
SERVER_FILE="$ROOT_DIR/dist/server/agent-go"
RUNTIME_FILE="$ROOT_DIR/.ws-agents/runtime-artifacts/autoai-runtime-linux-x64"
WEB_DIR="$ROOT_DIR/dist/web"
OUT_DIR="$ROOT_DIR/dist/release-assets"
TOKEN_FILE="${HOME}/.autoai/github-token"
DRY_RUN=0

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="${2:-}"; shift 2 ;;
    --release-id) RELEASE_ID="${2:-}"; shift 2 ;;
    --tag) TAG="${2:-}"; shift 2 ;;
    --repo) REPO="${2:-}"; shift 2 ;;
    --server-file) SERVER_FILE="${2:-}"; shift 2 ;;
    --runtime-file) RUNTIME_FILE="${2:-}"; shift 2 ;;
    --web-dir) WEB_DIR="${2:-}"; shift 2 ;;
    --out-dir) OUT_DIR="${2:-}"; shift 2 ;;
    --token-file) TOKEN_FILE="${2:-}"; shift 2 ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) sed -n '2,32p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

[ -n "$VERSION" ] || { echo "--version is required" >&2; exit 2; }
[ -n "$RELEASE_ID" ] || [ -n "$TAG" ] || { echo "--release-id or --tag is required" >&2; exit 2; }
[ -f "$SERVER_FILE" ] || { echo "server file not found: $SERVER_FILE" >&2; exit 2; }
[ -f "$RUNTIME_FILE" ] || { echo "runtime file not found: $RUNTIME_FILE" >&2; exit 2; }
[ -d "$WEB_DIR" ] || { echo "web dir not found: $WEB_DIR" >&2; exit 2; }
if [ "$DRY_RUN" -eq 0 ] && [ ! -f "$TOKEN_FILE" ]; then
  echo "token file not found: $TOKEN_FILE" >&2
  exit 2
fi

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

mkdir -p "$OUT_DIR"
SERVER_ASSET="$OUT_DIR/autobot-server-linux-x64"
RUNTIME_ASSET="$OUT_DIR/autoai-runtime-linux-x64"
RUNTIME_JSON="${RUNTIME_FILE}.json"
RUNTIME_JSON_ASSET="$OUT_DIR/autoai-runtime-linux-x64.json"
WEB_ASSET="$OUT_DIR/autobot-web-${VERSION}.tar.gz"
SUMS_ASSET="$OUT_DIR/SHA256SUMS.txt"

cp -f "$SERVER_FILE" "$SERVER_ASSET"
cp -f "$RUNTIME_FILE" "$RUNTIME_ASSET"
HAS_RUNTIME_JSON=0
if [ -f "$RUNTIME_JSON" ]; then
  cp -f "$RUNTIME_JSON" "$RUNTIME_JSON_ASSET"
  HAS_RUNTIME_JSON=1
fi
rm -f "$WEB_ASSET"
tar -czf "$WEB_ASSET" -C "$WEB_DIR" .
{
  echo "$(sha256_file "$SERVER_ASSET")  autobot-server-linux-x64"
  echo "$(sha256_file "$RUNTIME_ASSET")  autoai-runtime-linux-x64"
  if [ "$HAS_RUNTIME_JSON" -eq 1 ]; then
    echo "$(sha256_file "$RUNTIME_JSON_ASSET")  autoai-runtime-linux-x64.json"
  fi
  echo "$(sha256_file "$WEB_ASSET")  autobot-web-${VERSION}.tar.gz"
} > "$SUMS_ASSET"

echo "== release assets =="
if [ "$HAS_RUNTIME_JSON" -eq 1 ]; then
  ls -l "$SERVER_ASSET" "$RUNTIME_ASSET" "$RUNTIME_JSON_ASSET" "$WEB_ASSET" "$SUMS_ASSET"
else
  ls -l "$SERVER_ASSET" "$RUNTIME_ASSET" "$WEB_ASSET" "$SUMS_ASSET"
fi
cat "$SUMS_ASSET"

if [ "$DRY_RUN" -eq 1 ]; then
  echo "dry-run: not uploading"
  exit 0
fi

python3 - "$REPO" "$RELEASE_ID" "$TAG" "$TOKEN_FILE" \
  "$SERVER_ASSET" "$RUNTIME_ASSET" "$WEB_ASSET" "$SUMS_ASSET" <<'PY'
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

repo, release_id, tag, token_file = sys.argv[1:5]
files = sys.argv[5:]
runtime_json = os.path.join(os.path.dirname(files[0]), 'autoai-runtime-linux-x64.json')
if os.path.isfile(runtime_json) and runtime_json not in files:
    files.append(runtime_json)
token = open(os.path.expanduser(token_file), encoding='utf-8').read().strip()
if not token:
    raise SystemExit('empty token file')
headers = {
    'Authorization': 'Bearer ' + token,
    'Accept': 'application/vnd.github+json',
    'X-GitHub-Api-Version': '2022-11-28',
}
api = f'https://api.github.com/repos/{repo}'


def request(method, url, data=None, extra=None):
    h = dict(headers)
    if extra:
        h.update(extra)
    req = urllib.request.Request(url, data=data, method=method, headers=h)
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            body = resp.read()
            return resp.status, json.loads(body.decode() or '{}') if body else {}
    except urllib.error.HTTPError as err:
        detail = err.read().decode(errors='replace')[:500]
        raise SystemExit(f'{method} {url} failed: HTTP {err.code} {detail}')


if not release_id:
    status, rel = request('GET', f'{api}/releases/tags/{urllib.parse.quote(tag)}')
    release_id = str(rel['id'])
release_id = str(release_id)
status, rel = request('GET', f'{api}/releases/{release_id}')
print(f"release {rel.get('tag_name')} id={release_id}")

status, listing = request('GET', f'{api}/releases/{release_id}/assets?per_page=100')
rows = listing if isinstance(listing, list) else listing.get('assets', [])
existing = {row['name']: row for row in rows}


def delete_asset(name):
    row = existing.get(name)
    if not row:
        return
    request('DELETE', f"{api}/releases/assets/{row['id']}")
    print(f'DELETED {name} (id={row["id"]})')
    existing.pop(name, None)


for path in files:
    name = os.path.basename(path)
    size = os.path.getsize(path)
    row = existing.get(name)
    if row and row.get('size') == size:
        print(f'SKIP {name} already uploaded size={size}')
        continue
    if row:
        delete_asset(name)
    upload_url = f"https://uploads.github.com/repos/{repo}/releases/{release_id}/assets?name={urllib.parse.quote(name)}"
    with open(path, 'rb') as fh:
        data = fh.read()
    status, asset = request('POST', upload_url, data=data, extra={'Content-Type': 'application/octet-stream'})
    print(f"UPLOADED {asset.get('name')} id={asset.get('id')} size={asset.get('size')} state={asset.get('state')}")

status, final = request('GET', f'{api}/releases/{release_id}/assets?per_page=100')
rows = final if isinstance(final, list) else final.get('assets', [])
print('assets:', [(row['name'], row['size']) for row in rows])
PY
