## [从官网下载 SnowRemote 正式版](https://snowremote.com/#download)

日常使用请从官网选择设备和系统版本。iPhone 和 iPad 用户可直接加入 [TestFlight](https://snowremote.com/download/ios)。

### 测试包

下方附件供开发者测试。

| 平台 | 测试包 |
| --- | --- |
| macOS | DMG · Intel Mac 选 `amd64`，Apple 芯片选 `arm64`。临时签名，未经公证 |
| Windows | EXE · Intel 或 AMD 的 x64 处理器选 `amd64`，ARM64 设备选 `arm64`。安装程序未签名 |
| Linux | 根据发行版选择 DEB 或 RPM，均提供 `amd64` 和 `arm64` |
| Android | 调试版 APK，无法直接覆盖正式版 |
| iPhone / iPad | 侧载 IPA，需自行签名 |

自动下载可读取附件 `latest.json`，按系统、架构和格式选择安装包，并核对 SHA-256。手动校验可使用 `SHA256SUMS`。GitHub 自动生成的压缩包只包含源码。
