#!/usr/bin/env bash
# 交叉编译 desk-worker（默认 linux/amd64）到 WS_AGENTS_ROOT/desk-worker-artifacts。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ART="${AUTOAI_DESK_WORKER_ARTIFACTS:-${WS_AGENTS_ROOT:-$ROOT/.ws-agents}/desk-worker-artifacts}"
OS="${GOOS:-linux}"
ARCH="${GOARCH:-amd64}"
mkdir -p "$ART"
out="$ART/desk-worker-${OS}-${ARCH}"
(
  cd "$ROOT/apps/server"
  GOOS="$OS" GOARCH="$ARCH" CGO_ENABLED=0 go build -o "$out" ./cmd/desk-worker
)
# 网关下载默认名（与交叉产物同名时跳过）
default="$ART/desk-worker-linux-amd64"
if [ "$out" != "$default" ]; then
  cp -f "$out" "$default"
fi
echo "wrote $out"
