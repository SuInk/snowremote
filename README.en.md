<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · **English** · [日本語](./README.ja.md)

**Keep code running on your computer. Pick it up on your phone.**

SnowRemote is a cross-platform remote desktop and terminal app. Focus on a single app window, switch to the full desktop, or return to the terminal you just left.<br />
When Claude Code or Codex pauses for approval, pick up the same session on your phone.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/anyremote-releases?color=159f6c)](https://github.com/SuInk/anyremote-releases/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Website](https://snowremote.com/en/) · [Download & Install](#download--install) · [Releases](https://github.com/SuInk/anyremote-releases/releases/latest) · [Build Guide](./docs/build.md) · [Changelog](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <img src="https://snowremote.com/img/phone-desktop.webp" width="30%" alt="A remote desktop fitted to a phone screen" />
  <img src="https://snowremote.com/img/phone-switcher.webp" width="30%" alt="Switching between remote windows and apps" />
  <img src="https://snowremote.com/img/phone-terminal.webp" width="30%" alt="A Claude Code terminal session on a phone" />
</p>

> [!IMPORTANT]
> **Upgrading from AnyRemote?** Keep your existing app data and install directly over the old version—do not sign out, uninstall, or clear config first. Existing device trust and settings migrate automatically.

## Connect in Three Minutes

**1. [Install on both devices](#download--install)** — Open SnowRemote on the computer you want to control and on your phone. The desktop app already includes the host service. On macOS, grant **Screen Recording** and **Accessibility** in *System Settings → Privacy & Security*.

**2. Find & authorize your computer**

- **On the same Wi-Fi**: Open the **Computers** tab on your phone and tap the discovered computer. Verify that the 6-digit confirmation code matches on both screens, then click **Allow** on the computer. Your device is remembered for future connections.
- **Zero-prompt across devices / remote networks**: Optionally sign in to a SnowRemote account (devices on the same account trust each other automatically). For cross-network direct connections, use built-in **Tailscale** or **WireGuard** (direct connections, no official relay).

> [!TIP]
> On headless servers, run `snowremoted allow <code>` to approve a new device. See [Advanced Usage](./docs/usage.md) for Tailscale, split view, and MCP tips.

## What You Can Do

| Scenario | How it works |
| --- | --- |
| A long-running task is still going after you step away | Open the same persistent SnowRemote terminal on your phone to check output, type commands, or reply by voice. Brief network drops keep the process alive. |
| Only need your editor | Pick a single app window on supported hosts, or switch back to the full desktop—fitted cleanly to a portrait phone screen. |
| Control Windows from Android | Slide two fingers to scroll even when zoomed in. Turn on the privacy screen from More and press `Ctrl+Shift+F11` on the PC to dismiss it. Choose Mic to share live audio with Windows apps using VB-CABLE. |
| Just changed a web page and want to test on mobile | Forward your computer's local dev port to your phone and open it in the mobile browser. |
| Working across two computers | Put two computers in split view, tap either side to type, and keep sessions alive when switching. |
| Send a screenshot or file to a remote app | Use Share to send images, files, or text, or paste straight into the remote window. |
| Let AI tools use remote terminals | Pick specific computers and SSH hosts in *Settings → MCP* so connected tools can inspect terminal history and run commands. [Permissions guide](./docs/terminal-mcp.md) |

## Download & Install

Install SnowRemote on both the **host computer** and your **phone / controller computer** (the desktop app bundles both client and host with background incremental auto-updates; all links below point to the latest official release):

| Platform | Direct Download (Latest) | Requirements & Notes |
| --- | --- | --- |
| **macOS** | [**Apple Silicon (`.dmg`)**](https://snowremote.com/download/mac) · [**Intel (`.dmg`)**](https://snowremote.com/download/mac-intel) | macOS 13.0+; drag to `Applications` |
| **Windows** | [**x64 (`setup.exe`)**](https://snowremote.com/download/windows-x64) · [**ARM64 (`setup.exe`)**](https://snowremote.com/download/windows-arm64) | Windows 10 / 11; double-click installer with autostart and firewall prompt |
| **Linux Desktop** | [**x64 `.deb`**](https://snowremote.com/download/linux-amd64) · [**ARM64 `.deb`**](https://snowremote.com/download/linux-arm64) · [**x64 `.rpm`**](https://snowremote.com/download/linux-amd64-rpm) · [**ARM64 `.rpm`**](https://snowremote.com/download/linux-arm64-rpm) | Ubuntu / Debian / Fedora, etc. (X11 session required for screen & input capture) |
| **Android** | [**Signed `.apk`**](https://snowremote.com/download/android) | Android 8.0+; supports in-place upgrades when package ID & signature match |
| **iPhone / iPad** | [**TestFlight**](https://snowremote.com/download/ios) · [Sideload `.ipa`](https://snowremote.com/download/ios-ipa) | iOS / iPadOS 18.0+; see sideload notes below |

> [!TIP]
> All past releases, portable archives, and `SHA256SUMS` checksums are available on [GitHub Releases](https://github.com/SuInk/anyremote-releases/releases/latest).

### Platform Notes

- **macOS (host setup)**: After dragging to `Applications`, enable **Screen Recording** and **Accessibility** in *System Settings › Privacy & Security* so the Mac can stream its screen and accept remote input.
  - One-line CLI install to `/Applications`:
    ```sh
    curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
    ```
- **Windows**: Run `setup.exe` (allow firewall access on first launch), or install silently from PowerShell:
  ```powershell
  irm https://dl.0oq.net/anyremote/latest/install.ps1 | iex
  ```
- **Linux Desktop**:
  ```sh
  # Debian / Ubuntu
  sudo apt install ./snowremote_*_amd64.deb      # ARM64: ./snowremote_*_arm64.deb

  # Fedora / RHEL / openSUSE
  sudo dnf install ./snowremote-*.x86_64.rpm     # ARM64: ./snowremote-*.aarch64.rpm

  # Or rootless install to ~/.local/snowremote.app
  curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
  ```
  *Note: Remote screen and input capture on Linux currently require an **X11 (Xorg)** session. Persistent terminals and file transfer work on Wayland as well.*
- **iPhone / iPad (`.ipa` sideload)**: Download the [`.ipa`](https://snowremote.com/download/ios-ipa) and install with [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/), or [Sideloadly](https://sideloadly.io/) using a free Apple ID; or plug your iPhone into a Mac with Xcode and run `make install-iphone` from the repo root.

### Headless Server Host (`snowremoted`)

For Linux or Windows servers without a desktop UI, install the lightweight `snowremoted` daemon (verifies `SHA-256` and registers a user-level autostart service automatically):

**Linux Server (`x86_64` / `arm64`, systemd user service)**

```sh
# 1. Download and start the systemd user service
curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh

# 2. Keep the service running after SSH logout and across reboots (recommended)
sudo loginctl enable-linger "$USER"

# 3. Check status and built-in Tailscale login link
journalctl --user -u snowremoted -n 30 -f
```

- **Approve first phone connection**: Run `snowremoted allow <code>` in the server terminal with the 6-digit code shown on your phone.
- **Optional virtual display / uninstall**: Install `xvfb` and pass `--xvfb` (`curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh -s -- --xvfb`) to run X11 GUI apps; uninstall with `--uninstall`.

**Windows Server / Unattended Host (PowerShell, `x64` / `ARM64`)**

```powershell
# Download and register a logon scheduled task (admin PowerShell also opens the firewall port)
irm https://dl.0oq.net/anyremote/latest/install-windows-host.ps1 | iex
```

## Supported Platforms

| Platform | Role | Install |
| --- | --- | --- |
| macOS | Controller & Host | Apple Silicon / Intel `.dmg` |
| Windows | Controller & Host | x64 / ARM64 `setup.exe` or `snowremoted` |
| Linux | Controller & Host | x64 / ARM64 `.deb`, `.rpm`, or `snowremoted` (X11 or Xvfb for GUI) |
| iPhone / iPad | Controller | [TestFlight](https://snowremote.com/download/ios) · [SwiftUI source](./ios/) |
| Android | Controller | [APK](https://snowremote.com/download/android) · [Compose source](./android/) |

## Connectivity & Unattended Access

**Connecting away from home**: SnowRemote prefers direct LAN routes when available, and uses built-in **Tailscale** or **WireGuard** for cross-network direct connections. Manual connections default to TCP `24946`; LAN discovery uses UDP `7891`.

**Network drops**: Desktop clients reconnect automatically, and mobile apps resume as soon as they return to the foreground. As long as the host daemon and terminal processes stay alive, you return to the exact same session.

**Reboots**: In-place upgrades preserve your autostart configuration. Desktop apps and Windows logon tasks start when the user signs in; Linux hosts keep their systemd user service. Keep a fallback access path before upgrading unattended machines.

**Security & access control**: Devices authenticate with per-device keys over end-to-end encrypted **mTLS 1.3**. Same-account devices trust each other automatically, while new LAN devices require explicit confirmation on the computer. If a device is lost, remove it promptly from **Device Connections**.

## Development

The desktop app is built with Go and [MyGo](https://github.com/egoist/mygo). iOS and Android share the [Go mobile core](./mobilecore/). Build the desktop client and standalone host from the repository root:

```sh
go mod download
make build
./bin/snowremote
```

[Build Guide](./docs/build.md) · [Contributing](./CONTRIBUTING.en.md) · [Support](https://snowremote.com/support#en)

## Documentation

| Doc | Topics |
| --- | --- |
| [Build Guide](./docs/build.md) | Building macOS, Windows, Linux, iOS, and Android packages |
| [Advanced Usage](./docs/usage.md) | Tailscale, split view, MCP, and Skydive |
| [Remote Terminal MCP](./docs/terminal-mcp.md) | Scoped computer/SSH access, examples, and revocation |
| [Live Microphone](./docs/live-microphone.md) | Cross-device audio input and permissions |

## License

SnowRemote's own source code is licensed under the [Limited Redistribution License (SuInk)](./LICENSE). Non-commercial personal use, modification, and self-deployment are permitted; public redistribution of modified builds is prohibited. Section 5 (NO CLAUDE) excludes Anthropic and its affiliates; ordinary users may still use Claude or Claude Code for permitted purposes.

[Third-Party Notices](./THIRD_PARTY_NOTICES.md)
