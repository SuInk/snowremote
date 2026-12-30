# SnowRemote clients

Use a desktop, a single application window, or a running terminal from a phone, tablet, or another computer.

[中文说明](README.md) · [Downloads](https://snowremote.com) · [Build instructions in Chinese](docs/build.md)

## Connect over a local network

Enable incoming control on the desktop. On macOS, grant Screen Recording and Accessibility permissions. Select the computer on your phone or enter its address manually. The default TCP port is `24946`. If prompted, compare the connection codes on both screens before approving access on the computer.

## Build

Use the Go version in [go.mod](go.mod).

| Target | Command |
| --- | --- |
| Desktop executable | `make build` |
| macOS application with local ad hoc signing | `make build-app` |
| iOS simulator with Xcode | `make ios-sim` |
| Android debug APK with JDK 17, Android SDK and NDK | `./scripts/build-android.sh build` |
| Go tests | `CGO_ENABLED=0 go test ./...` |

The desktop app includes the components that let another device control this computer. The native iOS and Android apps share [mobilecore](mobilecore). Announcements, device coordination and relay features use external services. Their server implementations are outside this repository.

See the [Limited Redistribution License](LICENSE) and [third-party notices](THIRD_PARTY_NOTICES.md).
