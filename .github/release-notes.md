## [从官网下载 SnowRemote](https://snowremote.com/#download)

日常使用推荐从官网自动匹配系统和架构下载；iPhone 和 iPad 用户可直接加入 [TestFlight](https://snowremote.com/download/ios)。

### 安装包说明

| 平台 | 说明 |
| --- | --- |
| macOS | DMG · Apple 芯片选 `arm64`，Intel Mac 选 `amd64`。正式版已通过 Apple Developer ID 签名与公证 |
| Windows | EXE · Intel / AMD x64 选 `amd64`，ARM64 设备选 `arm64` |
| Linux | 根据发行版选择 `.deb` 或 `.rpm`，均提供 `amd64` 和 `arm64` |
| Android | APK（`arm64` / `amd64` 通用） |
| iPhone / iPad | TestFlight 或侧载 `.ipa` |

自动下载可读取附件 `latest.json`，按系统、架构和格式选择安装包并核对 SHA-256；手动校验可使用 `SHA256SUMS`。
