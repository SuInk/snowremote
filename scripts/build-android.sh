#!/usr/bin/env bash
# Builds the native Android app (android/): the Go core as an AAR with gomobile, then the Compose
# app with Gradle, and installs it on the running emulator or a phone plugged in over USB.
#
#   scripts/build-android.sh            # build, install and launch on the one device adb sees
#   scripts/build-android.sh build      # only build the APK
#   scripts/build-android.sh release    # the release APK, signed with the release key, as dist/anyremote.apk
#   ANDROID_SERIAL=emulator-5554 scripts/build-android.sh   # pick a device when several are attached
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
if [[ -z "${JAVA_HOME:-}" ]]; then
  for j in "$HOME/.local/opt/jdk17/Contents/Home" "/Applications/Android Studio.app/Contents/jbr/Contents/Home"; do
    [[ -x "$j/bin/java" ]] && export JAVA_HOME="$j" && break
  done
fi
NDK_DIR="$(ls -d "$ANDROID_HOME"/ndk/* 2>/dev/null | sort -V | tail -1)"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$NDK_DIR}"
export PATH="$ROOT_DIR/.toolchains/go/bin:$(go env GOPATH 2>/dev/null || echo "$HOME/go")/bin:$HOME/go/bin:$ANDROID_HOME/platform-tools:$PATH"

MODE="${1:-run}"
AAR="$ROOT_DIR/android/app/libs/mobilecore.aar"

if ! command -v gomobile >/dev/null; then
  go install golang.org/x/mobile/cmd/gomobile@latest
fi

# Rebuild the core when any Go file changed since the last build.
if [[ ! -f "$AAR" ]] || [[ -n "$(find mobilecore internal -name '*.go' -newer "$AAR" -print -quit)" ]]; then
  echo "== 打包 Go 核心 (gomobile, Android)…"
  mkdir -p "$(dirname "$AAR")"
  gomobile bind -target=android/arm64,android/amd64 -androidapi 26 -ldflags="-s -w -checklinkname=0" -o "$AAR" ./mobilecore
  rm -f "${AAR%.aar}-sources.jar"
fi

GRADLE="$ROOT_DIR/android/gradlew"
[[ -x "$GRADLE" ]] || GRADLE="$(command -v gradle || echo "$HOME/.local/opt/gradle-8.14.3/bin/gradle")"

if [[ "$MODE" == "release" ]]; then
  echo "== 编译发布版 (Gradle)…"
  (cd android && "$GRADLE" --quiet assembleRelease)
  mkdir -p "$ROOT_DIR/dist"
  cp "$ROOT_DIR/android/app/build/outputs/apk/release/app-release.apk" "$ROOT_DIR/dist/anyremote.apk"
  echo "APK: $ROOT_DIR/dist/anyremote.apk"
  exit 0
fi

echo "== 编译 App (Gradle)…"
(cd android && "$GRADLE" --quiet assembleDebug)
APK="$ROOT_DIR/android/app/build/outputs/apk/debug/app-debug.apk"
echo "APK: $APK"

[[ "$MODE" == "build" ]] && exit 0

echo "== 安装到 $(adb get-serialno)…"
adb install -r "$APK" >/dev/null
adb shell am start -n com.anyremote.app/.ui.MainActivity >/dev/null
echo "已启动"
