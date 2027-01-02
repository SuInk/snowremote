import base64
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import call, patch
import zipfile
from pathlib import Path

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

import sync_stable as sync


class CanaryCleanupTest(unittest.TestCase):
    @patch.object(sync, "gh")
    def test_only_superseded_canary_prereleases(self, gh):
        tags = ["v1.0.2-canary.14", "v1.0.5-canary.8", "v1.0.10-canary.1",
                "v1.0.5-beta.1", "v1.0.5-rc.1", "desktop-updates", "v1.0.5",
                "v1.0.5-canary.2-extra", "v1.0.5-canary.3"]
        gh.return_value = json.dumps([{"tagName": tag, "isPrerelease": tag != tags[-1]}
                                      for tag in tags])
        sync.prune_canaries("v1.0.5")
        self.assertIn("--exclude-drafts", gh.call_args_list[0].args)
        self.assertEqual(gh.call_args_list[1:], [
            call("release", "delete", tag, "--repo", sync.DEST, "--cleanup-tag", "--yes")
            for tag in tags[:2]
        ])

    @patch.object(sync, "prune_canaries")
    @patch.object(sync, "latest")
    def test_retry_only_on_current_published_sync(self, latest, prune):
        latest.return_value = {"tag_name": "v1.0.5", "assets": [
            {"name": name} for name in sync.expected_assets("1.0.5")]}
        with patch("sys.argv", ["sync_stable.py"]):
            sync.main()
        prune.assert_not_called()
        with patch("sys.argv", ["sync_stable.py", "--publish"]):
            sync.main()
        prune.assert_called_once_with("v1.0.5")


class ReleaseNotesTest(unittest.TestCase):
    def test_curated_pages(self):
        for path in (sync.ROOT / ".github" / "release-notes").glob("*.md"):
            with self.subTest(path=path):
                tag = path.stem
                notes = sync.release_notes({"tag_name": tag, "body": "Short app note"}, "v0.0.0")
                self.assertNotIn("Short app note", notes)
                self.assertEqual(notes.count("## 安装与下载"), 1)
                self.assertEqual(notes.count("## 升级指南"), 1)
                self.assertLess(notes.index("## 安装与下载"), notes.index("## 升级指南"))
                urls = re.findall(r"\]\(https://github.com/SuInk/snowremote/releases/download/([^)]*)\)", notes)
                self.assertCountEqual(urls, [f"{tag}/{name}" for name in sync.expected_assets(tag[1:])])
                self.assertTrue(notes.endswith(f"/compare/v0.0.0...{tag})"))
                self.assertLess(len(notes), 125000)

    def test_unplanned_release_retains_upstream_notes(self):
        notes = sync.release_notes({"tag_name": "v999.0.1", "body": "修复窗口闪动。"}, "v999.0.0")
        self.assertIn("修复窗口闪动。", notes)
        self.assertIn("v999.0.0...v999.0.1", notes)
        self.assertNotIn("canary", notes)
        self.assertNotIn("latest/download", notes)

    def test_reject_non_stable_or_reversed_tags(self):
        for prev in ["v1.0.5-canary.7", "v1.0.5", "v1.0.6"]:
            with self.assertRaises(ValueError):
                sync.release_notes({"tag_name": "v1.0.5"}, prev)


class SyncTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.key = key = Ed25519PrivateKey.generate()
        self.pub = key.public_key()
        self.release = dict(tag_name="v1.2.3", published_at="2026-01-01T00:00:00Z",
                            draft=False, prerelease=False, body="Release notes")
        for _, _, src, _ in sync.packages("1.2.3"):
            (self.root / src).write_bytes(src.encode())
        for name in ("install.sh", "install.ps1"):
            (self.root / name).write_text(sync.SOURCE)
        for system in sync.PLATFORMS:
            for arch in sync.ARCHES:
                platform = f"{system}-{arch}"
                archive = self.root / f"snowremote-1.2.3-{platform}.tar.gz"
                archive.write_bytes(platform.encode())
                signature = key.sign(bytes.fromhex(sync.digest(archive)))
                data = dict(version="1.2.3", size=archive.stat().st_size, url=sync.SOURCE,
                            signature=base64.b64encode(signature).decode())
                (self.root / f"update-{platform}.json").write_text(json.dumps(data))
        self.hashes()

    def hashes(self):
        sums = self.root / "SHA256SUMS"
        sums.write_text("".join(f"{sync.digest(p)}  {p.name}\n" for p in self.root.iterdir() if p != sums))
        self.release["assets"] = [dict(name=p.name, digest="sha256:" + sync.digest(p)) for p in self.root.iterdir()]

    def test_win7_separate_updates(self):
        previews = sync.win7_names("1.2.3")
        self.assertEqual(previews, {"snowremote-windows-win7-386.exe", "snowremote-windows-win7-amd64.exe"})
        for name in sync.win7_files("1.2.3"):
            (self.root / name).write_bytes(name.encode())
        for arch in ("386", "amd64"):
            archive = self.root / f"snowremote-1.2.3-win7-{arch}.tar.gz"
            archive.write_bytes(arch.encode())
            sig = self.key.sign(bytes.fromhex(sync.digest(archive)))
            (self.root / f"update-win7-{arch}.json").write_text(json.dumps(dict(
                version="1.2.3", size=archive.stat().st_size, signature=base64.b64encode(sig).decode())))
        self.hashes()
        sync.prepare(self.root, self.release, self.pub)
        stable = self.root / "stable"
        self.assertEqual({p.name for p in stable.iterdir()}, sync.expected_assets("1.2.3") | previews)
        item = json.loads((stable / "latest.json").read_text())["releases"][0]
        self.assertNotIn("win7", str(item["packages"]))
        for src, dst in sync.win7_files("1.2.3").items():
            self.assertEqual((stable / dst).read_bytes(), src.encode())
        sync.verify_replaceable(self.root, "1.2.3", [
            dict(name=p.name, digest="sha256:" + sync.digest(p)) for p in stable.iterdir()
        ])
        for arch in ("386", "amd64"):
            self.assertTrue(item["updates"]["win7-" + arch]["url"].endswith(f"-win7-{arch}.tar.gz"))
        notes = sync.release_notes(self.release, "v1.2.2")
        for name in previews:
            self.assertIn(name, notes)
        dest = dict(tag_name="v1.2.3", assets=[dict(name=p.name) for p in stable.iterdir()])
        self.assertFalse(sync.needs_sync("v1.2.3", dest))
        dest["assets"].append(dict(name="snowremote-windows-win7-386-1.2.2.zip"))
        self.assertTrue(sync.needs_sync("v1.2.3", dest))

    def test_win7_requires_both_architectures(self):
        (self.root / "snowremote-windows-win7-386-1.2.3.exe").write_bytes(b"preview")
        self.hashes()
        with self.assertRaisesRegex(ValueError, "Incomplete Win7"):
            sync.prepare(self.root, self.release, self.pub)

    def test_import(self):
        sync.prepare(self.root, self.release, self.pub)
        manifest = json.loads((self.root / "stable" / "latest.json").read_text())["releases"][0]
        self.assertFalse(manifest["prerelease"])
        self.assertEqual(manifest["notes"], self.release["body"])
        self.assertEqual(len(manifest["packages"]), 10)
        sources = {dst: src for _, _, src, dst in sync.packages("1.2.3")}
        self.assertEqual(set(sources), {
            "snowremote-macos-amd64.dmg",
            "snowremote-macos-arm64.dmg",
            "snowremote-windows-amd64.exe",
            "snowremote-windows-arm64.exe",
            "snowremote-linux-amd64.deb",
            "snowremote-linux-arm64.deb",
            "snowremote-linux-amd64.rpm",
            "snowremote-linux-arm64.rpm",
            "snowremote-android-arm64.apk",
            "snowremote-ios-arm64.ipa",
        })
        for rule in manifest["packages"]:
            self.assertIn(rule["asset"], sources)
            self.assertNotIn("1.2.3", rule["asset"])
            self.assertEqual(rule["sha256"], sync.digest(self.root / sources[rule["asset"]]))
        self.assertEqual(len(manifest["assets"]), 10)
        self.assertEqual({p.name for p in (self.root / "stable").iterdir()},
                         set(sources) | {"latest.json"})
        for asset in manifest["assets"]:
            self.assertNotIn("1.2.3", asset["name"])
            self.assertEqual(asset["url"], f"https://github.com/SuInk/snowremote/releases/download/v1.2.3/{asset['name']}")
            self.assertEqual(asset["sha256"], sync.digest(self.root / "stable" / asset["name"]))
        self.assertEqual(len(manifest["updates"]), 6)
        for platform, item in manifest["updates"].items():
            name = f"snowremote-1.2.3-{platform}.tar.gz"
            self.assertEqual(item["url"], f"https://github.com/SuInk/snowremote/releases/download/desktop-updates/{name}")
            self.assertEqual(item["sha256"], sync.digest(self.root / "updates" / name))

    def test_tampered_archive_even_with_new_checksums(self):
        (self.root / "snowremote-1.2.3-linux-amd64.tar.gz").write_bytes(b"x" * len("linux-amd64"))
        self.hashes()
        with self.assertRaises(InvalidSignature):
            sync.prepare(self.root, self.release, self.pub)

    def test_reject_wrong_digest(self):
        (self.root / "snowremote.apk").write_bytes(b"different")
        with self.assertRaises(ValueError):
            sync.prepare(self.root, self.release, self.pub)

    def test_needs_sync_and_replaceable_assets(self):
        current_legacy = dict(
            tag_name="v1.2.3",
            assets=[dict(name=src, digest="sha256:" + sync.digest(self.root / src))
                    for _, _, src, _ in sync.packages("1.2.3")] + [dict(name="latest.json", digest="sha256:00")],
        )
        self.assertTrue(sync.needs_sync("v1.2.3", current_legacy))
        sync.verify_replaceable(self.root, "1.2.3", current_legacy["assets"])

        current_migrated = dict(
            tag_name="v1.2.3",
            assets=[dict(name=dst, digest="sha256:" + sync.digest(self.root / src))
                    for _, _, src, dst in sync.packages("1.2.3")] + [dict(name="latest.json", digest="sha256:00")],
        )
        self.assertFalse(sync.needs_sync("v1.2.3", current_migrated))
        self.assertFalse(sync.needs_sync("v1.2.2", current_legacy))
        self.assertTrue(sync.needs_sync("v1.2.4", current_migrated))

        bad_assets = current_legacy["assets"] + [dict(name="unexpected.exe", digest="sha256:00")]
        with self.assertRaises(ValueError):
            sync.verify_replaceable(self.root, "1.2.3", bad_assets)

    def test_android_cert_and_badging_parsers(self):
        fp = sync.ANDROID_CERT_SHA256
        sync.check_apk_certs(f"Signer #1 certificate DN: CN=AnyRemote\nSigner #1 certificate SHA-256 digest: {fp}\n")
        colon_upper = ":".join(fp[i:i + 2] for i in range(0, len(fp), 2)).upper()
        sync.check_apk_certs(
            f"Signer (minSdkVersion=26, maxSdkVersion=32) certificate SHA-256 digest: {fp}\r\n"
            f"Signer (minSdkVersion=33, maxSdkVersion=2147483647) certificate SHA-256 digest: {colon_upper}\r\n"
        )
        with self.assertRaises(ValueError):
            sync.check_apk_certs("Verifies\n")
        with self.assertRaises(ValueError):
            sync.check_apk_certs(
                f"Signer #1 certificate SHA-256 digest: {fp}\n"
                f"Signer #2 certificate SHA-256 digest: {'0' * 64}\n"
            )

        sync.check_apk_badging(
            "WARNING: some notice\npackage: name='com.snowremote.app' versionCode='1000004' versionName='1.0.4'\n",
            "1.0.4",
        )
        with self.assertRaises(ValueError):
            sync.check_apk_badging("package: name='com.anyremote.app' versionName='1.0.4'\n", "1.0.4")
        with self.assertRaises(ValueError):
            sync.check_apk_badging("package: name='com.snowremote.app' versionName='1.0.3'\n", "1.0.4")

    def test_android_build_tools_version_sorting(self):
        sdk = self.root / "sdk"
        for ver in ("9.0.0", "35.0.0", "36.0.0", "36.1.0"):
            d = sdk / "build-tools" / ver
            d.mkdir(parents=True)
            (d / "apksigner").write_text("")
            (d / "aapt2").write_text("")
        ignored = sdk / "build-tools" / "debian"
        ignored.mkdir(parents=True)
        (ignored / "apksigner").write_text("")
        self.assertEqual(sync.android_build_tools(sdk).name, "36.1.0")

    def test_real_apksigner_roundtrip(self):
        sdk_root = os.environ.get("ANDROID_HOME")
        keytool = shutil.which("keytool")
        if not sdk_root or not Path(sdk_root, "build-tools").is_dir() or not keytool:
            self.skipTest("ANDROID_HOME or keytool not available")
        tools = sync.android_build_tools(sdk_root)
        jars = sorted(Path(sdk_root, "platforms").glob("android-*/android.jar"))
        if not jars or not (tools / "aapt2").is_file():
            self.skipTest("Android platform jar or aapt2 not available")
        ks = self.root / "test.jks"
        subprocess.check_call([
            keytool, "-genkeypair", "-keystore", str(ks), "-storepass", "password",
            "-keypass", "password", "-alias", "rel", "-keyalg", "RSA", "-keysize", "2048",
            "-validity", "1", "-dname", "CN=Test",
        ], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        der = subprocess.check_output([
            keytool, "-exportcert", "-keystore", str(ks), "-storepass", "password", "-alias", "rel",
        ])
        expected = hashlib.sha256(der).hexdigest()
        manifest = self.root / "AndroidManifest.xml"
        manifest.write_text(
            '<manifest xmlns:android="http://schemas.android.com/apk/res/android" '
            'package="com.snowremote.app" android:versionCode="1002003" android:versionName="1.2.3">'
            '<uses-sdk android:minSdkVersion="26" android:targetSdkVersion="36"/>'
            '</manifest>'
        )
        unsigned = self.root / "unsigned.apk"
        apk_dir = self.root / "apk_dir"
        apk_dir.mkdir()
        signed = apk_dir / "snowremote.apk"
        subprocess.check_call([
            str(tools / "aapt2"), "link", "-o", str(unsigned),
            "--manifest", str(manifest), "-I", str(jars[-1]),
        ])
        with zipfile.ZipFile(unsigned, "a") as zf:
            zf.writestr("lib/arm64-v8a/libgojni.so", b"\x7fELF")
        subprocess.check_call([
            str(tools / "apksigner"), "sign", "--ks", str(ks), "--ks-key-alias", "rel",
            "--ks-pass", "pass:password", "--key-pass", "pass:password",
            "--v1-signing-enabled", "false", "--out", str(signed), str(unsigned),
        ])
        orig_fp = sync.ANDROID_CERT_SHA256
        try:
            sync.ANDROID_CERT_SHA256 = expected
            sync.verify_android(apk_dir, "1.2.3")
            with self.assertRaises(ValueError):
                sync.verify_android(apk_dir, "1.2.4")
            sync.ANDROID_CERT_SHA256 = "0" * 64
            with self.assertRaises(ValueError):
                sync.verify_android(apk_dir, "1.2.3")
        finally:
            sync.ANDROID_CERT_SHA256 = orig_fp

    def test_versions(self):
        self.assertGreater(sync.version("v1.0.10"), sync.version("v1.0.9"))
        for tag in ("v1.2.3-canary.4", "v1.2.3-rc.1", "v1.2", "v1.2.03"):
            with self.assertRaises(ValueError):
                sync.version(tag)


if __name__ == "__main__":
    unittest.main()
