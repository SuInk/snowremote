import base64
import json
import tempfile
import unittest
from pathlib import Path

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

import sync_stable as sync


class SyncTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        key = Ed25519PrivateKey.generate()
        self.pub = key.public_key()
        self.release = dict(tag_name="v1.2.3", published_at="2026-01-01T00:00:00Z",
                            draft=False, prerelease=False, body="Release notes")
        for _, _, name in sync.packages("1.2.3"):
            (self.root / name).write_bytes(b"package")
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

    def test_import(self):
        sync.prepare(self.root, self.release, self.pub)
        manifest = json.loads((self.root / "stable" / "latest.json").read_text())["releases"][0]
        self.assertFalse(manifest["prerelease"])
        self.assertEqual(len(manifest["packages"]), 11)
        for rule in manifest["packages"]:
            self.assertEqual(rule["sha256"], sync.digest(self.root / rule["asset"]))
        self.assertEqual(len(manifest["assets"]), 10)
        self.assertEqual({p.name for p in (self.root / "stable").iterdir()},
                         {n for _, _, n in sync.packages("1.2.3")} | {"latest.json"})
        for asset in manifest["assets"]:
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

    def test_versions(self):
        self.assertGreater(sync.version("v1.0.10"), sync.version("v1.0.9"))
        for tag in ("v1.2.3-canary.4", "v1.2.3-rc.1", "v1.2", "v1.2.03"):
            with self.assertRaises(ValueError):
                sync.version(tag)


if __name__ == "__main__":
    unittest.main()
