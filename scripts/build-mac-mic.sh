#!/bin/bash
# Build the optional, self-contained HAL component. Never install it at build time.
set -euo pipefail
cd "$(dirname "$0")/.."
src=internal/platform/darwin/mic
out=resources/darwin
mkdir -p "$out"
work=$(mktemp -d "${TMPDIR:-/tmp}/anyremote-mic.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
bundle="$work/root/AnyRemoteMic.driver"
mkdir -p "$bundle/Contents/MacOS"
cp "$src/Info.plist" "$bundle/Contents/"
clang -arch arm64 -arch x86_64 -mmacosx-version-min=13.0 -std=c11 -O2 -Wall -Werror \
    -fvisibility=hidden -bundle "$src/driver.c" -framework CoreFoundation -o "$bundle/Contents/MacOS/AnyRemoteMic"
codesign --force --options runtime --sign "${MIC_DRIVER_SIGN_IDENTITY:--}" "$bundle"
codesign --verify --strict "$bundle"
sign=()
if [ -n "${MIC_INSTALLER_SIGN_IDENTITY:-}" ]; then
    sign=(--sign "$MIC_INSTALLER_SIGN_IDENTITY")
fi
pkgbuild --root "$work/root" \
    --identifier dev.anyremote.mic.pkg --version "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$src/Info.plist")" \
    --install-location /Library/Audio/Plug-Ins/HAL --ownership recommended \
    ${sign[@]+"${sign[@]}"} "$work/AnyRemoteMic.pkg"
mv "$work/AnyRemoteMic.pkg" "$out/AnyRemoteMic.pkg"
