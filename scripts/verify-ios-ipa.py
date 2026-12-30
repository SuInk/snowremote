"""Verify the final, locally built IPA before moving it into the release directory."""
import argparse
import plistlib
import subprocess
import tempfile
from pathlib import Path

IOS_DIR = Path(__file__).resolve().parents[1] / "ios"
MANIFEST = IOS_DIR / "AnyRemote/PrivacyInfo.xcprivacy"


def require(condition, message):
    if not condition:
        raise SystemExit(f"IPA validation failed: {message}")


def verify(app, channel, version, build, bundle_id):
    info = plistlib.loads((app / "Info.plist").read_bytes())
    for key, expected in (("CFBundleIdentifier", bundle_id), ("CFBundleDisplayName", "SnowRemote"),
                          ("CFBundleShortVersionString", version), ("CFBundleVersion", build)):
        require(info.get(key) == expected, f"{key} expected {expected}, got {info.get(key)}")
    subprocess.run(["lipo", "-verify_arch", "arm64", str(app / info["CFBundleExecutable"])], check=True)
    privacy = app / "PrivacyInfo.xcprivacy"
    require(privacy.is_file(), "missing PrivacyInfo.xcprivacy")
    require(plistlib.loads(privacy.read_bytes()) == plistlib.loads(MANIFEST.read_bytes()),
            "privacy manifest differs from the project")
    subprocess.run(["codesign", "--verify", "--deep", "--strict", str(app)], check=True)
    signature = subprocess.check_output(["codesign", "-dvv", str(app)], stderr=subprocess.STDOUT, text=True)
    profile = app / "embedded.mobileprovision"
    if channel == "sideload":
        require("Signature=adhoc" in signature and not profile.exists(), "expected a sideload signature")
        return
    key = "ITSAppUsesNonExemptEncryption"
    declared = plistlib.loads((IOS_DIR / "Info.plist").read_bytes()).get(key)
    require(isinstance(declared, bool), f"review export compliance and set {key} in ios/Info.plist")
    require(info.get(key) is declared, f"missing or mismatched {key} in App Store IPA")
    require("Authority=Apple Distribution:" in signature, "missing Apple Distribution signature")
    require(profile.is_file(), "missing App Store profile")
    data = plistlib.loads(subprocess.check_output(["security", "cms", "-D", "-i", str(profile)]))
    ent = data["Entitlements"]
    require("ProvisionedDevices" not in data and not data.get("ProvisionsAllDevices")
            and ent.get("beta-reports-active") and not ent.get("get-task-allow"),
            "profile is not for the App Store")
    signed = plistlib.loads(subprocess.check_output(["codesign", "-d", "--entitlements", ":-", str(app)],
                                                    stderr=subprocess.DEVNULL))
    require(signed.get("application-identifier") == ent.get("application-identifier")
            == data["ApplicationIdentifierPrefix"][0] + "." + bundle_id, "unexpected signed application ID")
    require("Default" in ent.get("com.apple.developer.applesignin", []), "profile missing Sign in with Apple")
    require(not signed.get("get-task-allow") and "Default" in signed.get("com.apple.developer.applesignin", []),
            "debugging enabled or Sign in with Apple entitlement missing")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ipa", type=Path)
    parser.add_argument("channel", choices=["appstore", "sideload"])
    parser.add_argument("version")
    parser.add_argument("build")
    parser.add_argument("--bundle-id", choices=["com.snowremote.app", "net.0oq.anyremote"], default="com.snowremote.app")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        subprocess.run(["ditto", "-x", "-k", str(args.ipa.resolve()), tmp], check=True)
        verify(Path(tmp) / "Payload/AnyRemote.app", args.channel, args.version, args.build, args.bundle_id)
    print(f"Verified {args.channel} {args.version} ({args.build}), signature and PrivacyInfo.xcprivacy")
