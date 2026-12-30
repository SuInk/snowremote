#!/usr/bin/env bash
# Installs a built SnowRemote.app into /Applications, but only when it is signed with the same
# certificate as the copy already there. macOS ties Screen Recording and Accessibility to the
# certificate: a copy signed with another one keeps showing the switches on in System Settings
# while being refused, and asks again on every launch. FORCE_INSTALL=1 installs it anyway.
set -euo pipefail

APP="${1:?usage: install-app.sh <path/to/SnowRemote.app>}"
DEST=/Applications/SnowRemote.app

[ -w /Applications ] || exit 0

root() {
  local req
  req="$(codesign -dr - "$1" 2>&1 || true)"
  local ou
  ou="$(printf '%s\n' "$req" | sed -n 's/.*subject\.OU\] = \([A-Z0-9]*\).*/OU:\1/p' | head -n 1)"
  if [ -n "$ou" ]; then
    echo "$ou"
    return
  fi
  printf '%s\n' "$req" | sed -n 's/.*certificate root = H"\([0-9a-fA-F]*\)".*/H:\1/p' | head -n 1
}

new="$(root "$APP")"
if [ -z "$new" ]; then
  echo "install-app: $APP isn't signed with the machine's certificate (scripts/codesign-local.sh); not installing" >&2
  exit 1
fi
if [ -d "$DEST" ] && [ "${FORCE_INSTALL:-}" != 1 ]; then
  old="$(root "$DEST")"
  if [ -n "$old" ] && [ "$old" != "$new" ]; then
    cat >&2 <<MSG
install-app: not replacing $DEST
  installed copy is signed with certificate $old
  this build is signed with certificate     $new
Installing it would make macOS refuse its Screen Recording and Accessibility permissions while
System Settings still shows them on. Build from a worktree whose scripts/codesign-local.sh uses
the shared certificate in <main checkout>/.toolchains/codesign, or run with FORCE_INSTALL=1 and
then reset the permissions:
  tccutil reset ScreenCapture com.snowremote.app; tccutil reset Accessibility com.snowremote.app
MSG
    exit 1
  fi
fi

rm -rf "$DEST"
ditto "$APP" "$DEST"
LSREG=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
"$LSREG" -u "$APP" >/dev/null 2>&1 || true
"$LSREG" -f "$DEST" >/dev/null 2>&1 || true
echo "installed $DEST"
