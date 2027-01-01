"""Import the official signed release without rebuilding clients or accessing signing keys."""
import argparse
import base64
import hashlib
import json
import os
import shutil
from pathlib import Path
import re
import subprocess
import tempfile

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

SOURCE = "SuInk/anyremote-releases"
DEST = "SuInk/snowremote"
UPDATE_TAG = "desktop-updates"
ROOT = Path(__file__).resolve().parents[1]
PLATFORMS = ("darwin", "windows", "linux")
ARCHES = ("amd64", "arm64")


def version(tag):
    if not re.fullmatch(r"v(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}", tag):
        raise ValueError(f"Expected a stable version, got {tag!r}")
    return tuple(map(int, tag[1:].split(".")))


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def packages(v):
    for arch in ARCHES:
        yield "darwin", arch, f"snowremote-{v}-{arch}.dmg"
        yield "windows", arch, f"snowremote-setup-{v}-{arch}.exe"
        yield "linux", arch, f"snowremote_{v}_{arch}.deb"
        rpm = "x86_64" if arch == "amd64" else "aarch64"
        yield "linux", arch, f"snowremote-{v}-1.{rpm}.rpm"
        yield "android", arch, "snowremote.apk"
    yield "ios", "arm64", "snowremote.ipa"


def verify_assets(directory, assets):
    expected = {a["name"]: a["digest"] for a in assets}
    actual = {p.name: "sha256:" + digest(p) for p in directory.iterdir()}
    if not actual or expected != actual:
        raise ValueError("Release assets differ from GitHub digests")


def verify_android(directory, v):
    sdk = Path(os.environ["ANDROID_HOME"]) / "build-tools"
    tools = sorted(p for p in sdk.iterdir() if (p / "apksigner").exists())[-1]
    apk = directory / "snowremote.apk"
    certs = subprocess.check_output([tools / "apksigner", "verify", "--print-certs", apk], text=True)
    fingerprint = "c9be0ccca28b2260da40f5cbdbcb32403ba784ed818fc0aac0ce4e67e0421774"
    if f"Signer #1 certificate SHA-256 digest: {fingerprint}" not in certs.splitlines():
        raise ValueError("Unexpected Android signing certificate")
    package = subprocess.check_output([tools / "aapt", "dump", "badging", apk], text=True).splitlines()[0]
    if not package.startswith("package: name='com.snowremote.app' ") or f"versionName='{v}'" not in package:
        raise ValueError("Unexpected Android package or version")


def prepare(directory, release, key):
    tag = release["tag_name"]
    version(tag)
    v = tag[1:]
    if release["draft"] or release["prerelease"]:
        raise ValueError("Not a published stable release")
    verify_assets(directory, release["assets"])
    sums = directory / "SHA256SUMS"
    files = {p.name: digest(p) for p in directory.iterdir() if p != sums}
    if sorted(sums.read_text().splitlines()) != sorted(f"{h}  {n}" for n, h in files.items()):
        raise ValueError("Invalid upstream SHA256SUMS")
    if "latest.json" in files:
        raise ValueError("Unexpected upstream latest.json")
    base = f"https://github.com/{DEST}/releases"
    download = f"{base}/download/{tag}"
    stable = directory / "stable"
    updates = directory / "updates"
    stable.mkdir()
    updates.mkdir()
    descriptors = {}

    def stage_archive(descriptor, asset):
        if not re.fullmatch(r"[a-zA-Z0-9_.-]+", asset) or asset not in files:
            raise ValueError(f"Invalid archive name: {asset}")
        path = directory / asset
        if descriptor["size"] != path.stat().st_size:
            raise ValueError(f"Wrong size for {asset}")
        key.verify(base64.b64decode(descriptor["signature"], validate=True), bytes.fromhex(files[asset]))
        descriptor["url"] = f"{base}/download/{UPDATE_TAG}/{asset}"
        descriptor["sha256"] = files[asset]
        if not (updates / asset).exists():
            os.link(path, updates / asset)

    for system in PLATFORMS:
        for arch in ARCHES:
            name = f"update-{system}-{arch}.json"
            path = directory / name
            m = json.loads(path.read_text())
            archive = f"snowremote-{v}-{system}-{arch}.tar.gz"
            if m["version"] != v:
                raise ValueError(f"Wrong version in {name}")
            stage_archive(m, archive)
            m.pop("previous", None)
            for delta in m.get("deltas") or []:
                stage_archive(delta, delta["url"].rsplit("/", 1)[-1])
            descriptors[f"{system}-{arch}"] = m

    assets = []
    for n in sorted({n for _, _, n in packages(v)}):
        os.link(directory / n, stable / n)
        assets.append({"name": n, "url": f"{download}/{n}", "size": (stable / n).stat().st_size,
                       "sha256": files[n]})
    rules = [{"os": system, "arch": arch, "asset": n, "format": n.rsplit(".", 1)[1],
              "sha256": files[n]} for system, arch, n in packages(v)]
    item = dict(tag=tag, name=f"SnowRemote {tag}", date=release["published_at"],
                notes=release["body"] or "", prerelease=False, url=f"{base}/tag/{tag}",
                checksum_available=True, checksum_url=f"{download}/latest.json",
                assets=assets, packages=rules, updates=descriptors)
    (stable / "latest.json").write_text(json.dumps(
        {"schema": 1, "releases": [item]}, ensure_ascii=False, indent=2) + "\n")


def gh(*args):
    return subprocess.check_output(["gh", *args], text=True).strip()


def latest(repo):
    return json.loads(gh("api", f"repos/{repo}/releases/latest"))


def publish_updates(directory):
    """One non-latest release holds immutable, versioned updater payloads."""
    args = ["--repo", DEST]
    endpoint = f"repos/{DEST}/releases/tags/{UPDATE_TAG}"
    try:
        release = json.loads(gh("api", endpoint))
    except subprocess.CalledProcessError as exc:
        if '"Not Found"' not in exc.output:
            raise
        gh("release", "create", UPDATE_TAG, *args, "--prerelease", "--latest=false",
           "--title", "SnowRemote 自动更新资源 / Desktop updates",
           "--notes", "仅供客户端自动更新。请从 [正式版 / Latest](https://github.com/SuInk/snowremote/releases/latest) 下载安装包。")
        release = json.loads(gh("api", endpoint))
    if not release["prerelease"] or release["draft"]:
        raise ValueError("Expected an update-only prerelease")

    def missing():
        url = f"repos/{DEST}/releases/{release['id']}/assets?per_page=100"
        pages = json.loads(gh("api", "--paginate", "--slurp", url))
        uploaded = {a["name"]: a["digest"] for page in pages for a in page}
        paths = []
        for p in directory.iterdir():
            if p.name not in uploaded:
                paths.append(str(p))
            elif uploaded[p.name] != "sha256:" + digest(p):
                raise ValueError(f"Conflicting signed payload: {p.name}")
        return paths

    paths = missing()
    if paths:
        gh("release", "upload", UPDATE_TAG, *args, *paths)
        if missing():
            raise ValueError("Incomplete desktop update upload")


def publish(directory, release):
    publish_updates(directory / "updates")
    directory = directory / "stable"
    tag = release["tag_name"]
    # A sync tag records the main branch at publication, not a rebuild of the binaries.
    target = subprocess.check_output(["git", "rev-list", "-1", "--first-parent",
                                      "--before=" + release["published_at"], "HEAD"], text=True).strip()
    if not target:
        raise ValueError("Missing release history")
    title = f"SnowRemote {tag}"
    args = ["--repo", DEST]
    drafts = json.loads(gh("release", "list", *args, "--limit", "100", "--json", "tagName,isDraft"))
    if not any(r["tagName"] == tag and r["isDraft"] for r in drafts):
        gh("release", "create", tag, *args, "--draft", "--target", target,
           "--title", title, "--notes", release["body"] or title)
    info = json.loads(gh("release", "view", tag, *args, "--json", "databaseId,isDraft,name,tagName"))
    if not info["isDraft"] or info["name"] != title or info["tagName"] != tag:
        raise ValueError("Refusing to modify an existing release")
    endpoint = f"repos/{DEST}/releases/{info['databaseId']}"
    uploaded = {a["name"]: a["digest"] for a in json.loads(gh("api", endpoint))["assets"]}
    missing = [str(p) for p in directory.iterdir() if p.name not in uploaded]
    if missing:
        gh("release", "upload", tag, *args, *missing)
    verify_assets(directory, json.loads(gh("api", endpoint))["assets"])
    if latest(SOURCE)["id"] != release["id"] or version(latest(DEST)["tag_name"]) >= version(tag):
        raise ValueError("Latest changed during upload")
    print(gh("release", "edit", tag, *args, "--draft=false", "--latest"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--publish", action="store_true")
    parser.add_argument("--assets", type=Path, help="Verify an existing copy of the upstream assets")
    args = parser.parse_args()
    release = latest(SOURCE)
    tag = release["tag_name"]
    if version(tag) <= version(latest(DEST)["tag_name"]):
        print("Already current")
        return
    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp)
        if args.assets:
            shutil.copytree(args.assets, directory, dirs_exist_ok=True)
        else:
            gh("release", "download", tag, "--repo", SOURCE, "--dir", tmp)
        pub = json.loads((ROOT / "mygo.json").read_text())["updates"]["publicKey"]
        prepare(directory, release, Ed25519PublicKey.from_public_bytes(base64.b64decode(pub)))
        verify_android(directory, tag[1:])
        print(f"Verified {tag} for {DEST}")
        if args.publish:
            publish(directory, release)


if __name__ == "__main__":
    main()
