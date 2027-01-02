#!/usr/bin/env bash
# Builds a minimal LGPL static ffmpeg binary containing only what internal/platform/ffpipe.go
# needs (H.264 and HEVC decoding to raw NV12/RGBA frames over stdin/stdout pipes), and places it
# into mygo's per-platform resources directory:
#
#   resources/linux-amd64/ffmpeg
#   resources/linux-arm64/ffmpeg
#   resources/windows-amd64/ffmpeg.exe
#   resources/windows-arm64/ffmpeg.exe
#
# Usage:
#   ./scripts/build-ffmpeg.sh linux
#   ./scripts/build-ffmpeg.sh windows
#   ./scripts/build-ffmpeg.sh linux-amd64 linux-arm64
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"

FFMPEG_VERSION="7.1.1"
FFMPEG_URL="https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz"
FFMPEG_SHA256="733984395e0dbbe5c046abda2dc49a5544e7e0e1e2366bba849222ae9e3a03b1"
CACHE_DIR="${FFMPEG_CACHE_DIR:-/tmp/snowremote-ffmpeg-${FFMPEG_VERSION}}"
SRC_DIR="$CACHE_DIR/ffmpeg-${FFMPEG_VERSION}"
TARBALL="$CACHE_DIR/ffmpeg-${FFMPEG_VERSION}.tar.xz"

if [[ $# -eq 0 ]]; then
  echo "usage: $0 <linux|windows|linux-amd64|linux-arm64|windows-amd64|windows-arm64>..." >&2
  exit 2
fi

targets=()
for arg in "$@"; do
  case "$arg" in
    linux) targets+=(linux-amd64 linux-arm64) ;;
    windows) targets+=(windows-amd64 windows-arm64) ;;
    linux-amd64|linux-arm64|windows-amd64|windows-arm64) targets+=("$arg") ;;
    *)
      echo "unknown target: $arg" >&2
      exit 2
      ;;
  esac
done

output_path() {
  case "$1" in
    linux-amd64) echo "$ROOT_DIR/resources/linux-amd64/ffmpeg" ;;
    linux-arm64) echo "$ROOT_DIR/resources/linux-arm64/ffmpeg" ;;
    windows-amd64) echo "$ROOT_DIR/resources/windows-amd64/ffmpeg.exe" ;;
    windows-arm64) echo "$ROOT_DIR/resources/windows-arm64/ffmpeg.exe" ;;
  esac
}

# Skip downloading source if every requested target binary is already cached.
missing=0
for t in "${targets[@]}"; do
  out="$(output_path "$t")"
  if [[ ! -s "$out" ]]; then
    missing=1
    break
  fi
done
if [[ "$missing" -eq 0 ]]; then
  echo "Minimal ffmpeg binaries already present for: ${targets[*]}"
  exit 0
fi

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

mkdir -p "$CACHE_DIR"
if [[ ! -s "$TARBALL" ]]; then
  echo "Downloading ffmpeg ${FFMPEG_VERSION}..."
  curl -fsSL "$FFMPEG_URL" -o "$TARBALL.tmp"
  mv "$TARBALL.tmp" "$TARBALL"
fi
got_sha="$(sha256_file "$TARBALL")"
if [[ "$got_sha" != "$FFMPEG_SHA256" ]]; then
  echo "ffmpeg tarball SHA-256 mismatch: got $got_sha, want $FFMPEG_SHA256" >&2
  rm -f "$TARBALL"
  exit 1
fi
if [[ ! -f "$SRC_DIR/configure" ]]; then
  tar -xf "$TARBALL" -C "$CACHE_DIR"
fi

jobs="$(nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 4)"

COMMON_FLAGS=(
  --disable-everything
  --disable-doc
  --disable-debug
  --disable-network
  --disable-autodetect
  --disable-avdevice
  --disable-swresample
  --disable-postproc
  --disable-ffplay
  --disable-ffprobe
  --disable-shared
  --enable-static
  --enable-small
  --enable-ffmpeg
  --enable-avcodec
  --enable-avformat
  --enable-avfilter
  --enable-avutil
  --enable-swscale
  --enable-protocol=pipe
  --enable-demuxer=h264,hevc,rawvideo
  --enable-muxer=rawvideo
  --enable-parser=h264,hevc
  --enable-decoder=h264,hevc
  --enable-encoder=rawvideo
  --enable-filter=scale,format,null
)

build_target() {
  local target="$1"
  local out
  out="$(output_path "$target")"
  if [[ -s "$out" ]]; then
    echo "[$target] cached: $out"
    return 0
  fi

  local bdir="$CACHE_DIR/build-$target"
  rm -rf "$bdir"
  mkdir -p "$bdir" "$(dirname "$out")"

  local extra=()
  local bin="ffmpeg"
  local strip_cmd="strip"
  case "$target" in
    linux-amd64)
      extra+=(--target-os=linux --arch=x86_64 --enable-pthreads --extra-ldflags="-static")
      ;;
    linux-arm64)
      extra+=(--enable-cross-compile --target-os=linux --arch=aarch64 --cross-prefix=aarch64-linux-gnu- --enable-pthreads --extra-ldflags="-static")
      strip_cmd="aarch64-linux-gnu-strip"
      ;;
    windows-amd64)
      bin="ffmpeg.exe"
      extra+=(--enable-cross-compile --target-os=mingw32 --arch=x86_64 --cross-prefix=x86_64-w64-mingw32- --enable-w32threads --extra-ldflags="-static")
      strip_cmd="x86_64-w64-mingw32-strip"
      ;;
    windows-arm64)
      bin="ffmpeg.exe"
      if ! command -v aarch64-w64-mingw32-gcc >/dev/null 2>&1; then
        echo "[$target] aarch64-w64-mingw32-gcc not found; skipping windows-arm64 ffmpeg" >&2
        return 0
      fi
      extra+=(--enable-cross-compile --target-os=mingw32 --arch=aarch64 --cross-prefix=aarch64-w64-mingw32- --enable-w32threads --extra-ldflags="-static")
      strip_cmd="aarch64-w64-mingw32-strip"
      ;;
  esac

  echo "[$target] configuring minimal ffmpeg ${FFMPEG_VERSION}..."
  (
    cd "$bdir"
    "$SRC_DIR/configure" "${COMMON_FLAGS[@]}" "${extra[@]}" >/dev/null
    echo "[$target] building with -j${jobs}..."
    make -j"$jobs" "$bin" >/dev/null
  )

  cp "$bdir/$bin" "$out"
  if command -v "$strip_cmd" >/dev/null 2>&1; then
    "$strip_cmd" "$out"
  fi
  chmod 0755 "$out"

  # Smoke-test native host binary to ensure both H.264 and HEVC decoders are compiled in.
  if [[ "$target" == "linux-amd64" && "$(uname -s)" == "Linux" && "$(uname -m)" == "x86_64" ]]; then
    dec="$("$out" -hide_banner -decoders)"
    grep -qE ' h264 ' <<< "$dec" || { echo "[$target] missing h264 decoder" >&2; exit 1; }
    grep -qE ' hevc ' <<< "$dec" || { echo "[$target] missing hevc decoder" >&2; exit 1; }
  fi

  ls -lh "$out"
}

for t in "${targets[@]}"; do
  build_target "$t"
done
