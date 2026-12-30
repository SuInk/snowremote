#!/usr/bin/env bash
# Select one usable Developer ID Application, never an ad hoc or development identity.
set -euo pipefail
identities="$(security find-identity -v -p codesigning | awk -F'"' -v wanted="${MACOS_SIGN_IDENTITY:-}" '
  $2 ~ /^Developer ID Application: / {
    split($1, f, " ")
    if (wanted == "" || wanted == $2 || toupper(wanted) == f[2]) print f[2]
  }' | sort -u)"
if [[ ! "$identities" =~ ^[A-F0-9]{40}$ ]]; then
  echo "Choose a single valid Developer ID Application with MACOS_SIGN_IDENTITY." >&2
  exit 1
fi
printf '%s\n' "$identities"
