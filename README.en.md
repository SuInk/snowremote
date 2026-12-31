<div align="center">

# SnowRemote

[简体中文](./README.md) · **English**

**Keep code running on your computer. Pick it up on your phone.**

SnowRemote gives you a remote desktop, individual app windows, and persistent terminals.<br />
When Claude Code or Codex pauses for approval, open the same session on your phone.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/anyremote-releases?color=159f6c)](https://github.com/SuInk/anyremote-releases/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[Website](https://snowremote.com/en/) · [Download](https://github.com/SuInk/anyremote-releases/releases/latest) · [Self-hosting](./docs/device-groups.md#部署) · [Build guide](./docs/build.md) · [Changelog](./CHANGELOG.md)

</div>

<p align="center">
  <img src="./website/public/img/phone-desktop.webp" width="30%" alt="A remote desktop fitted to a phone screen" />
  <img src="./website/public/img/phone-switcher.webp" width="30%" alt="Switching between remote windows and apps" />
  <img src="./website/public/img/phone-terminal.webp" width="30%" alt="A Claude Code terminal session on a phone" />
</p>

> [!IMPORTANT]
> **Upgrading from the account-based release?** Update in place. Keep both devices signed in and preserve their app data. Eligible devices migrate to the same group. Existing pairings and verifiable approvals carry over. Keep another way to reach unattended machines until you have tested a reboot. [Migration details](./docs/device-groups.md#旧版设备)

## Connect in three steps

These instructions cover the device group version in this source tree. Check the [release notes](https://github.com/SuInk/anyremote-releases/releases/latest) for the features available in the latest download.

1. **Install on both devices.** Open SnowRemote on your computer and phone. The desktop app includes the host. On a Mac, grant Screen Recording and Accessibility permissions under System Settings → Privacy & Security.
2. **Find your computer.** Sign in to see devices on your account, or pair by code without signing in. On the same Wi-Fi network, select it from the Computers list. For access away from home, generate a six-digit pairing code on the computer, enter it on the phone, then confirm on the computer. No SnowRemote account is required.
3. **Approve the first connection.** Compare the connection codes on both screens. If they match, click Allow on the computer. Open a desktop, choose a window, or start a terminal.

> [!TIP]
> A pairing code adds a device to a group. A connection code confirms who can control the computer. On a headless host, use `snowremoted pair` to join the group and `snowremoted allow <code>` to approve the first connection.

## What you can do

| Task | How it works |
| --- | --- |
| Check a long-running job | Reopen the same SnowRemote terminal. Read output, type a command, or dictate a reply. The job keeps running on the host during a brief network outage. |
| Focus on one app | On supported hosts, open just the editor window. Switch to the full desktop or fit it to a portrait phone screen. |
| Preview a local web app | Forward the development server's port to your phone and open the preview in its browser. |
| Work across two computers | Display two hosts in split view. Tap a pane to send input to that computer. |
| Share a file | Transfer files, images, and text between devices or paste into a remote window. |
| Connect an AI tool | Select specific computers and SSH servers under Settings → MCP. Connected tools can read terminal history and run commands. [MCP permissions](./docs/terminal-mcp.md) |

## Platforms

| Platform | Role | Distribution |
| --- | --- | --- |
| macOS | Client and host | Apple Silicon and Intel, `.dmg` |
| Windows | Client and host | x64 and ARM64, installer or [standalone host](./docs/windows-host.md) |
| Linux | Client and host | x64 and ARM64, `.deb`, `.rpm`, or [standalone host](./docs/linux-host.md). Graphical control requires X11 or Xvfb. |
| iPhone and iPad | Client, iOS or iPadOS 18+ | [Download](https://snowremote.com/download/ios) · [SwiftUI source](./ios/) |
| Android | Client, Android 8+ | [APK](https://snowremote.com/download/android) · [Compose source](./android/) |

## Remote and unattended access

**How does it connect?** SnowRemote prefers a direct route. Devices in the same group can use a relay when the computer is unreachable directly. Tailscale and WireGuard are also supported. Manual connections default to TCP `24946`. Include `:7890` for hosts still using the older port. LAN discovery uses UDP `7891`.

**What happens after a network drop?** The desktop client retries automatically. Mobile clients resume retries in the foreground. A terminal can reconnect while its host and process are still running. Rebooting the computer ends those processes.

**What happens after a reboot?** In-place upgrades preserve existing startup preferences. Desktop login items and the Windows logon task run after the user signs in. Linux hosts keep their existing systemd configuration. Test this on a machine you can reach locally before upgrading unattended hosts.

**Who can control the computer?** Membership in a device group alone grants no control. SnowRemote verifies device keys and encrypts the control connection between endpoints. The relay can see device and connection metadata. Remove lost devices promptly and review separately configured PINs and VPN access. [Protocol notes](./docs/crypto-review.md)

## Build from source

The desktop app uses Go and [MyGo](https://github.com/egoist/mygo). iOS and Android share the [Go connection layer](./mobilecore/). Run these commands from the project root to build the desktop app and standalone host.

```sh
go mod download
make build
./bin/snowremote
```

[Build guide](./docs/build.md) · [Contributing](./CONTRIBUTING.md) · [Report a security issue privately](./SECURITY.md)

## Documentation

The detailed guides are in Chinese.

- [Device groups, migration, and self-hosting](./docs/device-groups.md)
- [Tailscale, split view, MCP, and Skydive](./docs/usage.md)
- [Remote terminal access over MCP](./docs/terminal-mcp.md)
- [Support service and legacy migration](./cmd/anyremote-account/README.md)

## License

SnowRemote uses the [Limited Redistribution License (SuInk)](./LICENSE). It allows personal noncommercial use, modification, and self-hosting, with restrictions on publishing modified versions. Section 5 (NO CLAUDE) excludes Anthropic and related parties from the license. Other users may still use Claude or Claude Code for permitted purposes. See the [third-party notices](./THIRD_PARTY_NOTICES.md) for component licenses.
