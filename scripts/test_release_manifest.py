"""Exercise the release manifest without building or publishing clients."""
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


class ReleaseManifestTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.directory = Path(tmp.name)
        self.expected = {("ios", "arm64", "ipa"): "snowremote-ios-arm64-1.2.3.ipa"}
        for arch in ("amd64", "arm64"):
            self.expected["android", arch, "apk"] = "snowremote-android-debug-1.2.3.apk"
            self.expected["darwin", arch, "dmg"] = f"snowremote-macos-{arch}-1.2.3.dmg"
            self.expected["windows", arch, "exe"] = f"snowremote-windows-{arch}-1.2.3.exe"
            for fmt in ("deb", "rpm"):
                self.expected["linux", arch, fmt] = f"snowremote-linux-{arch}-1.2.3.{fmt}"
        for arch in ("386", "amd64"):
            self.expected["windows", arch, "zip"] = f"snowremote-windows-win7-{arch}-1.2.3.zip"
        sums = []
        for name in sorted(set(self.expected.values())):
            data = name.encode()
            (self.directory / name).write_bytes(data)
            sums.append(f"{hashlib.sha256(data).hexdigest()}  {name}\n")
        (self.directory / "SHA256SUMS").write_text("".join(sums))

    def generate(self):
        return subprocess.run(
            [sys.executable, str(Path(__file__).resolve().with_name("release-manifest.py"))],
            cwd=self.directory, text=True, capture_output=True,
            env=dict(os.environ, GITHUB_REPOSITORY="example/snowremote", GITHUB_REF_NAME="v1.2.3"),
        )

    def test_downloads(self):
        result = self.generate()
        self.assertEqual(result.returncode, 0, result.stderr)
        manifest = json.loads(result.stdout)
        self.assertEqual(manifest["schema"], 1)
        release, = manifest["releases"]
        url = "https://github.com/example/snowremote/releases/download/v1.2.3/"
        self.assertEqual(release["tag"], "v1.2.3")
        self.assertEqual(release["checksum_url"], url + "latest.json")
        assets = {asset["name"]: asset for asset in release["assets"]}
        self.assertEqual(set(assets), set(self.expected.values()))
        for name, asset in assets.items():
            self.assertEqual(asset["sha256"], hashlib.sha256(name.encode()).hexdigest())
            self.assertEqual(asset["url"], url + name)
            self.assertEqual(asset["size"], (self.directory / name).stat().st_size)
        for package in release["packages"]:
            key = package["os"], package["arch"], package["format"]
            name = self.expected.pop(key)
            self.assertEqual(package["asset"], name)
            self.assertEqual(package["sha256"], hashlib.sha256(name.encode()).hexdigest())
        self.assertFalse(self.expected)

    def assert_rejected(self, reason):
        result = self.generate()
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, "")
        self.assertIn(reason, result.stderr)

    def test_reject_missing_32_bit_client(self):
        (self.directory / "snowremote-windows-win7-386-1.2.3.zip").unlink()
        self.assert_rejected("Missing packages")

    def test_reject_x64_alias_in_filename(self):
        path = self.directory / "snowremote-windows-amd64-1.2.3.exe"
        path.rename(self.directory / "snowremote-windows-x64-1.2.3.exe")
        self.assert_rejected("Missing packages")

    def test_reject_tag_prefix_in_filename(self):
        path = self.directory / "snowremote-macos-arm64-1.2.3.dmg"
        path.rename(self.directory / "snowremote-macos-arm64-v1.2.3.dmg")
        self.assert_rejected("Missing packages")

    def test_reject_mismatched_packages(self):
        path = self.directory / "snowremote-ios-arm64-1.2.3.ipa"
        path.unlink()
        self.assert_rejected("Missing packages")
        path.write_bytes(b"modified")
        self.assert_rejected("SHA256SUMS does not match")
        path.write_bytes(path.name.encode())
        (self.directory / "snowremote-extra.apk").touch()
        self.assert_rejected("unexpected")


if __name__ == "__main__":
    unittest.main()
