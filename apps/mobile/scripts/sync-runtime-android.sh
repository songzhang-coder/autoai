#!/usr/bin/env bash
# 把 android-arm64 runtime 制品同步进 App assets，供前台服务抽出执行。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../../.." && pwd)"
SRC="${AUTOAI_RUNTIME_ARTIFACTS:-$ROOT/.ws-agents/runtime-artifacts}/autoai-runtime-android-arm64"
DEST="$ROOT/apps/mobile/android/app/src/main/assets/autoai-runtime"
if [ ! -f "$SRC" ]; then
  echo "missing $SRC — run scripts/build-runtime-android.sh first" >&2
  exit 1
fi
mkdir -p "$(dirname "$DEST")"
cp -f "$SRC" "$DEST"
chmod +x "$DEST"
ls -lh "$DEST"
