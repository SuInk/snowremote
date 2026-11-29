#!/usr/bin/env bash
# Builds the native iOS app (ios/): the Go core as an XCFramework with gomobile, then the SwiftUI
# app with xcodebuild.
#
#   scripts/build-ios-native.sh sim             # build for the simulator
#   scripts/build-ios-native.sh device [UDID]   # build, sign, install and launch on an iPhone
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export DEVELOPER_DIR="${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}"
export PATH="$ROOT_DIR/.toolchains/go/bin:$(go env GOPATH 2>/dev/null || echo "$HOME/go")/bin:$HOME/go/bin:$PATH"

MODE="${1:-sim}"
FW="$ROOT_DIR/ios/Frameworks/Mobilecore.xcframework"

if ! command -v gomobile >/dev/null; then
  go install golang.org/x/mobile/cmd/gomobile@latest
fi

# Rebuild the core when any Go file changed since the last build.
if [[ ! -d "$FW" ]] || [[ -n "$(find mobilecore internal -name '*.go' -newer "$FW" -print -quit)" ]]; then
  echo "== 打包 Go 核心 (gomobile)…"
  TARGETS="ios,iossimulator"
  rm -rf "$FW"
  gomobile bind -target="$TARGETS" -iosversion=17.0 -ldflags="-s -w" -o "$FW" ./mobilecore
fi

DERIVED="$ROOT_DIR/ios/build"
case "$MODE" in
  sim)
    echo "== 编译模拟器版…"
    xcodebuild -project ios/AnyRemote.xcodeproj -scheme AnyRemote -configuration Debug \
      -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' \
      -derivedDataPath "$DERIVED" CODE_SIGNING_ALLOWED=NO build | tail -n 3
    echo "$DERIVED/Build/Products/Debug-iphonesimulator/AnyRemote.app"
    ;;
  device)
    DEVICE="${2:-${DEVICE:-}}"
    if [[ -z "$DEVICE" ]]; then
      DEVICE="$(xcrun devicectl list devices 2>/dev/null | awk '!/unavailable/ && (/connected/ || /available/) && /physical/ {for (i=1;i<=NF;i++) if ($i ~ /^[0-9A-F]{8}-[0-9A-F]{16}$/) {print $i; exit}}')"
    fi
    [[ -n "$DEVICE" ]] || { echo "没找到已连接的 iPhone"; exit 1; }
    echo "== 编译真机版 ($DEVICE)…"
    xcodebuild -project ios/AnyRemote.xcodeproj -scheme AnyRemote -configuration Release \
      -destination "id=$DEVICE" -derivedDataPath "$DERIVED" -allowProvisioningUpdates \
      CURRENT_PROJECT_VERSION="$(date +%Y%m%d%H%M)" build | tail -n 3
    APP="$DERIVED/Build/Products/Release-iphoneos/AnyRemote.app"
    xcrun devicectl device install app --device "$DEVICE" "$APP"
    xcrun devicectl device process launch --device "$DEVICE" --terminate-existing dev.suink.anyremote || \
      echo "已安装（手机锁屏时，解锁后点桌面上的 AnyRemote 打开）。"
    ;;
  *)
    echo "用法: $0 sim | device [UDID]"; exit 2 ;;
esac
