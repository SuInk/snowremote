#!/usr/bin/env bash
# Builds the native iOS app (ios/): the Go core as an XCFramework with gomobile, then the SwiftUI
# app with xcodebuild.
#
#   scripts/build-ios-native.sh sim                # build for the simulator
#   scripts/build-ios-native.sh device [UDID]      # build, sign, install and launch on an iPhone
#   scripts/build-ios-native.sh release [OUT.ipa]   # sideload + OUT-appstore.ipa, no upload
#   scripts/build-ios-native.sh release-legacy      # same, for the original AnyRemote TestFlight group
#   scripts/build-ios-native.sh ipa [OUT.ipa]       # alias for release
#   scripts/build-ios-native.sh sideload [OUT.ipa]  # CI or canary, no Apple account
#   ANYREMOTE_COMPACT=1 uses Android SDK zipalign for slower Zopfli compression of the sideload copy.
#
# The App Store IPA is exported from the untouched archive. Only the sideload copy is re-signed.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export DEVELOPER_DIR="${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}"
export PATH="$ROOT_DIR/.toolchains/go/bin:$(go env GOPATH 2>/dev/null || echo "$HOME/go")/bin:$HOME/go/bin:$PATH"

MODE="${1:-sim}"
[[ "$MODE" == "ipa" ]] && MODE="release"
BUNDLE_ID="com.snowremote.app"
DEFAULT_NAME="snowremote"
if [[ "$MODE" == release-legacy ]]; then
  MODE=release
  BUNDLE_ID="net.0oq.anyremote"
  DEFAULT_NAME="snowremote-legacy"
fi
FW="$ROOT_DIR/ios/Frameworks/Mobilecore.xcframework"

if [[ "$MODE" == release || "$MODE" == sideload ]]; then
  DEST="${2:-$ROOT_DIR/dist/$DEFAULT_NAME.ipa}"
  [[ "$DEST" = /* ]] || DEST="$ROOT_DIR/$DEST"
  [[ "$DEST" == *.ipa ]] || { echo "Expected an .ipa output path" >&2; exit 2; }
  STORE_DEST="${DEST%.ipa}-appstore.ipa"
  plutil -lint ios/AnyRemote/PrivacyInfo.xcprivacy
  if [[ "$MODE" == release ]]; then
    OPTIONS="${IOS_EXPORT_OPTIONS_PLIST:-$ROOT_DIR/ios/ExportOptions-AppStore.plist}"
    python3 - "$OPTIONS" <<'PYOPTIONS'
import plistlib, sys
with open(sys.argv[1], 'rb') as f:
    options = plistlib.load(f)
if options.get('method') not in ('app-store-connect', 'app-store') or options.get('destination', 'export') != 'export':
    sys.exit("Expected an App Store export plist with destination=export. Upload is disabled.")
if options.get('testFlightInternalTestingOnly'):
    sys.exit("An internal-only TestFlight build cannot be submitted to the App Store.")
PYOPTIONS
  fi
fi

# gomobile runs gobind, so both are needed; go.mod says which version of golang.org/x/mobile.
if ! command -v gomobile >/dev/null || ! command -v gobind >/dev/null; then
  go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
fi

# Rebuild the core when any Go file changed since the last build, and always for a release.
if [[ "$MODE" == release || "$MODE" == sideload || ! -d "$FW" ]] || \
   [[ scripts/go-build-tags.txt -nt "$FW" || scripts/build-ios-native.sh -nt "$FW" ]] || \
   [[ -n "$(find mobilecore internal -name '*.go' -newer "$FW" -print -quit)" ]]; then
  echo "== 打包 Go 核心 (gomobile, iOS)…"
  mkdir -p "$(dirname "$FW")"
  rm -rf "$FW"
  gomobile bind -trimpath -tags="$(cat scripts/go-build-tags.txt)" -target=ios,iossimulator -iosversion=17.0 -ldflags="-s -w" -o "$FW" ./mobilecore
fi

DERIVED="$ROOT_DIR/ios/build"
case "$MODE" in
  sim)
    echo "== 编译模拟器版…"
    # Keep Xcode's simulator signing so the app can access its Keychain.
    xcodebuild -project ios/AnyRemote.xcodeproj -scheme AnyRemote -configuration Debug \
      -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' \
      -derivedDataPath "$DERIVED" build | tail -n 3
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
    xcrun devicectl device process launch --device "$DEVICE" --terminate-existing com.snowremote.app || \
      echo "已安装（手机锁屏时，解锁后点桌面上的 SnowRemote 打开）。"
    ;;
  release|sideload)
    VERSION="${ANYREMOTE_VERSION:-$(python3 -c 'import json;print(json.load(open("mygo.json"))["version"])')}"
    BUILD_NUM="$(python3 -c 'import re,sys
m=re.fullmatch(r"(\d+)\.(\d+)\.(\d+)",sys.argv[1])
if not m: sys.exit("mygo.json: version %r is not MAJOR.MINOR.PATCH" % sys.argv[1])
a,b,c=map(int,m.groups()); print(a*1000000+b*1000+c)' "$VERSION")"

    BUILD_NUM="${IOS_BUILD_NUMBER:-$BUILD_NUM}"
    [[ "$BUILD_NUM" =~ ^[0-9]+$ ]] || { echo "IOS_BUILD_NUMBER must be numeric" >&2; exit 2; }
    mkdir -p "$(dirname "$DEST")"
    STAGE="$(mktemp -d "$(dirname "$DEST")/.ios-ipa.XXXXXXXX")"
    trap 'rm -rf "$STAGE"' EXIT
    COMMON=(-project ios/AnyRemote.xcodeproj -scheme AnyRemote -configuration Release
      -sdk iphoneos -destination 'generic/platform=iOS' -derivedDataPath "$DERIVED"
      PRODUCT_BUNDLE_IDENTIFIER="$BUNDLE_ID" MARKETING_VERSION="$VERSION" CURRENT_PROJECT_VERSION="$BUILD_NUM")
    if [[ "$MODE" == release ]]; then
      echo "== 归档 iOS $VERSION ($BUILD_NUM)…"
      ARCHIVE="$STAGE/AnyRemote.xcarchive"
      xcodebuild "${COMMON[@]}" -allowProvisioningUpdates -archivePath "$ARCHIVE" archive | tail -n 6
      APP="$ARCHIVE/Products/Applications/AnyRemote.app"
      echo "== 导出 App Store IPA（不上传）…"
      xcodebuild -exportArchive -allowProvisioningUpdates -archivePath "$ARCHIVE" \
        -exportOptionsPlist "$OPTIONS" -exportPath "$STAGE/export" | tail -n 6
      STORE_IPAS=("$STAGE/export/"*.ipa)
      [[ ${#STORE_IPAS[@]} == 1 && -f "${STORE_IPAS[0]}" ]] || { echo "Expected one App Store IPA" >&2; exit 1; }
      python3 scripts/verify-ios-ipa.py "${STORE_IPAS[0]}" appstore "$VERSION" "$BUILD_NUM" --bundle-id "$BUNDLE_ID"
    else
      echo "== 编译仅供侧载的 iOS $VERSION ($BUILD_NUM)…"
      xcodebuild "${COMMON[@]}" CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO CODE_SIGN_IDENTITY="" build | tail -n 6
      APP="$DERIVED/Build/Products/Release-iphoneos/AnyRemote.app"
    fi

    echo "== 导出侧载 IPA…"
    mkdir -p "$STAGE/Payload"
    BUNDLE="$STAGE/Payload/AnyRemote.app"
    cp -R "$APP" "$BUNDLE"
    rm -rf "$BUNDLE/_CodeSignature" "$BUNDLE/PlugIns"
    rm -f "$BUNDLE/embedded.mobileprovision"
    # Strip only the sideload copy before re-signing. Keep the archive,
    # the dSYM and the App Store IPA untouched.
    xcrun strip "$BUNDLE/AnyRemote"
    if [[ -d "$BUNDLE/Frameworks" ]]; then
      find "$BUNDLE/Frameworks" -maxdepth 1 \( -name '*.framework' -o -name '*.dylib' \) -print0 |
        while IFS= read -r -d '' fw; do
          codesign --force --sign - --timestamp=none "$fw"
        done
    fi
    codesign --force --sign - --timestamp=none "$BUNDLE"
    if [[ "${ANYREMOTE_COMPACT:-0}" == 1 ]]; then
      SDK="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
      ZIPALIGN="$(ls -d "$SDK"/build-tools/*/zipalign | sort -V | tail -1)"
      # Info-ZIP writes sizes in local headers. Recompressing ditto's streaming
      # headers with zipalign would produce an archive that ditto cannot read.
      (cd "$STAGE" && /usr/bin/zip -q -9 -y -r input.zip Payload)
      "$ZIPALIGN" -z 1 "$STAGE/input.zip" "$STAGE/sideload.ipa"
    else
      ditto -c -k --norsrc --keepParent --zlibCompressionLevel 9 "$STAGE/Payload" "$STAGE/sideload.ipa"
    fi
    python3 scripts/verify-ios-ipa.py "$STAGE/sideload.ipa" sideload "$VERSION" "$BUILD_NUM" --bundle-id "$BUNDLE_ID"

    # Never overwrite a previous good release with a failed or unverified export.
    if [[ "$MODE" == release ]]; then
      mv -f "${STORE_IPAS[0]}" "$STORE_DEST"
      echo "App Store IPA (local only): $STORE_DEST"
    fi
    mv -f "$STAGE/sideload.ipa" "$DEST"
    echo "Sideload IPA: $DEST ($BUNDLE_ID $VERSION, build $BUILD_NUM)"
    ;;
  *)
    echo "用法: $0 sim | device [UDID] | release [OUT.ipa] | release-legacy [OUT.ipa] | sideload [OUT.ipa]"; exit 2 ;;
esac
