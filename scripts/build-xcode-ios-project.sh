#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT_DIR="$PWD"
export DEVELOPER_DIR="/Applications/Xcode.app/Contents/Developer"
export PATH="$ROOT_DIR/.toolchains/go/bin:$PATH"

SDK_PATH="$(xcrun --sdk iphoneos --show-sdk-path)"
CLANG_PATH="$(xcrun --sdk iphoneos --find clang)"
TARGET="arm64-apple-ios17.0"

PIN=""
if [[ -f "$HOME/Library/Application Support/anyremote/pairing_pin.txt" ]]; then
  PIN="$(tr -d ' \n\r' < "$HOME/Library/Application Support/anyremote/pairing_pin.txt")"
fi
HOST_ID="$(python3 -c 'import json,os; p=os.path.expanduser("~/Library/Application Support/anyremote/identity.json"); print(json.load(open(p))["device_id"])' 2>/dev/null || echo "")"
CAND_IPS="$(ifconfig | awk '/inet / && $2 != "127.0.0.1" && $2 !~ /^198\.18\./ {print $2}' | paste -sd ',' -)"
DEFAULT_EP=""
if [[ -n "$CAND_IPS" ]]; then
  DEFAULT_EP="$(python3 -c 'import sys; print(",".join(ip+":7890" for ip in sys.argv[1].split(",") if ip))' "$CAND_IPS")"
fi
TEAM_ID="${APPLE_TEAM_ID:-JCFBC7Q2CF}"

OUT_DIR="$ROOT_DIR/build/ios-xcode"
rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR/Sources" "$OUT_DIR/Assets.xcassets/AppIcon.appiconset" "$OUT_DIR/AnyRemote.xcodeproj/xcshareddata/xcschemes"

echo "1/4 正在编译 Go 核心与 MyGo 120Hz 原生 UI 为 iPhone arm64 静态库 (预设连接 ${DEFAULT_EP})..."
LDFLAGS="-s -w -X github.com/egoist/mygo.production=1"
if [[ -n "$DEFAULT_EP" ]]; then
  LDFLAGS="$LDFLAGS -X main.defaultMobileEndpoint=${DEFAULT_EP}"
fi
if [[ -n "$PIN" ]]; then
  LDFLAGS="$LDFLAGS -X main.defaultMobilePIN=${PIN}"
fi
if [[ -n "$HOST_ID" ]]; then
  LDFLAGS="$LDFLAGS -X main.defaultMobileHostID=${HOST_ID}"
fi

GOOS=ios GOARCH=arm64 CGO_ENABLED=1 \
  CC="$CLANG_PATH -target $TARGET -isysroot $SDK_PATH" \
  go build -trimpath -buildmode=c-archive \
  -ldflags="$LDFLAGS" \
  -o "$OUT_DIR/libapp.a" ./cmd/anyremote

echo "2/4 正在提取 MyGo UIKit + Metal 120Hz 原生 Swift 宿主与权限插件..."
MOD_DIR="$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)"
cp "$MOD_DIR/internal/mobile/ios/MyGo.h" "$OUT_DIR/MyGo.h"
cp "$MOD_DIR/internal/mobile/ios/Sources/MyGoHost/"*.swift "$OUT_DIR/Sources/"
chmod -R u+w "$OUT_DIR"
for sf in "$MOD_DIR/plugins/permissionflow/ios/"*.swift; do
  cp "$sf" "$OUT_DIR/Sources/Plugin_permissionflow_$(basename "$sf")"
done
cp "$ROOT_DIR/internal/uiapp/ios/QRScanPlugin.swift" "$OUT_DIR/Sources/Plugin_qrscan_QRScanPlugin.swift"
cat > "$OUT_DIR/Sources/PluginRegistry.swift" <<'SWIFT'
func registerPlugins() {
    PluginHost.register("permissionflow", PermissionFlowPlugin())
    PluginHost.register("qrscan", QRScanPlugin())
}
SWIFT

python3 - "$OUT_DIR/Sources/SurfaceWindow.swift" <<'PY'
import sys

path = sys.argv[1]
src = open(path, "r", encoding="utf-8").read()

# 1. Ensure UITextInputTraits properties are explicitly @objc-visible to UIKit on iOS 26/27 SDKs
old_traits = """    var keyboardType: UIKeyboardType = .default
    var returnKeyType: UIReturnKeyType = .default
    var autocapitalizationType: UITextAutocapitalizationType = .sentences
    var autocorrectionType: UITextAutocorrectionType = .default
    var spellCheckingType: UITextSpellCheckingType = .default
    var isSecureTextEntry = false
    var textContentType: UITextContentType! = nil"""

new_traits = """    @objc var keyboardType: UIKeyboardType = .default
    @objc var returnKeyType: UIReturnKeyType = .default
    @objc var autocapitalizationType: UITextAutocapitalizationType = .sentences
    @objc var autocorrectionType: UITextAutocorrectionType = .default
    @objc var spellCheckingType: UITextSpellCheckingType = .default
    @objc var isSecureTextEntry = false
    @objc var textContentType: UITextContentType! = nil"""

assert old_traits in src, "SurfaceWindow traits block not found"
src = src.replace(old_traits, new_traits, 1)

# 2. Re-acquire first responder if editing started before view moved into UIWindow
old_move = """        Go.send(Event.surfaceChanged(id: id, handle: Int(bitPattern: Unmanaged.passUnretained(drawHost).toOpaque()),
                                     width: Double(bounds.width), height: Double(bounds.height),
                                     scale: Double(w.screen.scale), refresh: hz))
    }"""

new_move = """        Go.send(Event.surfaceChanged(id: id, handle: Int(bitPattern: Unmanaged.passUnretained(drawHost).toOpaque()),
                                     width: Double(bounds.width), height: Double(bounds.height),
                                     scale: Double(w.screen.scale), refresh: hz))
        if editing && !isFirstResponder {
            w.makeKey()
            _ = becomeFirstResponder()
            reloadInputViews()
        }
    }"""

assert old_move in src, "SurfaceWindow didMoveToWindow block not found"
src = src.replace(old_move, new_move, 1)

# 3. Ensure software keyboard always raises even if SurfaceWindow was already firstResponder while keyboard was hidden
old_set = """        if editing && (!isFirstResponder || c.show != shows) {
            becomeFirstResponder()
        } else if !editing && wasEditing && isFirstResponder {
            resignFirstResponder()
        } else if editing && (traitsChanged || another) {
            reloadInputViews()
        }"""

new_set = """        if editing && (!wasEditing || !isFirstResponder || c.show != shows) {
            window?.makeKey()
            if isFirstResponder && Host.shared.root.keyboardFrame == nil {
                _ = super.resignFirstResponder()
            }
            let ok = becomeFirstResponder()
            reloadInputViews()
            if !ok {
                DispatchQueue.main.async { [weak self] in
                    guard let self, self.editing else { return }
                    self.window?.makeKey()
                    _ = self.becomeFirstResponder()
                    self.reloadInputViews()
                }
            }
        } else if !editing && wasEditing && isFirstResponder {
            _ = resignFirstResponder()
        } else if editing && (traitsChanged || another) {
            reloadInputViews()
        }"""

assert old_set in src, "SurfaceWindow setTextInput responder block not found"
src = src.replace(old_set, new_set, 1)

open(path, "w", encoding="utf-8").write(src)
PY

echo "3/4 正在配置 1024px 应用图标与 Info.plist..."
cat > "$OUT_DIR/Assets.xcassets/Contents.json" <<'JSON'
{ "info": { "author": "xcode", "version": 1 } }
JSON
cp "$ROOT_DIR/assets/icon.png" "$OUT_DIR/Assets.xcassets/AppIcon.appiconset/icon-1024.png"
cat > "$OUT_DIR/Assets.xcassets/AppIcon.appiconset/Contents.json" <<'JSON'
{
  "images": [
    {
      "filename": "icon-1024.png",
      "idiom": "universal",
      "platform": "ios",
      "size": "1024x1024"
    }
  ],
  "info": { "author": "xcode", "version": 1 }
}
JSON

BUILD_VER="$(date +%Y%m%d%H%M)"
cat > "$OUT_DIR/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDisplayName</key>
  <string>AnyRemote</string>
  <key>CFBundleExecutable</key>
  <string>\$(EXECUTABLE_NAME)</string>
  <key>CFBundleIdentifier</key>
  <string>\$(PRODUCT_BUNDLE_IDENTIFIER)</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>AnyRemote</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>1.0.1</string>
  <key>CFBundleVersion</key>
  <string>${BUILD_VER}</string>
  <key>NSCameraUsageDescription</key>
  <string>扫描电脑上的二维码来连接电脑。</string>
  <key>LSRequiresIPhoneOS</key>
  <true/>
  <key>CADisableMinimumFrameDurationOnPhone</key>
  <true/>
  <key>UIApplicationSupportsIndirectInputEvents</key>
  <true/>
  <key>UIApplicationSceneManifest</key>
  <dict>
    <key>UIApplicationSupportsMultipleScenes</key>
    <false/>
  </dict>
  <key>UILaunchScreen</key>
  <dict/>
  <key>UIRequiredDeviceCapabilities</key>
  <array><string>arm64</string></array>
  <key>UISupportedInterfaceOrientations</key>
  <array>
    <string>UIInterfaceOrientationPortrait</string>
    <string>UIInterfaceOrientationLandscapeLeft</string>
    <string>UIInterfaceOrientationLandscapeRight</string>
  </array>
  <key>CFBundleURLTypes</key>
  <array>
    <dict>
      <key>CFBundleURLName</key>
      <string>dev.suink.anyremote</string>
      <key>CFBundleURLSchemes</key>
      <array><string>anyremote</string></array>
    </dict>
  </array>
  <key>NSLocalNetworkUsageDescription</key>
  <string>用于在局域网自动发现并安全连接你的 Mac 电脑主机。</string>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsArbitraryLoads</key>
    <true/>
    <key>NSAllowsLocalNetworking</key>
    <true/>
  </dict>
</dict>
</plist>
PLIST

echo "4/4 正在生成 AnyRemote.xcodeproj 真机工程 (Team: $TEAM_ID)..."
python3 - "$OUT_DIR" "$TEAM_ID" <<'PY'
import glob, os, sys

out_dir = sys.argv[1]
team_id = sys.argv[2]
swift_files = sorted(os.path.basename(p) for p in glob.glob(os.path.join(out_dir, "Sources", "*.swift")))

build_files = []
file_refs = []
src_children = []
src_build_refs = []

for idx, name in enumerate(swift_files, start=1):
    fref = f"2000{idx:04d}"
    bref = f"2100{idx:04d}"
    file_refs.append(f'\t\t{fref} /* {name} */ = {{isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = "{name}"; sourceTree = "<group>"; }};')
    build_files.append(f'\t\t{bref} /* {name} in Sources */ = {{isa = PBXBuildFile; fileRef = {fref}; }};')
    src_children.append(fref)
    src_build_refs.append(bref)

# Assets.xcassets + libapp.a
file_refs.append('\t\t30000001 /* Assets.xcassets */ = {isa = PBXFileReference; lastKnownFileType = folder.assetcatalog; path = Assets.xcassets; sourceTree = "<group>"; };')
build_files.append('\t\t31000001 /* Assets.xcassets in Resources */ = {isa = PBXBuildFile; fileRef = 30000001; };')
file_refs.append('\t\t30000002 /* libapp.a */ = {isa = PBXFileReference; lastKnownFileType = archive.ar; path = libapp.a; sourceTree = "<group>"; };')
build_files.append('\t\t31000002 /* libapp.a in Frameworks */ = {isa = PBXBuildFile; fileRef = 30000002; };')
file_refs.append('\t\t30000003 /* MyGo.h */ = {isa = PBXFileReference; lastKnownFileType = sourcecode.c.h; path = MyGo.h; sourceTree = "<group>"; };')
file_refs.append('\t\t30000004 /* AnyRemote.app */ = {isa = PBXFileReference; explicitFileType = wrapper.application; includeInIndex = 0; path = AnyRemote.app; sourceTree = BUILT_PRODUCTS_DIR; };')

pbx = f"""// !$*UTF8*$!
{{
	archiveVersion = 1;
	classes = {{}};
	objectVersion = 56;
	objects = {{
{chr(10).join(build_files)}
{chr(10).join(file_refs)}
		40000001 = {{
			isa = PBXGroup;
			children = (40000002, 30000001, 30000002, 30000003, 40000003);
			sourceTree = "<group>";
		}};
		40000002 /* Sources */ = {{
			isa = PBXGroup;
			children = ({", ".join(src_children)});
			path = Sources;
			sourceTree = "<group>";
		}};
		40000003 /* Products */ = {{
			isa = PBXGroup;
			children = (30000004);
			name = Products;
			sourceTree = "<group>";
		}};
		50000001 /* Project object */ = {{
			isa = PBXProject;
			attributes = {{
				BuildIndependentTargetsInParallel = 1;
				LastUpgradeCheck = 1600;
				TargetAttributes = {{
					50000002 = {{
						CreatedOnToolsVersion = 16.0;
						ProvisioningStyle = Automatic;
					}};
				}};
			}};
			buildConfigurationList = 60000001;
			compatibilityVersion = "Xcode 14.0";
			developmentRegion = en;
			hasScannedForEncodings = 0;
			knownRegions = (en, Base);
			mainGroup = 40000001;
			productRefGroup = 40000003;
			projectDirPath = "";
			projectRoot = "";
			targets = (50000002);
		}};
		50000002 /* AnyRemote */ = {{
			isa = PBXNativeTarget;
			buildConfigurationList = 60000002;
			buildPhases = (50000003, 50000004, 50000005);
			buildRules = ();
			dependencies = ();
			name = AnyRemote;
			productName = AnyRemote;
			productReference = 30000004;
			productType = "com.apple.product-type.application";
		}};
		50000003 /* Sources */ = {{
			isa = PBXSourcesBuildPhase;
			buildActionMask = 2147483647;
			files = ({", ".join(src_build_refs)});
			runOnlyForDeploymentPostprocessing = 0;
		}};
		50000004 /* Frameworks */ = {{
			isa = PBXFrameworksBuildPhase;
			buildActionMask = 2147483647;
			files = (31000002);
			runOnlyForDeploymentPostprocessing = 0;
		}};
		50000005 /* Resources */ = {{
			isa = PBXResourcesBuildPhase;
			buildActionMask = 2147483647;
			files = (31000001);
			runOnlyForDeploymentPostprocessing = 0;
		}};
		60000001 = {{
			isa = XCConfigurationList;
			buildConfigurations = (70000001, 70000002);
			defaultConfigurationIsVisible = 0;
			defaultConfigurationName = Release;
		}};
		60000002 = {{
			isa = XCConfigurationList;
			buildConfigurations = (70000003, 70000004);
			defaultConfigurationIsVisible = 0;
			defaultConfigurationName = Release;
		}};
		70000001 /* Debug */ = {{
			isa = XCBuildConfiguration;
			buildSettings = {{
				CLANG_ENABLE_MODULES = YES;
				IPHONEOS_DEPLOYMENT_TARGET = 17.0;
				SDKROOT = iphoneos;
				SWIFT_VERSION = 5.0;
			}};
			name = Debug;
		}};
		70000002 /* Release */ = {{
			isa = XCBuildConfiguration;
			buildSettings = {{
				CLANG_ENABLE_MODULES = YES;
				IPHONEOS_DEPLOYMENT_TARGET = 17.0;
				SDKROOT = iphoneos;
				SWIFT_COMPILATION_MODE = wholemodule;
				SWIFT_OPTIMIZATION_LEVEL = "-O";
				SWIFT_VERSION = 5.0;
			}};
			name = Release;
		}};
		70000003 /* Debug */ = {{
			isa = XCBuildConfiguration;
			buildSettings = {{
				ASSETCATALOG_COMPILER_APPICON_NAME = AppIcon;
				CODE_SIGN_IDENTITY = "Apple Development";
				CODE_SIGN_STYLE = Automatic;
				DEVELOPMENT_TEAM = {team_id};
				ENABLE_USER_SCRIPT_SANDBOXING = NO;
				INFOPLIST_FILE = Info.plist;
				IPHONEOS_DEPLOYMENT_TARGET = 17.0;
				LIBRARY_SEARCH_PATHS = ("$(inherited)", "$(PROJECT_DIR)");
				OTHER_LDFLAGS = (
					"-lresolv",
					"-framework", "UIKit",
					"-framework", "WebKit",
					"-framework", "Metal",
					"-framework", "QuartzCore",
					"-framework", "CoreText",
					"-framework", "CoreGraphics",
					"-framework", "Security",
					"-framework", "CoreFoundation",
					"-framework", "UserNotifications",
					"-framework", "UniformTypeIdentifiers",
					"-framework", "Network",
					"-framework", "AVFoundation"
				);
				PRODUCT_BUNDLE_IDENTIFIER = dev.suink.anyremote;
				PRODUCT_NAME = "$(TARGET_NAME)";
				SDKROOT = iphoneos;
				SWIFT_OBJC_BRIDGING_HEADER = MyGo.h;
				SWIFT_VERSION = 5.0;
				TARGETED_DEVICE_FAMILY = "1,2";
			}};
			name = Debug;
		}};
		70000004 /* Release */ = {{
			isa = XCBuildConfiguration;
			buildSettings = {{
				ASSETCATALOG_COMPILER_APPICON_NAME = AppIcon;
				CODE_SIGN_IDENTITY = "Apple Development";
				CODE_SIGN_STYLE = Automatic;
				DEVELOPMENT_TEAM = {team_id};
				ENABLE_USER_SCRIPT_SANDBOXING = NO;
				INFOPLIST_FILE = Info.plist;
				IPHONEOS_DEPLOYMENT_TARGET = 17.0;
				LIBRARY_SEARCH_PATHS = ("$(inherited)", "$(PROJECT_DIR)");
				OTHER_LDFLAGS = (
					"-lresolv",
					"-framework", "UIKit",
					"-framework", "WebKit",
					"-framework", "Metal",
					"-framework", "QuartzCore",
					"-framework", "CoreText",
					"-framework", "CoreGraphics",
					"-framework", "Security",
					"-framework", "CoreFoundation",
					"-framework", "UserNotifications",
					"-framework", "UniformTypeIdentifiers",
					"-framework", "Network",
					"-framework", "AVFoundation"
				);
				PRODUCT_BUNDLE_IDENTIFIER = dev.suink.anyremote;
				PRODUCT_NAME = "$(TARGET_NAME)";
				SDKROOT = iphoneos;
				SWIFT_OBJC_BRIDGING_HEADER = MyGo.h;
				SWIFT_COMPILATION_MODE = wholemodule;
				SWIFT_OPTIMIZATION_LEVEL = "-O";
				SWIFT_VERSION = 5.0;
				TARGETED_DEVICE_FAMILY = "1,2";
			}};
			name = Release;
		}};
	}};
	rootObject = 50000001;
}}
"""
open(os.path.join(out_dir, "AnyRemote.xcodeproj", "project.pbxproj"), "w").write(pbx)
PY

cat > "$OUT_DIR/AnyRemote.xcodeproj/xcshareddata/xcschemes/AnyRemote.xcscheme" <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<Scheme LastUpgradeVersion = "1600" version = "1.7">
   <BuildAction parallelizeBuildables = "YES" buildImplicitDependencies = "YES">
      <BuildActionEntries>
         <BuildActionEntry buildForTesting = "YES" buildForRunning = "YES" buildForProfiling = "YES" buildForArchiving = "YES" buildForAnalyzing = "YES">
            <BuildableReference BuildableIdentifier = "primary" BlueprintIdentifier = "50000002" BuildableName = "AnyRemote.app" BlueprintName = "AnyRemote" ReferencedContainer = "container:AnyRemote.xcodeproj">
            </BuildableReference>
         </BuildActionEntry>
      </BuildActionEntries>
   </BuildAction>
   <LaunchAction buildConfiguration = "Release" selectedDebuggerIdentifier = "" selectedLauncherIdentifier = "Xcode.IDEFoundation.Launcher.PosixSpawn" launchStyle = "0" useCustomWorkingDirectory = "NO" ignoresPersistentStateOnLaunch = "NO" debugDocumentVersioning = "YES" allowLocationSimulation = "YES">
      <BuildableProductRunnable runnableDebuggingMode = "0">
         <BuildableReference BuildableIdentifier = "primary" BlueprintIdentifier = "50000002" BuildableName = "AnyRemote.app" BlueprintName = "AnyRemote" ReferencedContainer = "container:AnyRemote.xcodeproj">
         </BuildableReference>
      </BuildableProductRunnable>
   </LaunchAction>
</Scheme>
XML

echo "✓ 已生成完整 Xcode 工程: $OUT_DIR/AnyRemote.xcodeproj"
