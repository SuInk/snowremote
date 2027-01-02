<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · **English** · [日本語](./README.ja.md) · [한국어](./README.ko.md) · [Français](./README.fr.md) · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**Your computer and AI, right in your pocket.**

Your desktop reshapes to fit your phone—no pinch-zooming. Jump into single windows, persistent terminals, Claude Code, and Codex from anywhere.<br />
Built-in voice input for 20+ AI tools, pinned approval alerts, and agentless SSH / VNC / RDP server access.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Website](https://snowremote.com/en/) · [Quick Start](#quick-start) · [Releases](https://github.com/SuInk/snowremote/releases/latest) · [Build Guide](./docs/build.md) · [Changelog](https://snowremote.com/en/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Desktop client showing a Mac Studio screen preview, system stats and running terminals" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Reviewing Claude Code test results and dictating a reply on a phone" /></a>
</p>

## Quick Start

### 1. Download & Install

Install SnowRemote on both the host computer and your controller (phone or another computer). All links below download the latest stable release directly from [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest):

| Platform | Download | Requirements & Notes |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+; signed and notarized, drag to `Applications` |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11; run the installer and allow firewall access on first launch |
| **Windows 7 (Compat)** | [64-bit](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32-bit](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Windows 7 compatibility installer; 32-bit omits the built-in terminal and frames may lag |
| **Linux** | Ubuntu / Debian (`.deb`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`): [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 or Wayland (GNOME, KDE, etc.) |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+ (ARM64); signed release APK with in-place upgrades |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+; IPA requires sideload signing |

<sub>Desktop builds bundle both controller and host with built-in auto-updates; phones and tablets act as controllers. SHA-256 checksums for all installers are published in [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json).</sub>

- **macOS permissions**: To control a Mac remotely, enable **Screen Recording** and **Accessibility** in *System Settings → Privacy & Security* when prompted on first launch.
- **Linux setup & desktop sessions**: Install the downloaded package via your package manager (`sudo apt install ./snowremote-linux-*.deb` or `sudo dnf install ./snowremote-linux-*.rpm`). Supports X11; on Wayland, start the host inside a logged-in desktop session—GNOME and KDE Plasma share screens via the desktop portal, while Sway requires `grim` and `wtype`. See [Wayland requirements and coverage](./docs/wayland.md#english).
- **iOS sideloading**: When not using TestFlight, download the [IPA package](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) and sign it with [AltStore](https://altstore.io/), [SideStore](https://sidestore.io/), or [Sideloadly](https://sideloadly.io/).

### 2. Find & Authorize Your Computer

- **On the same Wi-Fi**: Open the **Computers** tab on your phone and tap the discovered computer. Verify that the 6-digit confirmation code matches on both screens, then click **Allow** on the computer. Your device is remembered for future connections.
- **Zero-prompt across devices / remote networks**: Optionally sign in to a SnowRemote account (devices on the same account trust each other automatically) or link with a pairing code. For cross-network direct connections, use built-in **Tailscale** (multi-account & Headscale supported) or **WireGuard** (direct connections, no official relay).

> [!TIP]
> See [Advanced Usage](./docs/usage.md) for Tailscale, split view, and MCP tips.

## What You Can Do

| Scenario | How it works |
| --- | --- |
| Fit your desktop to your phone—no pinch-zooming | Dynamically reshapes your remote desktop to match your phone or iPad (even on headless Macs via virtual displays) and restores on exit; tapping a text field brings up the mobile keyboard automatically. |
| Keep coding tasks & AI agents moving away from your desk | Host terminals persist with a 1 MiB ring buffer across disconnects; dictate directly to 20+ AI apps (Claude, Codex, Cursor, etc.) with “Awaiting Approval / Working” sessions pinned on top. |
| Focus on a single window or split across two computers | Stream one app window cleanly, switch to the full desktop anytime, or place two computers side by side in split view and tap either pane to type. |
| Natural Mac trackpad & Android-to-Windows gestures | Two-finger scroll, pinch-to-zoom, and page-swipe gestures on Mac trackpads; privacy black curtain on Windows (`Ctrl+Shift+F11` to dismiss) and [live phone-as-microphone](./docs/live-microphone.md). |
| Play PC games from your phone | Mobile game camera mode, virtual joysticks, custom floating keys, and preset layouts for touch play. |
| Manage servers without installing SnowRemote | Connect directly over **SSH** (with live Linux CPU/RAM/disk/net stats), **VNC**, and **RDP** using just an address and credentials. |
| Preview localhost web apps & transfer files instantly | Forward remote `localhost:3000` or `5173` over the encrypted channel to your mobile browser; share photos, files, and clipboard both ways in one tap (with resumable image transfers). |
| Let local AI tools use remote terminals safely | Grant scoped access to specific computers and SSH hosts in *Settings → MCP* so local agents can inspect terminal history and run commands. [Permissions guide](./docs/terminal-mcp.md) |

## Connectivity & Unattended Access

**Connecting away from home**: SnowRemote prefers direct LAN routes when available, and uses built-in **Tailscale** or **WireGuard** for cross-network direct connections. Manual connections default to TCP `24946`; LAN discovery uses mDNS (`_snowremote._tcp`) and UDP `24947` (compatible with legacy `7891`).

**Network drops & lock screens**: Desktop clients reconnect automatically, and mobile apps resume as soon as they return to the foreground. As long as the host service and terminal processes stay alive, you return to the exact same session—and locked hosts can be unlocked inline with your login password.

**Reboots**: In-place upgrades preserve your autostart configuration. Desktop apps and Windows logon tasks start when the user signs in; Linux hosts keep their systemd user service. Keep a fallback access path before upgrading unattended machines.

**Security & access control**: Devices authenticate with per-device keys over end-to-end encrypted **X25519 + ML-KEM-768 / mTLS 1.3**. Same-account devices trust each other automatically, while new LAN devices require explicit confirmation on the computer. If a device is lost, remove it promptly from **Device Connections**.

**Upgrading from AnyRemote?** Keep your existing app data and install directly over the old version—do not sign out, uninstall, or clear config first. Existing device trust and settings migrate automatically; once the upgrade is complete and verified, remember to uninstall the old AnyRemote app.

## Development

The desktop app is built with Go and [MyGo](https://github.com/egoist/mygo); iOS ([SwiftUI](./ios/)) and Android ([Compose](./android/)) share the [Go mobile core](./mobilecore/). Build and run the desktop app from the repository root:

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
| [Wayland Remote Control](./docs/wayland.md#english) | Wayland requirements and setup for GNOME, KDE Plasma, and Sway |

## License

SnowRemote's own source code is licensed under the [Limited Redistribution License (SuInk)](./LICENSE). Non-commercial personal use, modification, and self-deployment are permitted; public redistribution of modified builds is prohibited. Section 5 (NO CLAUDE) excludes Anthropic and its affiliates; ordinary users may still use Claude or Claude Code for permitted purposes.

[Third-Party Notices](./THIRD_PARTY_NOTICES.md)
