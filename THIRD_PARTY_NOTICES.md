# 第三方组件与许可

AnyRemote 自有代码适用根目录的 [LICENSE](LICENSE)。第三方代码、工具和驱动各自保留原作者的版权及许可。这里列出源码涉及的主要组件。制作发行包时，需根据实际包含的依赖、资源和可选驱动重新核对声明。

## 随源码提供的内容

- [MyGo](https://github.com/egoist/mygo) 提供桌面 UI。版本比较逻辑在 [internal/updatefeed](internal/updatefeed/updatefeed.go) 中注明了改编来源，见 [MIT 原文](LICENSES/MyGo-MIT.txt)。
- macOS 权限向导的来源及许可说明见 [PermissionFlow](internal/permissionflow/NOTICE.md)。
- Android 包含 Gradle Wrapper。见 [Gradle 许可](LICENSES/Gradle-LICENSE.txt) 和 [NOTICE](LICENSES/Gradle-NOTICE.txt)。使用的发行版本见 [Wrapper 配置](android/gradle/wrapper/gradle-wrapper.properties)。

## 构建依赖

- Go 直接依赖及版本见 [go.mod](go.mod)，包括 Pion WebRTC、Tailscale、WireGuard 和 Go MCP SDK。使用 `go list -m all` 查看本次构建的模块图。
- iOS 使用 [SwiftTerm](LICENSES/SwiftTerm-MIT.txt)，Swift Package Manager 锁定的依赖还包含 [Swift Argument Parser](LICENSES/Swift-Argument-Parser.txt)。见 [Package.resolved](ios/AnyRemote.xcodeproj/project.xcworkspace/xcshareddata/swiftpm/Package.resolved)。
- Android 使用 AndroidX、Compose、Kotlin 协程和序列化库等，依赖版本由 [Gradle 配置](android/app/build.gradle.kts) 指定。

## Windows 可选组件

源码包不包含 Windows 驱动安装压缩包。Windows 安装包的构建步骤可另行获取这些组件。

- [Virtual Display Driver](internal/winvdd/bundle/NOTICE.txt) 提供虚拟显示功能。
- [VB-CABLE](internal/winmic/bundle/NOTICE.txt) 由 VB-Audio 提供，使用单独的分发条款。请在将其放入安装包之前核对原包说明和厂商授权。
