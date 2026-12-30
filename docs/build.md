# 从源码构建 SnowRemote 客户端

在仓库根目录运行下面的命令。Go 版本见 [go.mod](../go.mod)。桌面版内置本机被控功能。

桌面端基于 Go + [MyGo](https://github.com/egoist/mygo)（原生 GPU 直绘，零 WebView）+ `pion/webrtc` + 无 CGO (`purego`) 原生桥接；iPhone 端为原生 SwiftUI（`ios/`），Android 端为原生 Compose（`android/`），移动端核心复用 Go 代码（`mobilecore/`）。

```sh
make build        # 编译客户端 snowremote
make test         # 运行 internal 下的 Go 测试
make check        # 三平台交叉编译与 vet，在本机运行全量 Go 测试
make check-all    # make check + 编译 iOS 模拟器版 & Android 调试版（需 Xcode 与 Android SDK）
./bin/snowremote   # 启动本机桌面客户端（默认内嵌本机被控服务）
```

## 自动打包

日常使用请[从官网下载正式版](https://snowremote.com/#download)。[Package clients](https://github.com/SuInk/snowremote/actions/workflows/package.yml) 为开发者生成测试安装包。

- 推送客户端代码或构建配置到 `main` 时自动运行。只改文档不会触发打包。
- 推送 `v` 开头的版本标签时，标签必须与 `mygo.json` 对应，例如版本 `0.2.24` 对应 `v0.2.24`。五个平台全部成功并通过校验后，工作流在 [Releases](https://github.com/SuInk/snowremote/releases) 创建对应版本，置顶官网下载入口，并附上 10 个测试包、`latest.json` 和 `SHA256SUMS`。重跑不会覆盖已有发布。
- 从第二个版本起，发布说明在下载指南下列出自上一版以来的提交，包括直接推送的改动，跳过合并提交。每条显示作者、PR 或提交链接，有正文时摘录首段，末尾提供完整版本对比。
- 在 Actions 页面选择 **Package clients → Run workflow** 可以手动打包。`main` 和手动运行只生成测试包，不发布 Release。成功任务的产物在该次运行的 **Artifacts** 中保留 7 天。

安装包文件名使用数字版本号，Git 标签保留 `v` 前缀。例如，标签 `v0.2.24` 对应的 Mac 安装包为 `snowremote-macos-arm64-0.2.24.dmg`。清单文件名固定为 `latest.json`。桌面端的 `<架构>` 可选 `amd64`（Intel 或 AMD 的 x64 处理器）或 `arm64`（包括 Apple 芯片）。

| 平台 | 文件名 | 说明 |
| --- | --- | --- |
| macOS | `snowremote-macos-<架构>-<版本>.dmg` | Intel Mac 选 `amd64`，Apple 芯片选 `arm64`。临时签名，未经公证 |
| Windows | `snowremote-windows-<架构>-<版本>.exe` | 安装程序未使用正式证书签名 |
| Linux | `snowremote-linux-<架构>-<版本>.deb`、`snowremote-linux-<架构>-<版本>.rpm` | 根据发行版选择格式 |
| Android | `snowremote-android-debug-<版本>.apk` | 包含 ARM64 和 x86-64，无法直接覆盖签名不同的正式版 |
| iPhone / iPad | `snowremote-ios-arm64-<版本>.ipa` | 侧载包，安装前需自行签名 |

### 读取测试包清单

从采用新命名的版本起，可用 `https://github.com/SuInk/snowremote/releases/latest/download/latest.json` 获取最新发布的清单。指定版本时，将 `latest/download` 换成 `download/<版本标签>`。清单只描述本仓库的测试包，正式版更新源保持独立。

1. 确认 `schema` 为 `1`，读取 `releases[0]` 的 `tag`、`date` 和发布页 `url`。
2. 在 `packages` 中按 `os`、`arch`、`format` 选择安装包。桌面安装包文件名中的架构与清单的 `arch` 一致。macOS 的系统名为 `darwin`。Linux 需区分 `deb` 和 `rpm`。Android 的 `arm64` 与 `amd64` 指向同一个 APK。
3. 用选中记录的 `asset` 匹配 `assets` 中的 `name`，从对应的 `url` 下载，核对字节数 `size` 和安装包记录中的 `sha256`。

手动校验时，可用 `shasum -a 256 文件名` 与 `SHA256SUMS` 中对应的值比对。解压 Actions 的产物后，在产物目录运行 `shasum -a 256 -c SHA256SUMS-*` 核对完整性。CI 不读取正式版签名密钥，也不向自动更新服务上传文件。

### 本地打包

在本地复现单个平台的打包时，将目标设为 `linux`、`windows`、`macos`、`android` 或 `ios`，并指定一个空的输出目录。Apple 平台需要安装 Xcode 的 Mac。

```sh
./scripts/package-ci.sh linux ./dist/ci-linux
```

## 桌面安装包

在装有 Xcode 的 Mac 上执行 `make build-app`，生成本机架构的临时签名应用，输出到 `dist/`。使用 `make run-app` 启动这个副本。切换签名后，macOS 可能要求重新授予屏幕录制和辅助功能权限。

Linux 使用 `make build-linux-app`，Windows 使用 `make build-windows-app`。Windows 安装包需要 NSIS，构建脚本会下载并核验可选驱动，详见[第三方组件](../THIRD_PARTY_NOTICES.md)。

## Android 调试版

准备 JDK 17、Android SDK、NDK 和 gomobile。在仓库根目录运行以下命令，生成移动共享库和调试 APK，不会自动安装到手机。

```sh
./scripts/build-android.sh build
(cd android && ./gradlew :app:testDebugUnitTest)
```

## iPhone 原生版构建

`mobilecore/` 通过 `gomobile` 打包为 `ios/Frameworks/Mobilecore.xcframework`，脚本在 Go 代码有变更时会自动重建：

```sh
make ios-sim                            # 编译模拟器版
make install-iphone                     # 编译、签名并安装到已连接的 iPhone
make build-ios-ipa                      # 新应用 com.snowremote.app
./scripts/build-ios-native.sh release-legacy  # 原测试组 net.0oq.anyremote
./scripts/build-ios-native.sh sideload  # 仅生成侧载包，无需 Apple 签名证书
```

- 新应用导出 `dist/snowremote-appstore.ipa`，原测试组导出 `dist/snowremote-legacy-appstore.ipa`。两者均显示 SnowRemote，需分别使用对应的签名配置。这些文件只供本地提交到 App Store Connect。无 `-appstore` 后缀的 IPA 供重签侧载。
- TestFlight 版从官网读取新测试组邀请码。新邀请生效后，旧版会提示单独安装新版。关闭提示后仍可从设置进入。正式版继续通过 App Store 查询更新。
- 同一版本重新提审可用 `IOS_BUILD_NUMBER=2025 make build-ios-ipa` 指定更高构建号。旧应用的打包命令也支持该变量。

[返回首页](../README.md)
