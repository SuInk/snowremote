#!/usr/bin/env bash
# Builds the native Android app (android/): the Go core as an AAR with gomobile, then the Compose
# app with Gradle, and installs it on the running emulator or a phone plugged in over USB.
#
#   scripts/build-android.sh            # build, install and launch on the one device adb sees
#   scripts/build-android.sh build      # only build the APK
#   scripts/build-android.sh release [OUT.apk]  # the release APK, signed with the release key and
#                                               # versioned as mygo.json, as OUT.apk (dist/anyremote.apk)
#   ANYREMOTE_COMPACT=1 scripts/build-android.sh release [OUT.apk]  # slower Zopfli compression
#   scripts/build-android.sh release-check      # only check that the release key is usable
#   ANDROID_SERIAL=emulator-5554 scripts/build-android.sh   # pick a device when several are attached
#
# The release key stays out of the repository, in ~/Library/Application Support/AnyRemote-signing:
# signing.properties names the keystore (storeFile), the key (keyAlias) and the login keychain item
# with its password (passwordKeychain), as android/app/build.gradle.kts reads them. Phones only take
# an update of the app signed with the same key: back that folder up.
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
if [[ -z "${JAVA_HOME:-}" ]]; then
  for j in "$HOME/.local/opt/jdk17/Contents/Home" "/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home" "/Applications/Android Studio.app/Contents/jbr/Contents/Home"; do
    [[ -x "$j/bin/java" ]] && export JAVA_HOME="$j" && break
  done
fi
NDK_DIR="$(ls -d "$ANDROID_HOME"/ndk/* 2>/dev/null | sort -V | tail -1)"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$NDK_DIR}"
export PATH="$ROOT_DIR/.toolchains/go/bin:$(go env GOPATH 2>/dev/null || echo "$HOME/go")/bin:$HOME/go/bin:$ANDROID_HOME/platform-tools:$PATH"

MODE="${1:-run}"
AAR="$ROOT_DIR/android/app/libs/mobilecore.aar"
KEYTOOL="${JAVA_HOME:+$JAVA_HOME/bin/}keytool"
SIGNING_PROPS="$HOME/Library/Application Support/SnowRemote-signing/signing.properties"
if [[ ! -f "$SIGNING_PROPS" ]]; then
  SIGNING_PROPS="$HOME/Library/Application Support/AnyRemote-signing/signing.properties"
fi

sha256_hex() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 | cut -d' ' -f1
  else
    sha256sum | cut -d' ' -f1
  fi
}

# release_key sets KEYSTORE, KEY_ALIAS and the SHA-256 of the release key's certificate
# (RELEASE_CERT), or says what is missing and fails: a release is never signed with the debug key.
release_key() {
  local pass
  if [[ -n "${ANDROID_KEYSTORE_PATH:-}" && -n "${ANDROID_KEY_ALIAS:-}" && -n "${ANDROID_KEYSTORE_PASSWORD:-}" ]]; then
    KEYSTORE="$ANDROID_KEYSTORE_PATH"
    KEY_ALIAS="$ANDROID_KEY_ALIAS"
    pass="$ANDROID_KEYSTORE_PASSWORD"
    [[ -f "$KEYSTORE" ]] || { echo "No Android keystore at $KEYSTORE (ANDROID_KEYSTORE_PATH)." >&2; return 1; }
  else
    if [[ ! -f "$SIGNING_PROPS" ]]; then
      echo "No Android release key: $SIGNING_PROPS is missing (see the top of scripts/build-android.sh)." >&2
      return 1
    fi
    prop() { sed -n "s/^$1=//p" "$SIGNING_PROPS" | tail -1; }
    KEYSTORE="$(prop storeFile)"
    KEY_ALIAS="$(prop keyAlias)"
    local item
    item="$(prop passwordKeychain)"
    [[ -f "$KEYSTORE" ]] || { echo "No Android keystore at $KEYSTORE (signing.properties storeFile)." >&2; return 1; }
    if ! pass="$(security find-generic-password -s "$item" -w 2>/dev/null)"; then
      echo "No password for the Android release key in the login keychain (item \"$item\")." >&2
      return 1
    fi
  fi
  # A wrong password or alias fails here, not after a long build.
  if ! RELEASE_CERT="$(KS_PASS="$pass" "$KEYTOOL" -exportcert -keystore "$KEYSTORE" -storepass:env KS_PASS \
      -alias "$KEY_ALIAS" 2>/dev/null | sha256_hex)" ||
      [[ "$RELEASE_CERT" == "$(sha256_hex </dev/null)" ]]; then
    echo "Cannot open the key \"$KEY_ALIAS\" in $KEYSTORE: wrong password or alias?" >&2
    return 1
  fi
  # Re-read the password only for signing, keeping it local to this function.
  if [[ -n "${1:-}" ]]; then
    STORE_PASS="$pass" KEY_PASS="${ANDROID_KEY_PASSWORD:-$pass}" \
      "$BUILD_TOOLS/apksigner" sign --ks "$KEYSTORE" --ks-key-alias "$KEY_ALIAS" \
      --ks-pass env:STORE_PASS --key-pass env:KEY_PASS --v1-signing-enabled false --v4-signing-enabled false \
      --out "$1/signed.apk" "$1/aligned.apk"
  fi
}

case "$MODE" in
  release-check)
    release_key
    echo "Android release key: $KEYSTORE ($KEY_ALIAS)"
    exit 0
    ;;
  release) release_key ;;
esac

# gomobile runs gobind, so both are needed; go.mod says which version of golang.org/x/mobile.
if ! command -v gomobile >/dev/null || ! command -v gobind >/dev/null; then
  go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
fi

# Release APKs only ship arm64 (real phones/tablets); local debug builds also include amd64 for PC emulators.
if [[ "$MODE" == release ]]; then
  GO_TARGETS="android/arm64"
else
  GO_TARGETS="android/arm64,android/amd64"
fi

# Rebuild the core when any Go file changed since the last build, when debug needs x86_64 missing
# from a prior release AAR, and always for a release.
if [[ "$MODE" == release ]] || [[ ! -f "$AAR" ]] || \
   [[ "$MODE" != release && "$(unzip -l "$AAR" 2>/dev/null || true)" != *"jni/x86_64/"* ]] || \
   [[ scripts/go-build-tags.txt -nt "$AAR" || scripts/build-android.sh -nt "$AAR" ]] || \
   [[ -n "$(find mobilecore internal -name '*.go' -newer "$AAR" -print -quit)" ]]; then
  echo "== 打包 Go 核心 (gomobile, $GO_TARGETS)…"
  mkdir -p "$(dirname "$AAR")"
  gomobile bind -trimpath -tags="$(cat scripts/go-build-tags.txt)" -target="$GO_TARGETS" -androidapi 26 -ldflags="-s -w -checklinkname=0" -o "$AAR" ./mobilecore
  rm -f "${AAR%.aar}-sources.jar"
fi

GRADLE="$ROOT_DIR/android/gradlew"
[[ -x "$GRADLE" ]] || GRADLE="$(command -v gradle || echo "$HOME/.local/opt/gradle-8.14.3/bin/gradle")"

if [[ "$MODE" == "release" ]]; then
  # The version of mygo.json, as the Mac app's: 1.2.3 is versionCode 1002003, which only grows.
  VERSION="$(python3 -c 'import json;print(json.load(open("mygo.json"))["version"])')"
  VERSION_CODE="$(python3 -c 'import re,sys
m=re.fullmatch(r"(\d+)\.(\d+)\.(\d+)",sys.argv[1])
if not m: sys.exit("mygo.json: version %r is not MAJOR.MINOR.PATCH" % sys.argv[1])
a,b,c=map(int,m.groups()); print(a*1000000+b*1000+c)' "$VERSION")"
  OUT_DIR="$ROOT_DIR/android/app/build/outputs/apk/release"
  rm -rf "$OUT_DIR"
  echo "== 编译发布版 $VERSION ($VERSION_CODE, Gradle)…"
  # No daemon: Gradle reads the key's password, which should not stay in a process that outlives the build.
  (cd android && "$GRADLE" --quiet --no-daemon assembleRelease \
    -Panyremote.versionName="$VERSION" -Panyremote.versionCode="$VERSION_CODE")
  APK="$OUT_DIR/app-release.apk"
  [[ -f "$APK" ]] || { echo "Gradle made no signed APK in $OUT_DIR: $(ls "$OUT_DIR" 2>/dev/null | tr '\n' ' ')" >&2; exit 1; }

  # Check what phones will check: signed with the release key (not the debug one), as this app.
  BUILD_TOOLS="$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)"
  if ! CERTS="$("$BUILD_TOOLS/apksigner" verify --print-certs "$APK" 2>&1)"; then
    echo "$APK does not verify: $CERTS" >&2
    exit 1
  fi
  GOT="$(sed -n 's/^Signer #1 certificate SHA-256 digest: //p' <<<"$CERTS")"
  if [[ "$GOT" != "$RELEASE_CERT" ]]; then
    echo "$APK is not signed with the release key:" >&2
    echo "$CERTS" >&2
    exit 1
  fi
  # Recompress only a verified release. ZIP changes invalidate APK v2+ signatures,
  # so sign the aligned result again using the same identity. Never modify Gradle's APK.
  if [[ "${ANYREMOTE_COMPACT:-0}" == 1 ]]; then
    PACK_DIR="$(mktemp -d "$OUT_DIR/.compact.XXXXXXXX")"
    trap 'rm -rf "$PACK_DIR"' EXIT
    "$BUILD_TOOLS/zipalign" -z -P 16 4 "$APK" "$PACK_DIR/aligned.apk"
    release_key "$PACK_DIR"
    "$BUILD_TOOLS/zipalign" -c -P 16 4 "$PACK_DIR/signed.apk"
    SIGNED_CERTS="$("$BUILD_TOOLS/apksigner" verify --print-certs "$PACK_DIR/signed.apk")"
    [[ "$(sed -n 's/^Signer #1 certificate SHA-256 digest: //p' <<<"$SIGNED_CERTS")" == "$GOT" ]] ||
      { echo "Compact APK signer mismatch" >&2; exit 1; }
    if (( $(wc -c < "$PACK_DIR/signed.apk") < $(wc -c < "$APK") )); then
      APK="$PACK_DIR/signed.apk"
    fi
  fi
  # sed reads it all: head would leave aapt2 writing into a closed pipe (pipefail).
  BADGING="$("$BUILD_TOOLS/aapt2" dump badging "$APK" | sed -n 1p)"
  if [[ "$BADGING" != *"name='net.sr0oq.snowremote'"* || "$BADGING" != *"versionCode='$VERSION_CODE'"* || "$BADGING" != *"versionName='$VERSION'"* ]]; then
    echo "$APK is not net.sr0oq.snowremote $VERSION ($VERSION_CODE): $BADGING" >&2
    exit 1
  fi
  DEST="${2:-$ROOT_DIR/dist/snowremote.apk}"
  mkdir -p "$(dirname "$DEST")"
  cp "$APK" "$DEST"
  echo "APK: $DEST (net.sr0oq.snowremote $VERSION, $VERSION_CODE, signed by $(sed -n 's/^Signer #1 certificate DN: //p' <<<"$CERTS"))"
  exit 0
fi

echo "== 编译 App (Gradle)…"
(cd android && "$GRADLE" --quiet assembleDebug)
APK="$ROOT_DIR/android/app/build/outputs/apk/debug/app-debug.apk"
echo "APK: $APK"

[[ "$MODE" == "build" ]] && exit 0

echo "== 安装到 $(adb get-serialno)…"
adb install -r "$APK" >/dev/null
adb shell am start -n net.sr0oq.snowremote/com.anyremote.app.ui.MainActivity >/dev/null
echo "已启动"
