# Contributing to SnowRemote

[简体中文](./CONTRIBUTING.md) · **English**

Bug fixes, clearer documentation and regression tests are welcome. For new platforms or changes to pairing and protocol compatibility, start with a [discussion in Issues](https://github.com/SuInk/snowremote/issues) about the use case and expected behavior.

## Report a problem

- Include the operating system and app version on both devices, the connection method, steps to reproduce, and expected and actual results.
- Share relevant log excerpts only. Redact addresses, account details, pairing codes, connection codes and tokens. Check screenshots for private windows and terminal output.
- Report security issues such as unauthorized access or exposed credentials privately to the maintainers before sharing technical details publicly.

## Find the code

| Area | Entry points |
| --- | --- |
| Desktop | [Interface](./internal/uiapp) · [Host](./internal/host) · [Platform adapters](./internal/platform) |
| Connectivity and shared mobile logic | [Client connections](./internal/clientconn) · [Mobile core](./mobilecore) |
| Native apps | [iPhone and iPad](./ios) · [Android](./android) |
| Builds and releases | [Scripts](./scripts) · [Workflows](./.github/workflows) |

This repository contains the clients. The account, device coordination and relay services are maintained separately.

## Build and test

Install the Go version listed in [go.mod](./go.mod) and Make. From the repository root, run the following commands.

```sh
make build
./bin/snowremote
```

Choose checks that cover your changes. The [build guide in Chinese](./docs/build.md) lists platform prerequisites.

| Area | Checks |
| --- | --- |
| Go | Format changed files with `gofmt`. Start with a focused test such as `CGO_ENABLED=0 go test ./internal/clientconn`. Run `make check` for cross-compilation, vet and the full Go test suite. |
| iPhone and iPad | Run `make ios-sim` on a Mac with Xcode. |
| Android | Run `./scripts/build-android.sh build`, then `(cd android && ./gradlew :app:testDebugUnitTest)`. |
| Shared mobile core | With both toolchains installed, run `make check-all` for Go checks and both mobile builds. |
| Interface and docs | Check affected languages, window sizes and links. Include redacted screenshots for visual changes. |

## Submit a change

1. Read the [license](./LICENSE), especially the limits on publishing modifications in section 3. Obtain the author's permission before publishing a modified branch. You can also describe the proposed solution in an issue first.
2. Start from the latest `main` and focus on one change. Update relevant documentation when behavior changes. Keep English and Chinese text in separate files.
3. Open a pull request against `main`. Use a specific title and explain the problem and impact in the opening paragraph. List checks, results and untested platforms. Include the root cause and a regression test where possible for bug fixes.
4. Release notes use the first paragraph of the commit body. Routine changes need no version bump or release tag.

## Mobile feature parity

Check entry points, permissions, recovery from errors and background behavior on both iOS and Android. Share connection and protocol logic in `mobilecore` where possible. Use the platform APIs for sign-in, updates and notifications.

Run `python3 scripts/check-mobile-parity.py` to check that the shared calls, events and error codes used by iOS have counterparts on Android. This check matches names in source code. Test the controls and their behavior on each platform and record the results in the pull request.
