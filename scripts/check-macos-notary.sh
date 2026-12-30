#!/usr/bin/env bash
# Before building, check the same keychain profile MyGo uses. Before releasing,
# require an attached ticket on the app and its disk image.
set -euo pipefail
if [[ $# -eq 0 ]]; then
  profile="$(python3 -c 'import json; print(json.load(open("mygo.json"))["macos"]["notarize"]["keychainProfile"])')"
  kc="$(python3 -c 'import json; print(json.load(open("mygo.json"))["macos"]["notarize"].get("keychain", ""))')"
  args=(--keychain-profile "$profile")
  if [[ -n "$kc" ]]; then args+=(--keychain "$kc"); fi
  xcrun notarytool history "${args[@]}" --output-format json >/dev/null
else
  shopt -s nullglob
  images=("$1"/*.dmg)
  [[ ${#images[@]} -eq 1 ]] || { echo "Expected one disk image in $1" >&2; exit 1; }
  xcrun stapler validate "$1/SnowRemote.app"
  xcrun stapler validate "${images[0]}"
fi
