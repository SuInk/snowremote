#!/usr/bin/env bash
# Builds the native iOS app (ios/): the Go core as an XCFramework with gomobile, then the SwiftUI
# app with xcodebuild.
#
#   scripts/build-ios-native.sh sim                # build for the simulator
#   scripts/build-ios-native.sh device [UDID]      # build, sign, install and launch on an iPhone
#   scripts/build-ios-native.sh release [OUT.ipa]  # package release IPA versioned from mygo.json
#                                                  # (default dist/anyremote.ipa)
#   scripts/build-ios-native.sh ipa [OUT.ipa]      # alias for release
#
# When IOS_EXPORT_OPTIONS_PLIST points to an ExportOptions.plist (Ad-Hoc / App Store / Developer ID),
# release archives and exports with Xcode signing; otherwise it produces an ad-hoc signed arm64 IPA
# ready for SideStore / AltStore / Sideloadly / TrollStore / Apple Configurator re-signing.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export DEVELOPER_DIR="${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}"
export PATH="$ROOT_DIR/.toolchains/go/bin:$(go env GOPATH 2>/dev/null || echo "$HOME/go")/bin:$HOME/go/bin:$PATH"

MODE="${1:-sim}"
[[ "$MODE" == "ipa" ]] && MODE="release"
FW="$ROOT_DIR/ios/Frameworks/Mobilecore.xcframework"

# gomobile runs gobind, so both are needed; go.mod says which version of golang.org/x/mobile.
if ! command -v gomobile >/dev/null || ! command -v gobind >/dev/null; then
  go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
fi

# Rebuild the core when any Go file changed since the last build, and always for a release.
if [[ "$MODE" == "release" ]] || [[ ! -d "$FW" ]] || [[ -n "$(find mobilecore internal -name '*.go' -newer "$FW" -print -quit)" ]]; then
  echo "== 打包 Go 核心 (gomobile, iOS)…"
  TARGETS="ios,iossimulator"
  [[ "$MODE" == "release" ]] && TARGETS="ios,iossimulator"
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
    xcrun devicectl device process launch --device "$DEVICE" --terminate-existing net.0oq.anyremote || \
      echo "已安装（手机锁屏时，解锁后点桌面上的 AnyRemote 打开）。"
    ;;
  release)
    DEST="${2:-$ROOT_DIR/dist/anyremote.ipa}"
    [[ "$DEST" = /* ]] || DEST="$ROOT_DIR/$DEST"
    VERSION="${ANYREMOTE_VERSION:-$(python3 -c 'import json;print(json.load(open("mygo.json"))["version"])')}"
    BUILD_NUM="$(python3 -c 'import re,sys
m=re.fullmatch(r"(\d+)\.(\d+)\.(\d+)",sys.argv[1])
if not m: sys.exit("mygo.json: version %r is not MAJOR.MINOR.PATCH" % sys.argv[1])
a,b,c=map(int,m.groups()); print(a*1000000+b*1000+c)' "$VERSION")"

    STAGE="$(mktemp -d)"
    trap 'rm -rf "$STAGE"' EXIT
    mkdir -p "$(dirname "$DEST")"

    if [[ -n "${IOS_EXPORT_OPTIONS_PLIST:-}" ]]; then
      echo "== 归档签名版 iOS IPA $VERSION ($BUILD_NUM)…"
      ARCHIVE="$STAGE/AnyRemote.xcarchive"
      EXPORT_DIR="$STAGE/export"
      xcodebuild -project ios/AnyRemote.xcodeproj -scheme AnyRemote -configuration Release \
        -sdk iphoneos -destination 'generic/platform=iOS' \
        -derivedDataPath "$DERIVED" -archivePath "$ARCHIVE" \
        MARKETING_VERSION="$VERSION" CURRENT_PROJECT_VERSION="$BUILD_NUM" \
        archive | tail -n 5
      xcodebuild -exportArchive -archivePath "$ARCHIVE" \
        -exportOptionsPlist "$IOS_EXPORT_OPTIONS_PLIST" -exportPath "$EXPORT_DIR" | tail -n 5
      FOUND_IPA="$(find "$EXPORT_DIR" -maxdepth 1 -name '*.ipa' | head -n 1)"
      [[ -n "$FOUND_IPA" ]] || { echo "xcodebuild -exportArchive did not produce an .ipa in $EXPORT_DIR" >&2; exit 1; }
      cp "$FOUND_IPA" "$DEST"
    else
      echo "== 编译发布版 iOS IPA $VERSION ($BUILD_NUM)…"
      REL_DERIVED="$STAGE/derived"
      xcodebuild -project ios/AnyRemote.xcodeproj -scheme AnyRemote -configuration Release \
        -sdk iphoneos -destination 'generic/platform=iOS' \
        -derivedDataPath "$REL_DERIVED" \
        CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO CODE_SIGN_IDENTITY="" \
        MARKETING_VERSION="$VERSION" CURRENT_PROJECT_VERSION="$BUILD_NUM" \
        build | tail -n 5
      APP="$REL_DERIVED/Build/Products/Release-iphoneos/AnyRemote.app"
      [[ -d "$APP" ]] || { echo "xcodebuild made no $APP" >&2; exit 1; }

      mkdir -p "$STAGE/Payload"
      cp -R "$APP" "$STAGE/Payload/AnyRemote.app"
      BUNDLE="$STAGE/Payload/AnyRemote.app"
      rm -rf "$BUNDLE/_CodeSignature" "$BUNDLE/PlugIns"
      rm -f "$BUNDLE/embedded.mobileprovision"

      # Ad-hoc sign nested frameworks first, then the app bundle itself so sideload tools can re-sign cleanly.
      if [[ -d "$BUNDLE/Frameworks" ]]; then
        find "$BUNDLE/Frameworks" -maxdepth 1 \( -name '*.framework' -o -name '*.dylib' \) -print0 |
          while IFS= read -r -d '' fw; do
            codesign --force --sign - --timestamp=none "$fw"
          done
      fi
      codesign --force --sign - --timestamp=none "$BUNDLE"

      BIN_INFO="$(file -b "$BUNDLE/AnyRemote")"
      [[ "$BIN_INFO" == *"Mach-O 64-bit executable arm64"* ]] || { echo "$BUNDLE/AnyRemote is not arm64 Mach-O: $BIN_INFO" >&2; exit 1; }
      GOT_VER="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$BUNDLE/Info.plist")"
      GOT_ID="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$BUNDLE/Info.plist")"
      [[ "$GOT_VER" == "$VERSION" && "$GOT_ID" == "net.0oq.anyremote" ]] || {
        echo "Unexpected Info.plist id=$GOT_ID version=$GOT_VER (wanted net.0oq.anyremote $VERSION)" >&2
        exit 1
      }

      rm -f "$DEST"
      (cd "$STAGE" && ditto -c -k --sequesterRsrc --keepParent Payload "$DEST")
    fi

    echo "IPA: $DEST (net.0oq.anyremote $VERSION, build $BUILD_NUM, $(du -h "$DEST" | cut -f1))"
    ;;
  *)
    echo "用法: $0 sim | device [UDID] | release [OUT.ipa]"; exit 2 ;;
esac
