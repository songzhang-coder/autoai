#!/usr/bin/env bash
# 本机无 Google NDK 完整工具链时：用「拷贝/空操作」替代 llvm-strip，
# 避免 AGP stripDebugDebugSymbols 写空目录导致 APK 丢 libflutter.so。
set -euo pipefail

ANDROID_HOME="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/opt/homebrew/share/android-commandlinetools}}"
NDK_VER="${FLUTTER_NDK_VERSION:-28.2.13676358}"
NDK="$ANDROID_HOME/ndk/$NDK_VER"
if [[ ! -d "$NDK" ]]; then
  echo "ndk missing: $NDK" >&2
  exit 1
fi

stub="$(mktemp)"
cat >"$stub" <<'EOF'
#!/bin/bash
out=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-o" ]; then out="$a"; fi
  prev="$a"
done
input=""
for a in "$@"; do
  case "$a" in
    -*) ;;
    *) input="$a" ;;
  esac
done
if [ -n "$out" ] && [ -n "$input" ] && [ -f "$input" ]; then
  cp -f "$input" "$out"
  exit 0
fi
exit 0
EOF
chmod +x "$stub"

for pre in darwin-x86_64 darwin-arm64 linux-x86_64; do
  bin="$NDK/toolchains/llvm/prebuilt/$pre/bin"
  [[ -d "$bin" ]] || continue
  cp "$stub" "$bin/llvm-strip"
  cp "$stub" "$bin/llvm-objcopy"
  echo "patched $bin/llvm-strip"
done
rm -f "$stub"
