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
make build-ios-ipa                      # 一次归档，导出侧载包与本地 App Store 包
./scripts/build-ios-native.sh sideload  # 仅生成侧载包，无需 Apple 签名证书
```

- `dist/snowremote.ipa` 供用户自行重签侧载；`dist/snowremote-appstore.ipa` 仅在本地导出供 TestFlight / App Store Connect 使用，不上传 GitHub。
- 同一版本重新提审可用 `IOS_BUILD_NUMBER=2015 make build-ios-ipa` 指定更高构建号。

[返回首页](../README.md)
