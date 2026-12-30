#!/usr/bin/env bash
set -euo pipefail

APP_PATH="${1:?usage: codesign-local.sh <path/to/SnowRemote.app> | --identity}"
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
# One certificate per machine, shared by every worktree: macOS ties permissions (Accessibility,
# Screen Recording) to it, so an app signed with a new one loses them.
MAIN_DIR="$(cd "$ROOT_DIR" && cd "$(git rev-parse --git-common-dir 2>/dev/null || echo .git)/.." && pwd)"
CERT_DIR="$MAIN_DIR/.toolchains/codesign"
KC_PATH="$CERT_DIR/anyremote-signing.keychain-db"
KC_PASS="anyremote-local-sign-2026"
CERT_NAME="AnyRemote Local Signing"

mkdir -p "$CERT_DIR"
chmod 700 "$CERT_DIR"
rm -f "$CERT_DIR/test_bin"

# 0. Prefer an installed Apple Developer ID Application certificate (or explicit MACOS_SIGN_IDENTITY)
# so both local installs and release builds use the official trusted signing identity.
DEV_ID_LINE="${MACOS_SIGN_IDENTITY:-}"
if [ -z "$DEV_ID_LINE" ]; then
  DEV_ID_LINE="$(security find-identity -v -p codesigning 2>/dev/null | grep 'Developer ID Application:' | head -n 1 || true)"
fi
if [ -n "$DEV_ID_LINE" ]; then
  if echo "$DEV_ID_LINE" | grep -qE '[0-9A-Fa-f]{40}'; then
    DEV_ID_SHA1="$(echo "$DEV_ID_LINE" | sed -n 's/.*\([0-9A-Fa-f]\{40\}\).*/\1/p' | head -n 1)"
  else
    DEV_ID_SHA1="$DEV_ID_LINE"
  fi
  DEV_ID_NAME="$(echo "$DEV_ID_LINE" | sed -n 's/.*"\(.*\)".*/\1/p' | head -n 1)"
  [ -n "$DEV_ID_NAME" ] || DEV_ID_NAME="$DEV_ID_SHA1"

  if [ "$APP_PATH" = "--identity" ]; then
    echo "$DEV_ID_SHA1"
    exit 0
  fi

  for dylib in "$APP_PATH/Contents/Resources/"*.dylib; do
    if [ -f "$dylib" ]; then
      codesign --force --options runtime --timestamp --sign "$DEV_ID_SHA1" "$dylib"
    fi
  done

  ENTITLEMENTS_ARGS=()
  if [ -f "$ROOT_DIR/resources/macos.entitlements" ]; then
    ENTITLEMENTS_ARGS=(--entitlements "$ROOT_DIR/resources/macos.entitlements")
  fi
  codesign --force --options runtime --timestamp "${ENTITLEMENTS_ARGS[@]}" --sign "$DEV_ID_SHA1" "$APP_PATH"
  codesign --verify --deep --strict "$APP_PATH"

  MIGRATED_MARKER="$CERT_DIR/.tcc_migrated_$DEV_ID_SHA1"
  if [ ! -f "$MIGRATED_MARKER" ]; then
    tccutil reset ScreenCapture com.snowremote.app >/dev/null 2>&1 || true
    tccutil reset Accessibility com.snowremote.app >/dev/null 2>&1 || true
    touch "$MIGRATED_MARKER"
  fi

  echo "  ✓ Signed $(basename "$APP_PATH") with official certificate ($DEV_ID_NAME [$DEV_ID_SHA1])"
  exit 0
fi

# 1. Generate persistent 10-year self-signed Code Signing identity once per machine
if [ ! -f "$CERT_DIR/codesign.p12" ] || [ ! -f "$CERT_DIR/codesign.crt" ]; then
  cat > "$CERT_DIR/openssl.cnf" <<'EOF'
[ req ]
default_bits       = 2048
distinguished_name = req_dn
x509_extensions    = codesign_ext
prompt             = no

[ req_dn ]
CN = AnyRemote Local Signing
O  = AnyRemote Dev

[ codesign_ext ]
basicConstraints       = critical, CA:FALSE
keyUsage               = critical, digitalSignature
extendedKeyUsage       = critical, codeSigning
subjectKeyIdentifier   = hash
authorityKeyIdentifier = keyid:always
EOF

  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 \
    -keyout "$CERT_DIR/codesign.key" \
    -out "$CERT_DIR/codesign.crt" \
    -config "$CERT_DIR/openssl.cnf" >/dev/null 2>&1

  openssl pkcs12 -export \
    -out "$CERT_DIR/codesign.p12" \
    -inkey "$CERT_DIR/codesign.key" \
    -in "$CERT_DIR/codesign.crt" \
    -name "$CERT_NAME" \
    -passout "pass:$KC_PASS" >/dev/null 2>&1
fi

# 2. Ensure local signing keychain exists, is unlocked, and allows codesign without GUI prompts
if [ ! -f "$KC_PATH" ]; then
  security create-keychain -p "$KC_PASS" "$KC_PATH"
  security set-keychain-settings "$KC_PATH"
  security unlock-keychain -p "$KC_PASS" "$KC_PATH"
  security import "$CERT_DIR/codesign.p12" -k "$KC_PATH" -P "$KC_PASS" -T /usr/bin/codesign -T /usr/bin/security >/dev/null
  security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$KC_PASS" "$KC_PATH" >/dev/null
else
  security unlock-keychain -p "$KC_PASS" "$KC_PATH"
fi

# Ensure user keychain search list includes login.keychain-db + our signing keychain
LOGIN_KC="$HOME/Library/Keychains/login.keychain-db"
if [ -f "$LOGIN_KC" ]; then
  security list-keychains -d user -s "$LOGIN_KC" "$KC_PATH"
fi

CERT_SHA1="$(openssl x509 -in "$CERT_DIR/codesign.crt" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')"

# --identity readies the keychain and prints the identity, for builds that sign themselves (release-mac.sh).
if [ "$APP_PATH" = "--identity" ]; then
  echo "$CERT_SHA1"
  exit 0
fi

# 3. Sign all nested dylibs first, then sign the outer .app bundle with stable certificate requirement
for dylib in "$APP_PATH/Contents/Resources/"*.dylib; do
  if [ -f "$dylib" ]; then
    codesign --force --timestamp=none --keychain "$KC_PATH" --sign "$CERT_SHA1" "$dylib"
  fi
done

codesign --force --timestamp=none --keychain "$KC_PATH" --sign "$CERT_SHA1" "$APP_PATH"
codesign --verify --deep --strict "$APP_PATH"

# 4. One-time TCC migration reset when switching from old ad-hoc builds to certificate signing
MIGRATED_MARKER="$CERT_DIR/.tcc_migrated_$CERT_SHA1"
if [ ! -f "$MIGRATED_MARKER" ]; then
  tccutil reset ScreenCapture com.snowremote.app >/dev/null 2>&1 || true
  tccutil reset Accessibility com.snowremote.app >/dev/null 2>&1 || true
  touch "$MIGRATED_MARKER"
fi

echo "  ✓ Signed $(basename "$APP_PATH") with persistent certificate ($CERT_NAME [$CERT_SHA1])"
