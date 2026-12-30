#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export DEVELOPER_DIR="/Applications/Xcode.app/Contents/Developer"
export PATH="$ROOT_DIR/.toolchains/go/bin:$PATH"

echo "=== SnowRemote iOS 纯原生真机一键编译、签名与安装 ==="

if [[ ! -d "/Applications/Xcode.app" ]]; then
  echo "未在 /Applications 中检测到 Xcode.app，请先从 App Store 安装 Xcode。"
  exit 1
fi

TARGET_DEVICE="${DEVICE:-}"
if [[ -z "$TARGET_DEVICE" ]]; then
  TARGET_DEVICE="$(python3 - <<'PY' 2>/dev/null || true
import json, os, subprocess, tempfile
fd, jpath = tempfile.mkstemp(suffix=".json")
os.close(fd)
try:
    subprocess.run(["xcrun", "devicectl", "list", "devices", "--json-output", jpath], capture_output=True, timeout=10)
    data = json.load(open(jpath))
    for d in data.get("result", {}).get("devices", []):
        hw = d.get("hardwareProperties", {})
        conn = d.get("connectionProperties", {})
        plat = hw.get("platform", "")
        udid = hw.get("udid", "") or d.get("identifier", "")
        pairing = conn.get("pairingState", "")
        if "iOS" in plat and udid and pairing == "paired":
            print(udid)
            break
except Exception:
    pass
finally:
    if os.path.exists(jpath):
        os.remove(jpath)
PY
)"
fi

if [[ -z "$TARGET_DEVICE" ]]; then
  echo "未检测到已配对的 iPhone 真机，请连接 iPhone 并在手机上点击「信任此电脑」后重试。"
  exit 1
fi
echo "✓ 目标 iPhone 真机 UDID: $TARGET_DEVICE"

chmod +x "$ROOT_DIR/scripts/build-xcode-ios-project.sh"
"$ROOT_DIR/scripts/build-xcode-ios-project.sh"

echo "5/6 正在执行 Xcode Release 真机编译与自动签名..."
xcodebuild -project "$ROOT_DIR/build/ios-xcode/AnyRemote.xcodeproj" \
  -scheme AnyRemote \
  -configuration Release \
  -destination "id=$TARGET_DEVICE" \
  -derivedDataPath "$ROOT_DIR/build/ios-derived" \
  -allowProvisioningUpdates \
  build | tail -n 20

echo "6/6 正在安装并启动到 iPhone 真机..."
xcrun devicectl device install app --device "$TARGET_DEVICE" "$ROOT_DIR/build/ios-derived/Build/Products/Release-iphoneos/AnyRemote.app"
xcrun devicectl device process launch --device "$TARGET_DEVICE" --terminate-existing net.0oq.snowremote || \
  echo "✓ 已安装完成（若手机当前处于锁屏状态，解锁手机点击桌面 SnowRemote 图标即可打开）。"
