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
import zipfile

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

SOURCE = "SuInk/anyremote-releases"
DEST = "SuInk/snowremote"
STABLE_TAG = r"v(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}"
UPDATE_TAG = "desktop-updates"
ROOT = Path(__file__).resolve().parents[1]
PLATFORMS = ("darwin", "windows", "linux")
ARCHES = ("amd64", "arm64")


def version(tag):
    if not re.fullmatch(STABLE_TAG, tag):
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
        yield "darwin", arch, f"snowremote-{v}-{arch}.dmg", f"snowremote-macos-{arch}.dmg"
        yield "windows", arch, f"snowremote-setup-{v}-{arch}.exe", f"snowremote-windows-{arch}.exe"
        yield "linux", arch, f"snowremote_{v}_{arch}.deb", f"snowremote-linux-{arch}.deb"
        rpm = "x86_64" if arch == "amd64" else "aarch64"
        yield "linux", arch, f"snowremote-{v}-1.{rpm}.rpm", f"snowremote-linux-{arch}.rpm"
    yield "android", "arm64", "snowremote.apk", "snowremote-android-arm64.apk"
    yield "ios", "arm64", "snowremote.ipa", "snowremote-ios-arm64.ipa"


def win7_files(v):
    # Keep the two public 1.0.6 ZIPs on refresh. Subsequent builds use NSIS.
    ext = "zip" if v == "1.0.6" else "exe"
    return {f"snowremote-windows-win7-{arch}-{v}.{ext}": f"snowremote-windows-win7-{arch}.{ext}"
            for arch in ("386", "amd64")}


def win7_names(v):
    return set(win7_files(v).values())


def expected_assets(v):
    return {dst for _, _, _, dst in packages(v)} | {"latest.json"}


def needs_sync(source_tag, dest_release):
    cmp = version(source_tag)
    cur = version(dest_release["tag_name"])
    if cmp != cur:
        return cmp > cur
    names = {a["name"] for a in dest_release.get("assets") or []}
    v = source_tag[1:]
    return names - win7_names(v) != expected_assets(v)


def verify_assets(directory, assets):
    expected = {a["name"]: a["digest"] for a in assets}
    actual = {p.name: "sha256:" + digest(p) for p in directory.iterdir()}
    if not actual or expected != actual:
        raise ValueError("Release assets differ from GitHub digests")


ANDROID_CERT_SHA256 = "c9be0ccca28b2260da40f5cbdbcb32403ba784ed818fc0aac0ce4e67e0421774"


def android_build_tools(sdk_root):
    sdk = Path(sdk_root) / "build-tools"
    candidates = [
        p for p in sdk.iterdir()
        if p.is_dir() and (p / "apksigner").is_file() and ((p / "aapt2").is_file() or (p / "aapt").is_file())
    ]
    if not candidates:
        raise ValueError(f"No Android build-tools with apksigner and aapt2/aapt under {sdk}")
    return max(candidates, key=lambda p: (tuple(int(n) for n in re.findall(r"\d+", p.name)), p.name))


def check_apk_certs(certs, expected=None):
    if expected is None:
        expected = ANDROID_CERT_SHA256
    digests = []
    for line in certs.splitlines():
        if line.lstrip().lower().startswith("source stamp"):
            continue
        m = re.match(r"^.*?\bcertificate sha-256 digest:\s*([0-9a-f:]+)\s*$", line, re.I)
        if m:
            digests.append(m.group(1).replace(":", "").lower())
    if not digests or set(digests) != {expected.lower()}:
        raise ValueError(f"Unexpected Android signing certificate: {certs.strip()!r}")


def check_apk_badging(badging, v):
    package = next((line for line in badging.splitlines() if line.startswith("package:")), "")
    tokens = set(package.split())
    if "name='com.snowremote.app'" not in tokens or f"versionName='{v}'" not in tokens:
        raise ValueError(f"Unexpected Android package or version: {package!r}")


def verify_android(directory, v):
    tools = android_build_tools(os.environ["ANDROID_HOME"])
    apk = directory / "snowremote.apk"
    certs = subprocess.check_output([tools / "apksigner", "verify", "--print-certs", apk], text=True)
    check_apk_certs(certs)
    aapt = tools / ("aapt2" if (tools / "aapt2").is_file() else "aapt")
    badging = subprocess.check_output([aapt, "dump", "badging", apk], text=True)
    check_apk_badging(badging, v)
    with zipfile.ZipFile(apk) as zf:
        abis = {n.split("/")[1] for n in zf.namelist() if n.startswith("lib/") and "/" in n[4:]}
    if abis != {"arm64-v8a"}:
        raise ValueError(f"Unexpected Android native ABIs: {sorted(abis)!r}")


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
    preview_files = win7_files(v)
    previews = preview_files.keys() & files.keys()
    if previews and previews != preview_files.keys():
        raise ValueError("Incomplete Win7 preview pair")
    stable.mkdir()
    # The installer itself is never an update payload.
    for name in previews:
        os.link(directory / name, stable / preview_files[name])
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

    targets = {system: ARCHES for system in PLATFORMS}
    if previews and v != "1.0.6":
        targets["win7"] = ("386", "amd64")
    for system, arches in targets.items():
        for arch in arches:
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

    sources = {dst: src for _, _, src, dst in packages(v)}
    assets = []
    for dst in sorted(sources):
        src = sources[dst]
        os.link(directory / src, stable / dst)
        assets.append({"name": dst, "url": f"{download}/{dst}", "size": (stable / dst).stat().st_size,
                       "sha256": files[src]})
    rules = [{"os": system, "arch": arch, "asset": dst, "format": dst.rsplit(".", 1)[1],
              "sha256": files[src]} for system, arch, src, dst in packages(v)]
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


def prune_canaries(stable_tag):
    stable = version(stable_tag)
    releases = json.loads(gh("release", "list", "--repo", DEST, "--limit", "1000",
                             "--exclude-drafts", "--json", "tagName,isPrerelease"))
    for release in releases:
        tag = release["tagName"]
        match = re.fullmatch(rf"({STABLE_TAG})-canary\.(?:0|[1-9][0-9]*)", tag)
        if not release["isPrerelease"] or not match:
            continue
        if version(match[1]) <= stable:
            print(f"Removing {tag} superseded by {stable_tag}")
            gh("release", "delete", tag, "--repo", DEST, "--cleanup-tag", "--yes")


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


def verify_replaceable(raw_dir, v, assets):
    allowed = {}
    for _, _, src, dst in packages(v):
        h = "sha256:" + digest(raw_dir / src)
        allowed[src] = h
        allowed[dst] = h
    for name, public in win7_files(v).items():
        if (raw_dir / name).is_file():
            allowed[public] = allowed[name] = "sha256:" + digest(raw_dir / name)
    for a in assets:
        name = a["name"]
        if name == "latest.json":
            continue
        if allowed.get(name) != a.get("digest"):
            raise ValueError(f"Refusing to modify unexpected asset on published release: {name}")


def refresh_current(directory, release, dest):
    publish_updates(directory / "updates")
    stable = directory / "stable"
    tag = release["tag_name"]
    title = f"SnowRemote {tag}"
    if dest.get("draft") or dest.get("prerelease") or dest.get("tag_name") != tag or dest.get("name") != title:
        raise ValueError("Refusing to refresh a non-matching release")
    endpoint = f"repos/{DEST}/releases/{dest['id']}"
    current = json.loads(gh("api", endpoint))["assets"]
    # Preserve manually added, version-matched previews during a legacy refresh.
    extras = {a["name"]: a["digest"] for a in current
              if a["name"] in win7_names(tag[1:]) and not (stable / a["name"]).exists()}
    verify_replaceable(directory, tag[1:], [a for a in current if a["name"] not in extras])
    args = ["--repo", DEST]
    uploaded = {a["name"]: a["digest"] for a in current}
    binaries = [str(p) for p in sorted(stable.iterdir()) if p.name != "latest.json" and p.name not in uploaded]
    if binaries:
        gh("release", "upload", tag, *args, *binaries)
    after_bins = {a["name"]: a["digest"] for a in json.loads(gh("api", endpoint))["assets"]}
    for p in sorted(stable.iterdir()):
        if p.name != "latest.json" and after_bins.get(p.name) != "sha256:" + digest(p):
            raise ValueError(f"Failed to verify uploaded asset: {p.name}")
    gh("release", "upload", tag, *args, "--clobber", str(stable / "latest.json"))
    keep = {p.name for p in stable.iterdir()} | set(extras)
    for name in sorted(set(after_bins) - keep):
        gh("release", "delete-asset", tag, name, "--yes", *args)
    final = json.loads(gh("api", endpoint))["assets"]
    if {a["name"]: a["digest"] for a in final if a["name"] in extras} != extras:
        raise ValueError("Win7 previews changed during refresh")
    verify_assets(stable, [a for a in final if a["name"] not in extras])
    print(dest.get("html_url") or f"https://github.com/{DEST}/releases/tag/{tag}")


def release_notes(release, previous):
    """Render the public GitHub page separately from the in-app update notes."""
    tag = release["tag_name"]
    if version(previous) >= version(tag):
        raise ValueError("Expected an earlier stable release")
    repo = f"https://github.com/{DEST}"
    base = f"{repo}/releases/download/{tag}"
    files = {(os_name, arch, dst.rsplit(".", 1)[1]): dst
             for os_name, arch, _, dst in packages(tag[1:])}

    def link(label, system, arch, fmt):
        return f"[{label}]({base}/{files[system, arch, fmt]})"

    def pair(system, fmt):
        return " · ".join(link(label, system, arch, fmt)
                          for label, arch in (("x64", "amd64"), ("ARM64", "arm64")))

    win7 = ""
    if tag != "v1.0.6" and win7_files(tag[1:]).keys() <= {a["name"] for a in release.get("assets", [])}:
        links = " · ".join(f"[{bits} 位]({base}/snowremote-windows-win7-{arch}.exe)"
                           for bits, arch in ((32, "386"), (64, "amd64")))
        win7 = f"\n| Windows 7 SP1 安装测试版 | {links} | 点击安装，完成后自动打开。32 位需要 SSE2，不含内置终端。画面可能延迟。 |"

    path = ROOT / ".github" / "release-notes" / f"{tag}.md"
    if path.is_file():
        intro, _, changes = path.read_text(encoding="utf-8").strip().partition("\n\n")
        if not intro or intro.startswith("#") or not changes.startswith("## "):
            raise ValueError(f"Expected a summary and grouped changes in {path}")
    else:
        intro = f"SnowRemote {tag} 已发布，可从手机、平板或另一台电脑远控桌面。"
        changes = (release["body"] or "").strip()

    return f"""{intro}

## 安装与下载

[官网自动选择平台](https://snowremote.com/#download) · [本版 SHA-256 校验清单]({base}/latest.json)

电脑端可以控制其他设备，也可以接受远控。手机和平板用作控制端。以下安装包均对应 **{tag}**，TestFlight 的可用版本以 Apple 审核进度为准。

| 平台 | 下载 | 安装方式 |
| --- | --- | --- |
| macOS 13+ | {link("Apple Silicon", "darwin", "arm64", "dmg")} · {link("Intel", "darwin", "amd64", "dmg")} | 打开 DMG，将 SnowRemote 拖入「应用程序」。作为被控端时按提示允许屏幕录制和辅助功能。 |
| Windows 10 / 11 | {pair("windows", "exe")} | 双击安装程序。大多数 Intel 和 AMD 电脑选 x64。 |{win7}
| Ubuntu / Debian | {pair("linux", "deb")} | 下载 DEB 后用系统软件安装器打开。 |
| Fedora / RHEL | {pair("linux", "rpm")} | 下载 RPM 后用系统软件安装器打开。 |
| Android 8+ | {link("ARM64 APK", "android", "arm64", "apk")} | 下载正式签名 APK，在手机上打开安装。 |
| iPhone / iPad | [TestFlight](https://snowremote.com/download/ios) · {link("侧载 IPA", "ios", "arm64", "ipa")} | 推荐使用 TestFlight。侧载需要自行签名。 |

**首次连接**　手机和电脑连上同一 Wi-Fi，在手机的「电脑」页选择设备。核对两端的 6 位数字一致后，在电脑上点「允许」。

{changes}

## 升级指南

- **电脑端**　在应用内检查更新，或退出后使用上表中对应架构的安装包升级。Linux 请沿用原来的 DEB 或 RPM 格式。
- **Android**　已使用正式签名版的用户可以直接覆盖安装。测试包签名可能不同，请先确认安装来源。
- **iPhone / iPad**　在 TestFlight 中更新。侧载用户请用原来的签名方式重新签名安装。

[完整版本对比 {previous}...{tag}]({repo}/compare/{previous}...{tag})"""


def publish(directory, release):
    dest = latest(DEST)
    if version(release["tag_name"]) == version(dest["tag_name"]):
        refresh_current(directory, release, dest)
        return
    notes = release_notes(release, dest["tag_name"])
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
           "--title", title, "--notes", notes)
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
    parser.add_argument("--verify", action="store_true", help="Verify upstream latest even if already synced")
    parser.add_argument("--assets", type=Path, help="Verify an existing copy of the upstream assets")
    args = parser.parse_args()
    release = latest(SOURCE)
    tag = release["tag_name"]
    dest = latest(DEST)
    if not args.verify and not args.assets and not needs_sync(tag, dest):
        print("Already current")
        if args.publish and tag == dest["tag_name"]:
            prune_canaries(tag)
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
            if latest(DEST)["tag_name"] == tag:
                prune_canaries(tag)


if __name__ == "__main__":
    main()
