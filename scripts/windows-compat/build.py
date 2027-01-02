"""Build both Windows 7 installers without changing the installed SDK or module cache."""
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import tarfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
MYGO = "github.com/egoist/mygo"
TARGETS = {"386": 0x14c, "amd64": 0x8664}


def run(cwd, *args):
    subprocess.run(args, cwd=cwd, check=True)


def patched_copy(src, dest, patch):
    shutil.copytree(src, dest, symlinks=True)
    run(dest, "chmod", "-R", "u+w", ".")
    run(dest, "git", "apply", str(HERE / patch))


def check_pe(path, machine, subsystem):
    with path.open("rb") as f:
        f.seek(60)
        offset, = struct.unpack("<I", f.read(4))
        f.seek(offset)
        signature, actual = struct.unpack("<4sH", f.read(6))
        f.seek(offset + 24 + 48)
        major, minor = struct.unpack("<HH", f.read(4))
        f.seek(offset + 24 + 68)
        kind, = struct.unpack("<H", f.read(2))
    if signature != b"PE\0\0" or actual != machine or (major, minor) > (6, 1) or kind != subsystem:
        raise ValueError(f"Wrong architecture, minimum Windows version or subsystem: {path}")


def build(work):
    go = os.environ.get("GO", "go")
    env = json.loads(subprocess.check_output([go, "env", "-json", "GOROOT", "GOVERSION"], cwd=ROOT))
    module = json.loads(subprocess.check_output([go, "mod", "download", "-json", MYGO], cwd=ROOT))
    if env["GOVERSION"] != "go1.27.5" or module["Version"] != "v0.10.0":
        raise RuntimeError("Review Windows compatibility patches before changing Go or MyGo versions")

    sdk, backend, app = work / "go", work / "mygo", work / "app"
    patched_copy(env["GOROOT"], sdk, "go-1.27.5.patch")
    patched_copy(module["Dir"], backend, "mygo-386.patch")
    # libghostty-vt has no Win32 binary. Use MyGo's unsupported VT backend on 386.
    (backend / "plugins/terminal/mygo-plugin.json").write_text(json.dumps({"libraries": []}))
    os.environ.update(GOROOT=str(sdk), GOTOOLCHAIN="local", CGO_ENABLED="0", GOWORK="off",
                      PATH=str(sdk / "bin") + os.pathsep + os.environ["PATH"])
    os.environ.pop("MYGO_UPDATER_PRIVATE_KEY", None)
    tools = Path(subprocess.check_output(["go", "env", "GOTOOLDIR"], text=True).strip())
    if not tools.resolve().is_relative_to(sdk):
        raise RuntimeError("Refusing to replace a linker outside the temporary Go SDK")
    run(sdk / "src", "go", "build", "-o", tools / "link", "cmd/link")
    cli = work / "mygo-cli"
    run(backend, "go", "build", "-o", cli, "./cmd/mygo")

    # MyGo generates Windows resources and reads update settings in the project directory.
    app.mkdir()
    for name in ("cmd", "internal", "resources", "assets"):
        shutil.copytree(ROOT / name, app / name, ignore=shutil.ignore_patterns("*.syso"))
    for name in ("go.mod", "go.sum"):
        shutil.copyfile(ROOT / name, app / name)
    config = json.loads((ROOT / "mygo.json").read_text())
    stable = os.environ.get("WIN7_SIGNED_RELEASE") == "1"
    if stable and os.environ.get("GITHUB_ACTIONS"):
        raise RuntimeError("Test builds must not enable stable updates")
    if not stable:
        config.pop("updates", None)
    (app / "mygo.json").write_text(json.dumps(config))
    version = config["version"]
    tags = (ROOT / "scripts/go-build-tags.txt").read_text().strip()
    os.environ.update(GOFLAGS="-tags=" + tags + ",mygo_nowebview", GO386="sse2", GOAMD64="v1",
                      MYGO_LDFLAGS="-X anyremote/internal/uiapp.win7Build=" + ("stable" if stable else "test"))
    dest = ROOT / "dist/windows-compat"
    dest.mkdir(parents=True, exist_ok=True)
    for arch, machine in TARGETS.items():
        # The 386 calling convention must never reach the 64-bit Windows backend.
        replace = f"-replace={MYGO}=../mygo" if arch == "386" else f"-dropreplace={MYGO}"
        run(app, "go", "mod", "edit", replace)
        run(app, cli, "build", "-skip-installer", "-skip-notarize", "-platform", "windows/" + arch, "-o", "./dist")
        folder = app / "dist" / ("windows-" + arch)
        gui, host = folder / "SnowRemote.exe", folder / "snowremoted.exe"
        subprocess.run(["go", "build", "-trimpath", "-ldflags", f"-s -w -X main.version={version}",
                        "-o", host, "./cmd/snowremoted"], cwd=app, check=True,
                       env=dict(os.environ, GOOS="windows", GOARCH=arch))
        check_pe(gui, machine, 2)
        check_pe(host, machine, 3)
        for source, target in [(ROOT / "LICENSE", "LICENSE.txt"), (Path(env["GOROOT"]) / "LICENSE", "Go-LICENSE.txt"),
                               (Path(module["Dir"]) / "LICENSE", "MyGo-LICENSE.txt"), (HERE / "README.txt", "README.txt")]:
            shutil.copyfile(source, folder / target)
        name = f"snowremote-windows-win7-{arch}-{version}.exe"
        run(app, "makensis", "-V2", f"-DARCH={arch}", f"-DVERSION={version}",
            f"-DPAYLOAD={folder}", f"-DOUTPUT={work / name}", HERE / "setup.nsi")
        check_pe(work / name, 0x14c, 2)  # NSIS bootstrapper runs on both architectures.
        if stable:
            with tarfile.open(work / f"snowremote-{version}-win7-{arch}.tar.gz", "w:gz") as archive:
                for entry in sorted(folder.iterdir()):
                    archive.add(entry, arcname=entry.name)
    for pattern in ("*.exe", "*.tar.gz"):
        for artifact in work.glob(pattern):
            shutil.move(str(artifact), dest / artifact.name)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="snowremote-win-") as tmp:
        build(Path(tmp).resolve())
