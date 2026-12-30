# SnowRemote 客户端

SnowRemote 让你从手机、平板或另一台电脑接着使用电脑上的应用和终端。你可以查看整个桌面，也可以只操作一个窗口，回到原来的终端继续工作。

[English](README.en.md) · [官网下载](https://snowremote.com) · [从源码构建](docs/build.md) · [进阶使用](docs/usage.md) · [终端 MCP](docs/terminal-mcp.md) · [远程麦克风](docs/live-microphone.md)

## 第一次连接

1. 在电脑上打开桌面客户端并允许其他设备控制。首次控制 Mac 时，在「系统设置 → 隐私与安全性」中授予屏幕录制和辅助功能权限。
2. 用同一局域网里的手机打开「电脑」页，选择发现的电脑。也可以手动输入电脑的 IP 地址和端口，默认端口为 TCP `24946`。
3. 如果出现连接码，在两端核对一致后，在电脑上点「允许」。连接成功后即可选择桌面、窗口或终端。

要在外网使用，可以通过「设备互联」输入六位匹配码，并在出码设备上核对申请。配对成功的设备可直接控制电脑，请仅关联自己的设备。

通过 Tailscale 连接和同时控制多台电脑的步骤见[连接与进阶使用](docs/usage.md)。

## 源码目录

| 目录 | 内容 |
| --- | --- |
| [cmd/snowremote](cmd/snowremote) 和 [internal/uiapp](internal/uiapp) | macOS、Windows 和 Linux 桌面应用 |
| [internal/host](internal/host) 和 [internal/platform](internal/platform) | 桌面应用内置的本机被控功能，包括画面采集与输入处理 |
| [ios](ios) | iPhone 和 iPad 的 SwiftUI 客户端 |
| [android](android) | Android 的 Kotlin 和 Compose 客户端 |
| [mobilecore](mobilecore) | 两个移动平台共用的 Go 核心 |
| [internal/account](internal/account) 和 [internal/devicegroup](internal/devicegroup) | 公告、反馈与设备互联的客户端请求和通信格式 |

本仓库只包含客户端及其构建工具。公告、设备协调和中继等联网功能需要相应的外部服务。

## 许可证

自有代码采用 [Limited Redistribution License (SuInk)](LICENSE)，允许非商业自用和修改，限制公开分发修改版。第三方组件见[许可与声明](THIRD_PARTY_NOTICES.md)。
