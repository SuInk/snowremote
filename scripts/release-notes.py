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


def main():
    repo = os.environ["GITHUB_REPOSITORY"]
    tag = os.environ.get("RELEASE_TAG") or os.environ["GITHUB_REF_NAME"]
    sha = os.environ["GITHUB_SHA"]
    is_canary = os.environ.get("IS_CANARY") == "true" or "-canary." in tag
    url = f"https://github.com/{repo}"
    if is_canary:
        print("> **Canary 预览版**：`main` 每次合并自动构建，未经人工验证；正式版请下载带 `Latest` 标记的版本。\n")
    print(Path(".github/release-notes.md").read_text(encoding="utf-8").rstrip())

    # Use GitHub's choice of base, but include direct pushes as well as PRs.
    notes = api(f"repos/{repo}/releases/generate-notes",
                "-f", f"tag_name={tag}", "-f", f"target_commitish={sha}")
    base = re.search(re.escape(url) + r"/compare/(v\d+\.\d+\.\d+)\.\.\."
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
    print(f"\n[完整对比 {previous}…{tag}]({url}/compare/{previous}...{tag})")


if __name__ == "__main__":
    main()
