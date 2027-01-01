<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · **English** · [日本語](./README.ja.md)

**Keep code running on your computer. Pick it up on your phone.**

SnowRemote is a cross-platform remote desktop and terminal app. Focus on a single app window, switch to the full desktop, or return to the terminal you just left.<br />
When Claude Code or Codex pauses for approval, pick up the same session on your phone.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Website](https://snowremote.com/en/) · [Download & Install](#download--install) · [Releases](https://github.com/SuInk/snowremote/releases/latest) · [Build Guide](./docs/build.md) · [Changelog](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Desktop client showing a Mac Studio screen preview, system stats and running terminals" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Reviewing Claude Code test results and dictating a reply on a phone" /></a>
</p>

> [!IMPORTANT]
> **Upgrading from AnyRemote?** Keep your existing app data and install directly over the old version—do not sign out, uninstall, or clear config first. Existing device trust and settings migrate automatically; **once the upgrade is complete and verified, remember to uninstall the old AnyRemote app**.

## Download & Install

Install SnowRemote on both the host computer and your controller (phone or another computer). All links below download the latest stable release directly from [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest):

| Platform | Download | Requirements & Notes |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+; signed and notarized, drag to `Applications` |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11; run the installer and allow firewall access on first launch |
| **Linux** | Ubuntu / Debian (`.deb`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-x86_64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-aarch64.rpm) | X11 or Wayland (GNOME, KDE, etc.) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64); signed release APK with in-place upgrades |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+; IPA requires sideload signing |

<sub>Desktop builds bundle both controller and host with built-in auto-updates. SHA-256 checksums for all installers are published in [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json).</sub>

- **macOS permissions**: To control a Mac remotely, enable **Screen Recording** and **Accessibility** in *System Settings → Privacy & Security* when prompted on first launch.
- **Linux setup & desktop sessions**: Install the downloaded package via your package manager (`sudo apt install ./snowremote-linux-*.deb` or `sudo dnf install ./snowremote-linux-*.rpm`). Supports X11; on Wayland, start the host inside a logged-in desktop session—GNOME and KDE Plasma share screens via the desktop portal, while Sway requires `grim` and `wtype`. See [Wayland requirements and coverage](./docs/wayland.md#english).
- **iOS sideloading**: When not using TestFlight, download the [IPA package](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) and sign it with [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/), or [Sideloadly](https://sideloadly.io/).

## Connect in Three Minutes

**1. [Install on both devices](#download--install)** — Open SnowRemote on the computer you want to control and on your phone. The desktop app already includes the host service. On macOS, grant **Screen Recording** and **Accessibility** in *System Settings → Privacy & Security*.

**2. Find & authorize your computer**

- **On the same Wi-Fi**: Open the **Computers** tab on your phone and tap the discovered computer. Verify that the 6-digit confirmation code matches on both screens, then click **Allow** on the computer. Your device is remembered for future connections.
- **Zero-prompt across devices / remote networks**: Optionally sign in to a SnowRemote account (devices on the same account trust each other automatically). For cross-network direct connections, use built-in **Tailscale** or **WireGuard** (direct connections, no official relay).

> [!TIP]
> See [Advanced Usage](./docs/usage.md) for Tailscale, split view, and MCP tips.

## What You Can Do

| Scenario | How it works |
| --- | --- |
| A long-running task is still going after you step away | Open the same persistent SnowRemote terminal on your phone to check output, type commands, or reply by voice. Brief network drops keep the process alive. |
| Only need your editor | Pick a single app window on supported hosts, or switch back to the full desktop—fitted cleanly to a portrait phone screen. |
| Control a computer with a Mac trackpad | Scroll with two fingers or pinch to zoom the remote app using its keyboard shortcuts. Click the remote view to use macOS “Swipe between pages” for back and forward. In VNC/RDP, pinch to enlarge the view up to 2×, then slide two fingers to pan. |
| Control Windows from Android | Slide two fingers to scroll even when zoomed in. Turn on the privacy screen from More and press `Ctrl+Shift+F11` on the PC to dismiss it. Choose Mic to share live audio with Windows apps using VB-CABLE. |
| Just changed a web page and want to test on mobile | Forward your computer's local dev port to your phone and open it in the mobile browser. |
| Working across two computers | Put two computers in split view, tap either side to type, and keep sessions alive when switching. |
| Send a screenshot or file to a remote app | Use Share to send images, files, or text, or paste straight into the remote window. |
| Let AI tools use remote terminals | Pick specific computers and SSH hosts in *Settings → MCP* so connected tools can inspect terminal history and run commands. [Permissions guide](./docs/terminal-mcp.md) |

## Supported Platforms

| Platform | Role | Install |
| --- | --- | --- |
| macOS | Controller & Host | Apple Silicon / Intel `.dmg` |
| Windows | Controller & Host | x64 / ARM64 `setup.exe` |
| Linux | Controller & Host | x64 / ARM64 `.deb`, `.rpm` (X11 or compatible Wayland for GUI capture) |
| iPhone / iPad | Controller | [TestFlight](https://snowremote.com/download/ios) · [SwiftUI source](./ios/) |
| Android | Controller | [APK](https://snowremote.com/download/android) · [Compose source](./android/) |

## Connectivity & Unattended Access

**Connecting away from home**: SnowRemote prefers direct LAN routes when available, and uses built-in **Tailscale** or **WireGuard** for cross-network direct connections. Manual connections default to TCP `24946`; LAN discovery uses mDNS (`_snowremote._tcp`) and UDP `24947` (compatible with legacy `7891`).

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
