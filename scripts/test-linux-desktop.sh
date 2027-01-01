#!/usr/bin/env bash
# Run under an isolated X server on a disposable Linux runner.
set -euo pipefail
export GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1
home=$(mktemp -d)
export HOME="$home" XDG_CONFIG_HOME="$home/.config" XDG_CACHE_HOME="$home/.cache"
app=/opt/snowremote/snowremote
grep -Fq "Exec=$app " /usr/share/applications/snowremote.desktop
"$app" -no-local-host >"$home/launch.log" 2>&1 &
pid=$!
cleanup() {
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  rm -rf "$home"
}
trap cleanup EXIT
for attempt in {1..45}; do
  kill -0 "$pid" 2>/dev/null || break
  if window=$(xdotool search --onlyvisible --all --pid "$pid" --name 'SnowRemote' 2>/dev/null | head -1) && [[ -n "$window" ]]; then
    sleep 4
    kill -0 "$pid"
    xdotool getwindowgeometry "$window"
    exit 0
  fi
  sleep 1
done
grep -Ei 'panic:|error|failed|not found|critical' "$home/launch.log" | cut -c1-160 | head -10 || true
echo "No visible SnowRemote window on $(uname -m)" >&2
exit 1
