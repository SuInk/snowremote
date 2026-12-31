#!/usr/bin/env bash
# Only run on the isolated GitHub-hosted macOS release runner.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${GITHUB_REF:-}" =~ ^refs/tags/v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
: "${MACOS_CERT_P12_BASE64:?missing macos-release certificate}"
: "${MACOS_CERT_PASSWORD:?missing macos-release password}"
: "${MACOS_CERT_SHA256:?missing macos-release fingerprint}"
umask 077
kc="$RUNNER_TEMP/snowremote-signing.keychain-db"
p12="$(mktemp "$RUNNER_TEMP/snowremote.XXXXXXXX")"
trap 'rm -f "$p12"' EXIT
printf '%s' "$MACOS_CERT_P12_BASE64" | base64 --decode > "$p12"
unset MACOS_CERT_P12_BASE64
pass="$(openssl rand -hex 24)"
echo "::add-mask::$pass"
security create-keychain -p "$pass" "$kc"
security set-keychain-settings -lut 7500 "$kc"
security unlock-keychain -p "$pass" "$kc"
# mktemp uses a random suffix, so security cannot infer the certificate format.
security import "$p12" -f pkcs12 -k "$kc" -P "$MACOS_CERT_PASSWORD" -T /usr/bin/codesign >/dev/null
unset MACOS_CERT_PASSWORD
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$pass" "$kc" >/dev/null
security list-keychains -d user -s "$kc" "$HOME/Library/Keychains/login.keychain-db"
cert="$(security find-certificate -c 'Developer ID Application:' -p "$kc")"
fingerprint="$(printf '%s\n' "$cert" | openssl x509 -outform der | shasum -a 256 | awk '{print toupper($1)}')"
[[ "$fingerprint" == "$MACOS_CERT_SHA256" ]] || { echo "Unexpected signing certificate" >&2; exit 1; }
identity="$(printf '%s\n' "$cert" | openssl x509 -outform der | shasum -a 1 | awk '{print toupper($1)}')"
security find-identity -v -p codesigning "$kc" | grep -F "$identity" | grep -q 'Developer ID Application:'
printf 'MACOS_SIGN_IDENTITY=%s\n' "$identity" >> "$GITHUB_ENV"
