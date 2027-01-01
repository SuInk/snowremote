"""Verify the test packages and emit a schema 1 release manifest from packages/."""
import json
import os
from datetime import datetime, timezone
from hashlib import sha256
from pathlib import Path


def targets(version):
    for arch in ("amd64", "arm64"):
        yield "darwin", arch, f"snowremote-macos-{arch}-{version}.dmg"
        yield "windows", arch, f"snowremote-windows-{arch}-{version}.exe"
        for fmt in ("deb", "rpm"):
            yield "linux", arch, f"snowremote-linux-{arch}-{version}.{fmt}"
        # Both ABIs ship in the same debug APK.
        yield "android", arch, f"snowremote-android-debug-{version}.apk"
    for arch in ("386", "amd64"):
        yield "windows", arch, f"snowremote-windows-win7-{arch}-{version}.zip"
    yield "ios", "arm64", f"snowremote-ios-arm64-{version}.ipa"


def verified_hashes(version):
    names = {name for _, _, name in targets(version)}
    found = {p.name for p in Path(".").glob("snowremote*")}
    if found != names:
        raise ValueError(f"Missing packages: {names - found}, unexpected: {found - names}")

    # Recompute every digest and require an exact match, including file count.
    hashes = {}
    for name in sorted(names):
        digest = sha256()
        with open(name, "rb") as f:
            for chunk in iter(lambda: f.read(1024 * 1024), b""):
                digest.update(chunk)
        hashes[name] = digest.hexdigest()
    sums = Path("SHA256SUMS").read_text().splitlines()
    if sorted(sums) != sorted(f"{digest}  {name}" for name, digest in hashes.items()):
        raise ValueError("SHA256SUMS does not match release packages")
    return hashes


def manifest(repository, tag):
    url = f"https://github.com/{repository}/releases"
    download = f"{url}/download/{tag}"
    version = tag.removeprefix("v")
    hashes = verified_hashes(version)
    assets = [
        {"name": name, "url": f"{download}/{name}", "size": Path(name).stat().st_size, "sha256": hashes[name]}
        for name in hashes
    ]
    packages = [
        {"os": system, "arch": arch, "asset": name, "sha256": hashes[name],
         "format": name.rsplit(".", 1)[1]}
        for system, arch, name in targets(version)
    ]
    is_pre = "-" in tag
    name = f"SnowRemote {tag} (Canary)" if "-canary." in tag else f"SnowRemote {tag}"
    release = {
        "prerelease": is_pre,
        "tag": tag,
        "name": name,
        "date": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "url": f"{url}/tag/{tag}",
        "checksum_available": True,
        "checksum_url": f"{download}/latest.json",
        "assets": assets,
        "packages": packages,
    }
    return {"schema": 1, "releases": [release]}


if __name__ == "__main__":
    tag = os.environ.get("RELEASE_TAG") or os.environ["GITHUB_REF_NAME"]
    data = manifest(os.environ["GITHUB_REPOSITORY"], tag)
    print(json.dumps(data, ensure_ascii=False, indent=2))
