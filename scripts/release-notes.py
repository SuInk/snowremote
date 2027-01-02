"""Append all non-merge commits since the preceding release to the download guide."""
import json
import os
from pathlib import Path
import re
import subprocess


def api(path, *args):
    return json.loads(subprocess.check_output(["gh", "api", path, *args]))


def summary(body, title):
    # Skip repeated subjects, bullet lists and Git trailers.
    for paragraph in re.split(r"\n\s*\n", body.strip()):
        lines = [line.strip() for line in paragraph.splitlines()
                 if not re.match(r"^\s*(?:[-*+] |\d+[.)] |[\w-]+-by:|Claude-Session:)", line, re.I)]
        text = " ".join(lines).strip()
        if text and title not in text:
            return text[:64] + ("…" if len(text) > 64 else "")
    return ""


def entry(commit, url):
    subject, _, body = commit["commit"]["message"].partition("\n")
    sha = commit["sha"]
    pr = re.search(r" \(#(\d+)\)$", subject)
    title = subject[:pr.start()] if pr else subject
    link = (f"[#{pr[1]}]({url}/pull/{pr[1]})" if pr
            else f"[{sha[:7]}]({url}/commit/{sha})")
    login = (commit.get("author") or {}).get("login")
    author = "@" + login if login else commit["commit"]["author"]["name"]
    detail = summary(body, title)
    return f"* {title} —— {author} {link}" + (f"\n  {detail}" if detail else "")


def download_table(url, tag, ver, is_canary):
    dl = f"{url}/releases/download/{tag}"
    mac_note = "（临时签名，供预览）" if is_canary else "（Apple Developer ID 签名并公证）"
    return "\n".join([
        f"**手动下载 {tag}**",
        "",
        "| 平台 | 下载 |",
        "| --- | --- |",
        f"| macOS | [Apple 芯片]({dl}/snowremote-macos-arm64-{ver}.dmg) · [Intel]({dl}/snowremote-macos-amd64-{ver}.dmg){mac_note} |",
        f"| Windows | [x64]({dl}/snowremote-windows-amd64-{ver}.exe) · [ARM64]({dl}/snowremote-windows-arm64-{ver}.exe) |",
        f"| Windows 7 SP1 安装测试版 | [32 位]({dl}/snowremote-windows-win7-386-{ver}.exe) · [64 位]({dl}/snowremote-windows-win7-amd64-{ver}.exe) |",
        f"| Linux | DEB：[x64]({dl}/snowremote-linux-amd64-{ver}.deb) · [ARM64]({dl}/snowremote-linux-arm64-{ver}.deb) / RPM：[x64]({dl}/snowremote-linux-amd64-{ver}.rpm) · [ARM64]({dl}/snowremote-linux-arm64-{ver}.rpm) |",
        f"| Android | [APK]({dl}/snowremote-android-debug-{ver}.apk) |",
        f"| iPhone / iPad | [TestFlight](https://snowremote.com/download/ios) · [IPA]({dl}/snowremote-ios-arm64-{ver}.ipa) |",
        "",
        f"下载地址和各安装包的 SHA-256 校验值见 [`latest.json`]({dl}/latest.json)。",
    ])


def main():
    repo = os.environ["GITHUB_REPOSITORY"]
    tag = os.environ.get("RELEASE_TAG") or os.environ["GITHUB_REF_NAME"]
    ver = os.environ.get("PACKAGE_VERSION") or tag.lstrip("v")
    sha = os.environ["GITHUB_SHA"]
    is_canary = os.environ.get("IS_CANARY") == "true" or "-canary." in tag
    url = f"https://github.com/{repo}"
    if is_canary:
        print("Canary 预览版：`main` 每次合并自动构建，供手动测试，不进入正式更新渠道。\n")
    print(Path(".github/release-notes.md").read_text(encoding="utf-8").rstrip())
    print()
    print(download_table(url, tag, ver, is_canary))

    # Use GitHub's choice of base, but include direct pushes as well as PRs.
    notes = api(f"repos/{repo}/releases/generate-notes",
                "-f", f"tag_name={tag}", "-f", f"target_commitish={sha}")
    base = re.search(re.escape(url) + r"/compare/([^/\s]+)\.\.\."
                     + re.escape(tag) + r"(?=\s|$)", notes["body"])
    if not base:
        return  # No previous version on the first release.
    previous = base[1]
    pages = api(f"repos/{repo}/compare/{previous}...{sha}", "--paginate", "--slurp")
    entries = [entry(c, url) for page in pages for c in page["commits"] if len(c["parents"]) < 2]
    if entries:
        print("\n## 更新内容\n")
        # Leave space for the guide and comparison link on large releases.
        remaining = 60000
        for item in entries:
            remaining -= len(item) + 1
            if remaining < 0:
                print("\n更多提交见下方完整对比。")
                break
            print(item)
    print(f"\n**完整对比**：{url}/compare/{previous}...{tag}")


if __name__ == "__main__":
    main()
