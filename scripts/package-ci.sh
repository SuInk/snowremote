#!/usr/bin/env bash
# Keep installable test packages separate from the official update feed.
set -euo pipefail
cd "$(dirname "$0")/.."
platform="${1:?expected linux, windows, macos, android or ios}"
out="${2:?specify an empty artifact directory}"
source_version="$(python3 -c 'import json;print(json.load(open("mygo.json"))["version"])')"
[[ "$source_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
version="${PACKAGE_VERSION:-$source_version}"
tag="v$source_version"
if [[ -n "${GITHUB_REF:-}" && "$GITHUB_REF" == refs/tags/* && "$GITHUB_REF" != "refs/tags/$tag" && "$GITHUB_REF" != "refs/tags/$tag-"* ]]; then
  echo "Expected tag $tag from mygo.json" >&2
  exit 1
fi
mkdir -p "$out"
if [[ -n "$(ls -A "$out")" ]]; then
  echo "Refusing to mix packages in $out" >&2
  exit 1
fi
unset MYGO_UPDATER_PRIVATE_KEY
# Keep native names in dist/. Published filenames use the numeric version without the tag prefix.
case "$platform" in
  linux)
    make build-linux-app
    for arch in amd64 arm64; do
      rpm_arch=x86_64
      if [[ "$arch" == arm64 ]]; then rpm_arch=aarch64; fi
      cp "dist/linux-$arch/snowremote_${source_version}_$arch.deb" "$out/snowremote-linux-$arch-$version.deb"
      cp "dist/linux-$arch/snowremote-$source_version-1.$rpm_arch.rpm" "$out/snowremote-linux-$arch-$version.rpm"
    done
    ;;
  windows)
    make build-windows-app
    for arch in amd64 arm64; do
      cp "dist/windows-$arch/snowremote-setup-$source_version-$arch.exe" "$out/snowremote-windows-$arch-$version.exe"
    done
    for arch in 386 amd64; do
      cp "dist/windows-compat/snowremote-windows-win7-$arch-$source_version.zip" "$out/snowremote-windows-win7-$arch-$version.zip"
    done
    ;;
  macos)
    make build-app-libs
    if [[ "${MACOS_UNSIGNED_CANARY:-}" == 1 ]]; then
      GOFLAGS="-tags=$(cat scripts/go-build-tags.txt)" CGO_ENABLED=0 \
        go run github.com/egoist/mygo/cmd/mygo@v0.10.0 build \
        -platform darwin/arm64,darwin/amd64 -skip-notarize -sign - -o ./dist
      for arch in arm64 amd64; do
        image="dist/darwin-$arch/snowremote-$source_version-$arch.dmg"
        hdiutil verify "$image"
        cp "$image" "$out/snowremote-macos-$arch-$version.dmg"
      done
    else
      if [[ "${GITHUB_ACTIONS:-}" == true ]]; then
        : "${MACOS_SIGN_IDENTITY:?missing release identity}"
      fi
      identity="$(./scripts/macos-identity.sh)"
      ./scripts/check-macos-notary.sh
      GOFLAGS="-tags=$(cat scripts/go-build-tags.txt)" CGO_ENABLED=0 \
        go run github.com/egoist/mygo/cmd/mygo@v0.10.0 build \
      -platform darwin/arm64,darwin/amd64 -sign "$identity" -o ./dist
    verify_identity() {
      local info
      codesign --verify --deep --strict "$1"
      info="$(codesign -dv --verbose=4 "$1" 2>&1)"
      grep -q '^Authority=Developer ID Application:' <<< "$info"
      grep -q '^Timestamp=' <<< "$info"
      codesign -d --extract-certificates="$checkdir/leaf" "$1" 2>/dev/null
      [[ "$(shasum -a 1 "$checkdir/leaf0" | awk '{print toupper($1)}')" == "$identity" ]]
    }
    checkdir="$(mktemp -d)"
    trap 'rm -f "$checkdir"/leaf[0-9]*; rmdir "$checkdir"' EXIT
    for arch in arm64 amd64; do
      app="dist/darwin-$arch/SnowRemote.app"
      # Check the installed app identity independently of certificate rotation.
      if [[ "${GITHUB_REF:-}" == refs/tags/v* ]]; then
        codesign --verify -R='identifier "com.snowremote.app" and certificate leaf[subject.OU] = "JCFBC7Q2CF"' "$app" || {
          echo "SnowRemote release bundle ID or Apple team changed. Check macOS permission continuity before releasing." >&2
          exit 1
        }
      fi
      for file in "$app" "$app"/Contents/Resources/*.dylib; do
        verify_identity "$file"
      done
      image="dist/darwin-$arch/snowremote-$source_version-$arch.dmg"
      ./scripts/check-macos-notary.sh "dist/darwin-$arch"
      verify_identity "$image"
      hdiutil verify "$image"
      cp "$image" "$out/snowremote-macos-$arch-$version.dmg"
    done
    fi
    ;;
  android)
    ./scripts/build-android.sh build
    apk=android/app/build/outputs/apk/debug/app-debug.apk
    unzip -tq "$apk"
    # One debug APK contains both arm64-v8a and x86_64.
    cp "$apk" "$out/snowremote-android-debug-$version.apk"
    ;;
  ios)
    ./scripts/build-ios-native.sh sideload "$out/snowremote-ios-arm64-$version.ipa"
    ;;
  *) echo "Unknown target $platform" >&2; exit 2 ;;
esac

cd "$out"
for file in *; do test -s "$file"; done
shasum -a 256 -- * > "SHA256SUMS-$platform"
shasum -a 256 -c "SHA256SUMS-$platform"
