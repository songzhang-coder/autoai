#!/usr/bin/env bash
# 校验 GHCR 镜像 manifest（匿名可拉取时无需凭据；token 不打印）。
#
# 重要：GHCR 返回的是 OCI image index，请求 manifest 时必须带
#   Accept: application/vnd.oci.image.index.v1+json
# 只带 docker v2 的 Accept 会得到 404（不是权限问题）。
#
# 用法：
#   scripts/check-ghcr-image.sh [--repository ghcr.io/songzhang-coder/autobot]
#        [--tag latest] [--expect-digest sha256:...] [--expect-platforms linux/amd64,linux/arm64]
#
# 除双平台外，还断言 manifest list 不含 unknown/*（buildx provenance 附属 manifest）。
# 退出码：0 全部通过；1 任一检查失败。
set -euo pipefail

REPOSITORY="ghcr.io/songzhang-coder/autobot"
TAG="latest"
EXPECT_DIGEST=""
EXPECT_PLATFORMS="linux/amd64,linux/arm64"

while [ $# -gt 0 ]; do
  case "$1" in
    --repository) REPOSITORY="${2:-}"; shift 2 ;;
    --tag) TAG="${2:-}"; shift 2 ;;
    --expect-digest) EXPECT_DIGEST="${2:-}"; shift 2 ;;
    --expect-platforms) EXPECT_PLATFORMS="${2:-}"; shift 2 ;;
    -h|--help) sed -n '2,13p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

HOST="${REPOSITORY%%/*}"
REPO_PATH="${REPOSITORY#*/}"
if [ "$HOST" != "ghcr.io" ]; then
  echo "only ghcr.io is supported (got $HOST)" >&2
  exit 2
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

TOKEN="$(curl -fsS --max-time 30 "https://ghcr.io/token?scope=repository:${REPO_PATH}:pull" \
  | sed -n 's/.*"token":"\([^"]*\)".*/\1/p' | head -1)"
if [ -z "$TOKEN" ]; then
  echo "FAIL  无法获取匿名 token（包可能为私有；可 docker login ghcr.io 后重试）" >&2
  exit 1
fi
pass() { echo "PASS  $*"; }
fail() { echo "FAIL  $*" >&2; FAILED=1; }
FAILED=0

ACCEPT='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json'
CODE="$(curl -sS --max-time 30 -D "${TMP_DIR}/headers" -o "${TMP_DIR}/manifest.json" -w '%{http_code}' \
  -H "Authorization: Bearer ${TOKEN}" -H "Accept: ${ACCEPT}" \
  "https://ghcr.io/v2/${REPO_PATH}/manifests/${TAG}")"
unset TOKEN

if [ "$CODE" = "200" ]; then
  pass "manifest ${REPOSITORY}:${TAG} HTTP 200（OCI Accept 头）"
else
  fail "manifest ${REPOSITORY}:${TAG} HTTP ${CODE}（确认镜像存在且包为 Public）"
fi

DIGEST="$(grep -i '^docker-content-digest:' "${TMP_DIR}/headers" | tr -d '\r' | awk '{print $2}' | head -1)"
if [ -n "$DIGEST" ]; then
  pass "digest=${DIGEST}"
else
  fail "响应缺少 docker-content-digest 头"
fi

PLATFORMS="$(python3 - "${TMP_DIR}/manifest.json" <<'PY'
import json, sys
try:
    d = json.load(open(sys.argv[1], encoding="utf-8"))
except Exception:
    print("")
    raise SystemExit(0)
seen = []
for m in d.get("manifests", []) or []:
    p = m.get("platform") or {}
    os_name, arch = p.get("os"), p.get("architecture")
    if os_name and arch:
        seen.append(f"{os_name}/{arch}")
print(",".join(sorted(set(seen))))
PY
)"
if [ -n "$PLATFORMS" ]; then
  echo "INFO  platforms=${PLATFORMS}"
else
  echo "INFO  platforms=<single manifest or no platform list>"
fi

# 无条件断言：index 不应包含 buildx provenance 附属 manifest（unknown/unknown）。
UNKNOWN_PLATFORMS="$(printf '%s\n' "$PLATFORMS" | tr ',' '\n' | grep -E '^unknown/' || true)"
if [ -n "$UNKNOWN_PLATFORMS" ]; then
  fail "manifest 含 unknown 平台（应为 provenance 附属 manifest）：$(printf '%s' "$UNKNOWN_PLATFORMS" | tr '\n' ',')"
else
  pass "无 unknown 平台（无 provenance 附属 manifest）"
fi

if [ -n "$EXPECT_DIGEST" ]; then
  if [ "$DIGEST" = "$EXPECT_DIGEST" ]; then
    pass "digest 符合预期"
  else
    fail "digest=${DIGEST} != 预期 ${EXPECT_DIGEST}"
  fi
fi

if [ -n "$EXPECT_PLATFORMS" ]; then
  IFS=',' read -r -a WANT <<< "$EXPECT_PLATFORMS"
  for want in "${WANT[@]}"; do
    want="$(echo "$want" | tr -d '[:space:]')"
    [ -n "$want" ] || continue
    case ",${PLATFORMS}," in
      *",${want},"*) pass "platform ${want} 已包含" ;;
      *) fail "platform ${want} 不在 manifest list（实际：${PLATFORMS:-无}）" ;;
    esac
  done
fi

if [ "$FAILED" -ne 0 ]; then
  echo "== check-ghcr-image: FAIL ==" >&2
  exit 1
fi
echo "== check-ghcr-image: PASS =="
