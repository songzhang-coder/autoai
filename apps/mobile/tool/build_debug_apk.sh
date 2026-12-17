#!/usr/bin/env bash
# 本地打 arm64 debug APK：不走 Google sdkmanager，并用「拷贝式」llvm-strip，避免 AGP 把 so 剥空。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export ANDROID_HOME="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/opt/homebrew/share/android-commandlinetools}}"
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
FAKE_BIN="${TMPDIR:-/tmp}/fake-android-bin"
mkdir -p "$FAKE_BIN"
cat >"$FAKE_BIN/sdkmanager" <<'EOF'
#!/bin/bash
exit 0
EOF
chmod +x "$FAKE_BIN/sdkmanager"
"$ROOT/tool/ensure_local_ndk_strip.sh"
export PATH="$FAKE_BIN:/opt/homebrew/bin:${PATH:-}"
cd "$ROOT/android"
./gradlew :app:assembleDebug \
  -Ptarget-platform=android-arm64 \
  -Ptarget=lib/main.dart \
  -Pbase-application-name=android.app.Application \
  -Pdart-obfuscation=false \
  -Ptrack-widget-creation=true \
  -Ptree-shake-icons=false \
  -Pflutter.androidSdkRoot="$ANDROID_HOME" \
  -Pflutter.installedNdkVersions="${FLUTTER_NDK_VERSION:-28.2.13676358}" \
  -Pflutter.sdkManagerPath="$FAKE_BIN/sdkmanager" \
  --no-daemon
APK="$ROOT/build/app/outputs/apk/debug/app-debug.apk"
ls -lh "$APK"
unzip -l "$APK" | grep 'libflutter.so'
echo "APK=$APK"
