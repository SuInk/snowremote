#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d "${TMPDIR:-/tmp}/anyremote-check.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
pkgutil --expand-full "${1:-resources/darwin/AnyRemoteMic.pkg}" "$work/package"
bundle="$work/package/Payload/AnyRemoteMic.driver"
codesign --verify --strict "$bundle"
archs=$(lipo -archs "$bundle/Contents/MacOS/AnyRemoteMic")
[[ "$archs" == *arm64* && "$archs" == *x86_64* ]]
clang -std=c11 -Wall -Werror internal/platform/darwin/mic/driver_test.c -framework CoreFoundation -o "$work/check"
"$work/check" "$bundle"
