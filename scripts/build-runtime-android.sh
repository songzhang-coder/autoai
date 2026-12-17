#!/usr/bin/env bash
# 交叉编译 autoai-runtime 到 aarch64-linux-android，写入制品目录。
# 依赖：Android NDK（ANDROID_NDK_HOME 或 ANDROID_NDK_ROOT）、rustup target、cmake。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ART="${AUTOAI_RUNTIME_ARTIFACTS:-${WS_AGENTS_ROOT:-$ROOT/.ws-agents}/runtime-artifacts}"
NDK="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
API="${ANDROID_API:-24}"
TARGET=aarch64-linux-android
TRIPLE="${TARGET}${API}"

if [ -z "$NDK" ] || [ ! -d "$NDK" ]; then
  echo "set ANDROID_NDK_HOME to the NDK root" >&2
  exit 1
fi

HOST="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$HOST" in
  darwin) HOST_TAG=darwin-x86_64 ;;
  linux) HOST_TAG=linux-x86_64 ;;
  *) echo "unsupported build host $HOST" >&2; exit 1 ;;
esac
# Apple Silicon NDK 仍走 darwin-x86_64 toolchain（自带转译）。
TOOLCHAIN="$NDK/toolchains/llvm/prebuilt/$HOST_TAG"
if [ ! -x "$TOOLCHAIN/bin/${TRIPLE}-clang" ]; then
  echo "NDK clang missing: $TOOLCHAIN/bin/${TRIPLE}-clang" >&2
  exit 1
fi

rustup target add "$TARGET" >/dev/null
# cc-rs 认下划线形式；带连字符的名字 bash 无法 export。
export CC_aarch64_linux_android="$TOOLCHAIN/bin/${TRIPLE}-clang"
export AR_aarch64_linux_android="$TOOLCHAIN/bin/llvm-ar"
export CARGO_TARGET_AARCH64_LINUX_ANDROID_LINKER="$TOOLCHAIN/bin/${TRIPLE}-clang"
export ANDROID_NDK_HOME="$NDK"
export ANDROID_NDK_ROOT="$NDK"

cargo build --release --features headless \
  --target "$TARGET" \
  --manifest-path "$ROOT/apps/runtime/Cargo.toml"

SRC="$ROOT/apps/runtime/target/$TARGET/release/autoai-runtime"
NAME="autoai-runtime-android-arm64"
mkdir -p "$ART"
cp -f "$SRC" "$ART/$NAME"
chmod +x "$ART/$NAME"
echo "published $ART/$NAME"
