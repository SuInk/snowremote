<div align="center">

# SnowRemote

[简体中文](./README.md) · **English**

Remote desktop and terminal access across platforms. See the whole desktop, focus on one window, or return to a running terminal.<br />
When Claude Code or Codex needs your input, reply from your phone.

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/anyremote-releases?color=159f6c)](https://snowremote.com/#download)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

**[Download from the official website](https://snowremote.com/#download)** · [Quick start](#connect-in-three-minutes) · [User guide in Chinese](./docs/usage.md) · [Build from source](#build-from-source)

</div>

<br />

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Desktop client showing a Mac Studio screen preview, system stats and running terminals" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="Reviewing Claude Code test results and dictating a reply on a phone" /></a>
</p>

## Connect in three minutes

### ① Install on both devices

**[Get the stable release from snowremote.com](https://snowremote.com/#download)** for the computer you want to control and for your phone or a second computer. The desktop app includes the host. **Sign-in is optional.** You can pair devices with a code.

| Platform | Download |
| --- | --- |
| macOS | [Apple Silicon](https://snowremote.com/download/mac) · [Intel](https://snowremote.com/download/mac-intel) |
| Windows | [x64](https://snowremote.com/download/windows-x64) · [ARM64](https://snowremote.com/download/windows-arm64) |
| Linux | DEB [x64](https://snowremote.com/download/linux-amd64) · [ARM64](https://snowremote.com/download/linux-arm64)　 RPM [x64](https://snowremote.com/download/linux-amd64-rpm) · [ARM64](https://snowremote.com/download/linux-arm64-rpm) |
| iPhone / iPad | [TestFlight](https://snowremote.com/download/ios) · [IPA for sideloading](https://snowremote.com/download/ios-ipa) |
| Android | [APK](https://snowremote.com/download/android) |

Open the desktop app and allow other devices to control the computer. On a Mac, grant Screen Recording and Accessibility permissions in System Settings → Privacy & Security.

### ② Find your computer

- **On the same Wi-Fi**, open Computers on your phone and select the computer. You can also tap + and choose Connect by IP or hostname. The default TCP port is `24946`.
- **For access away from home**, choose Link devices → Generate code on the computer. On your phone, tap Pair a device with a code and enter the six digits.
- **Signed in on both devices?** Verified computers on the same account appear in your device list. Direct connections depend on the computer’s access settings and network reachability.

> [!IMPORTANT]
> Pairing codes expire after five minutes and work once. A paired device can control the computer directly. Enter the code only on your own devices.

### ③ Open a desktop or terminal

If a connection code appears, compare the numbers on both screens. Click Allow on the computer only if they match. Open the desktop, select an application window, or resume an existing terminal session.

## What you can do from your phone

| When you need to… | Try this |
| --- | --- |
| Respond to Claude Code or Codex | Open the running terminal, read the output and type or dictate a reply. |
| Focus on your editor | Select the editor on a computer that supports single-window control. Switch back to the desktop for other apps. |
| Test a local website on a real phone | Use Port Forwarding to reach your development server from the phone’s browser. |
| Watch two computers at once | Open split view. Tap either side to send keyboard input to that computer. |
| Send a screenshot | Use Transfer for images, files and text, or paste into the remote window. |
| Let an AI tool use a remote terminal | On the desktop, open Settings → MCP and select only the computers and SSH servers the tool needs. |

Guides in Chinese cover [Tailscale and split view](./docs/usage.md), [using your phone as a microphone](./docs/live-microphone.md) and [terminal access through MCP](./docs/terminal-mcp.md).

## Build from source

[GitHub Actions](https://github.com/SuInk/snowremote/actions/workflows/package.yml) builds test packages for all five platforms when client code changes on `main`. Actions artifacts expire after seven days. [Releases](https://github.com/SuInk/snowremote/releases) include test builds and SHA-256 checksums for tagged versions. For everyday use, [download the stable release](https://snowremote.com/#download).

For automated downloads, read the `latest.json` release asset. Match `os`, `arch` and `format` in `releases[0].packages`, look up the matching file by name in `releases[0].assets`, then verify the package’s `sha256`.

Use the Go version specified in [go.mod](./go.mod). Run these commands from the repository root.

```sh
make build
./bin/snowremote
```

<details>
<summary>Client source directories, platform builds and tests</summary>

| Target | Source | Command |
| --- | --- | --- |
| Desktop executable | [Entry point](./cmd/snowremote) · [UI](./internal/uiapp) · [Local host](./internal/host) · [Platform integration](./internal/platform) | `make build` |
| macOS app with ad hoc signing | [Resources](./resources) | `make build-app` |
| iOS simulator with Xcode | [SwiftUI](./ios) | `make ios-sim` |
| Android debug APK with JDK 17, Android SDK and NDK | [Kotlin and Compose](./android) | `./scripts/build-android.sh build` |
| Go tests | [Shared mobile core](./mobilecore) and all other Go packages | `CGO_ENABLED=0 go test ./...` |

The native apps share a Go core built by the mobile scripts. This repository includes client code for [sign-in, announcements and feedback](./internal/account) and [device groups](./internal/devicegroup). Device coordination and relay features use external services. Their server implementations are outside this repository.

See the [build guide in Chinese](./docs/build.md) for packaging and setup instructions.

</details>

## Contributing

[Report a bug or suggest a feature](https://github.com/SuInk/snowremote/issues). For connection issues, include the OS and app versions on both devices, the connection method and steps to reproduce. Remove account details, addresses and pairing codes from logs and screenshots.

The [contributing guide](./CONTRIBUTING.en.md) covers setup, platform tests and pull requests.

## License

See the [Limited Redistribution License (SuInk)](./LICENSE) and [third-party notices](./THIRD_PARTY_NOTICES.md).
