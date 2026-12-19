#!/usr/bin/env bash
# 校验「Release 资产 sha == 线上部署文件 sha」（只读；不写库、不登录、不重启）。
#
# 用法：
#   scripts/verify-release-assets.sh --tag vX.Y.Z
#        [--repo songzhang-coder/autobot]
#        [--server-file /home/autoai/autoai-check/dist/server/agent-go]
#        [--runtime-file /home/autoai/autoai-check/.ws-agents/runtime-artifacts/autoai-runtime-linux-x64]
#        [--web-dir /home/autoai/autoai-check/dist/web]
#
# 检查项（任一不一致即 FAIL 并退出 1）：
#   1. 下载 Release 的 SHA256SUMS.txt（公开 URL，无需 token）
#   2. 部署的 server 文件 sha256 == SHA256SUMS 中的 autobot-server-linux-x64
#   3. 部署的 runtime 文件 sha256 == SHA256SUMS 中的 autoai-runtime-linux-x64
#   4. 部署的 runtime 清单 .json sha256 == SHA256SUMS 中的 autoai-runtime-linux-x64.json
#   5. 可选的 web 目录：下载 autobot-web-<version>.tar.gz，校验 tar sha 与 SHA256SUMS 一致，
#      并校验部署的 web/index.html 与 tar 内 index.html 哈希一致
#
# 说明：发布标准为 CI 构建产物（见 docs/release-checklist.md）；本脚本用于部署后硬校验。
set -u

TAG=""
REPO="songzhang-coder/autobot"
SERVER_FILE="/home/autoai/autoai-check/dist/server/agent-go"
RUNTIME_FILE="/home/autoai/autoai-check/.ws-agents/runtime-artifacts/autoai-runtime-linux-x64"
WEB_DIR="/home/autoai/autoai-check/dist/web"

while [ $# -gt 0 ]; do
  case "$1" in
    --tag) TAG="${2:-}"; shift 2 ;;
    --repo) REPO="${2:-}"; shift 2 ;;
    --server-file) SERVER_FILE="${2:-}"; shift 2 ;;
    --runtime-file) RUNTIME_FILE="${2:-}"; shift 2 ;;
    --web-dir) WEB_DIR="${2:-}"; shift 2 ;;
    -h|--help) sed -n '2,23p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
[ -n "$TAG" ] || { echo "--tag is required" >&2; exit 2; }
VERSION="${TAG#v}"

PASS=0
FAIL=0
pass() { PASS=$((PASS + 1)); echo "PASS  $*"; }
fail() { FAIL=$((FAIL + 1)); echo "FAIL  $*"; }

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT
BASE="https://github.com/${REPO}/releases/download/${TAG}"

if ! curl -fsSL --max-time 60 -o "${TMP_DIR}/SHA256SUMS.txt" "${BASE}/SHA256SUMS.txt"; then
  fail "无法下载 Release ${TAG} 的 SHA256SUMS.txt (${BASE}/SHA256SUMS.txt)"
  echo "== summary: PASS=${PASS} FAIL=${FAIL} =="
  exit 1
fi
pass "下载 SHA256SUMS.txt (${TAG})"

expected() {
  awk -v name="$1" '{ if (NF>=2) { n=$2; sub(/^\*/, "", n); if (n==name) { print $1; exit } } }' "${TMP_DIR}/SHA256SUMS.txt"
}

check_file() {
  local label="$1" name="$2" file="$3"
  local want got
  want="$(expected "$name")"
  if [ -z "$want" ]; then
    fail "${label}: SHA256SUMS.txt 缺少 ${name}"
    return
  fi
  if [ ! -f "$file" ]; then
    fail "${label}: 部署文件不存在 ${file}"
    return
  fi
  got="$(sha256_file "$file")"
  if [ "$got" = "$want" ]; then
    pass "${label}: ${file} sha256=${got} 与 Release 资产一致"
  else
    fail "${label}: ${file} sha256=${got} 与 Release ${name} (${want}) 不一致"
  fi
}

check_file "server" "autobot-server-linux-x64" "$SERVER_FILE"
check_file "runtime" "autoai-runtime-linux-x64" "$RUNTIME_FILE"
check_file "runtime-manifest" "autoai-runtime-linux-x64.json" "${RUNTIME_FILE}.json"

if [ -d "$WEB_DIR" ]; then
  WEB_NAME="autobot-web-${VERSION}.tar.gz"
  want_web="$(expected "$WEB_NAME")"
  if [ -z "$want_web" ]; then
    fail "web: SHA256SUMS.txt 缺少 ${WEB_NAME}"
  elif ! curl -fsSL --max-time 120 -o "${TMP_DIR}/${WEB_NAME}" "${BASE}/${WEB_NAME}"; then
    fail "web: 无法下载 ${WEB_NAME}"
  else
    got_web="$(sha256_file "${TMP_DIR}/${WEB_NAME}")"
    if [ "$got_web" != "$want_web" ]; then
      fail "web: 下载的 ${WEB_NAME} sha256=${got_web} 与 SHA256SUMS (${want_web}) 不一致"
    else
      pass "web: ${WEB_NAME} sha256=${got_web} 与 SHA256SUMS 一致"
      mkdir -p "${TMP_DIR}/web"
      tar -xzf "${TMP_DIR}/${WEB_NAME}" -C "${TMP_DIR}/web"
      if [ ! -f "${WEB_DIR}/index.html" ]; then
        fail "web: 部署目录缺少 ${WEB_DIR}/index.html"
      elif [ "$(sha256_file "${WEB_DIR}/index.html")" != "$(sha256_file "${TMP_DIR}/web/index.html")" ]; then
        fail "web: 部署 index.html 与 Release web 包内 index.html 不一致"
      else
        pass "web: 部署 index.html 与 Release web 包一致"
      fi
    fi
  fi
fi

echo "== summary: PASS=${PASS} FAIL=${FAIL} =="
[ "$FAIL" -eq 0 ] || exit 1
exit 0
