<div align="center">

# SnowRemote

**简体中文** · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md)

**代码在电脑上跑，出门用手机接着改。**<br />
*Keep code running on your computer. Pick it up on your phone.*

SnowRemote 是一款跨平台远程桌面和终端工具。只看一个应用窗口，切到整块桌面，或者回到刚才的终端。<br />
Claude Code 或 Codex 等你确认时，拿出手机就能继续。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[官网](https://snowremote.com) · [下载与安装](#下载与安装) · [正式版](https://github.com/SuInk/snowremote/releases/latest) · [从源码构建](./docs/build.md) · [更新日志](https://snowremote.com/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.webp"><img src="./docs/assets/mac-devices.webp" width="76%" alt="桌面端连接 Mac Studio，查看屏幕预览、系统状态和运行中的终端" /></a>
  <a href="./docs/assets/phone-terminal.webp"><img src="./docs/assets/phone-terminal.webp" width="22%" alt="在手机上查看 Claude Code 的测试结果并用语音回复" /></a>
</p>

> [!IMPORTANT]
> **从旧版 AnyRemote 升级？** 请保留原应用数据，直接覆盖升级，不要先退出账号、卸载或清空配置。原有设备信任关系与配置会自动迁移保留；**升级完成并确认连接正常后，记得卸载原来的 AnyRemote 应用**。

## 下载与安装

在被控电脑和控制端（手机或另一台电脑）上分别安装 SnowRemote，点击下方链接直接从 [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest) 下载最新正式版：

| 平台 | 下载 | 系统要求与说明 |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+；已签名并公证，拖入 `Applications` 即可 |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11；运行安装程序，首次启动按提示允许防火墙访问 |
| **Linux** | Ubuntu / Debian (`.deb`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-x86_64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-aarch64.rpm) | 支持 X11 与 Wayland（GNOME、KDE 等） |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+（ARM64）；正式签名包，可直接覆盖升级 |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+；IPA 需自签安装 |

<sub>桌面端内置控制端与被控服务，支持应用内自动更新。各安装包的 SHA-256 校验值见发布页的 [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json)。</sub>

- **macOS 权限**：Mac 作为被控端时，首次打开请按系统提示在 **系统设置 → 隐私与安全性** 中允许「屏幕录制」与「辅助功能」。
- **Linux 安装与桌面环境**：下载后通过包管理器安装（`sudo apt install ./snowremote-linux-*.deb` 或 `sudo dnf install ./snowremote-linux-*.rpm`）。支持 X11；Wayland 下需在已登录的桌面会话中启动被控端，GNOME 与 KDE Plasma 通过系统远程桌面门户授权共享，Sway 需安装 `grim` 和 `wtype`，详见 [Wayland 说明](./docs/wayland.md)。
- **iOS 侧载**：不使用 TestFlight 时，下载 [IPA 安装包](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) 后可用 [AltStore](https://altstore.io/)、[SideStore](https://sidestore.io/) 或 [Sideloadly](https://sideloadly.io/) 自签安装。

## 三分钟连上电脑

**① [两端安装](#下载与安装)**　在要控制的电脑和手机上打开 SnowRemote。桌面版已经包含被控服务。首次控制 Mac 时，在「系统设置 → 隐私与安全性」中允许屏幕录制和辅助功能。

**② 找到并授权电脑**

- **在同一 Wi-Fi 下**：打开手机的「电脑」页，点选自动发现的电脑。核对手机和电脑上的 6 位数字一致后，在电脑弹窗点「允许」即可连接，之后自动记住这台设备。
- **多设备免确认 / 跨网直连**：可选登录 SnowRemote 账号（同一账号设备自动互信）；跨网直连请搭配内置 Tailscale 或 WireGuard（直连，不含中继）。

> [!TIP]
> 更多跨网、分屏与进阶用法见 [进阶使用](./docs/usage.md)。

## 能做什么

| 场景 | 怎么用 |
| --- | --- |
| 出门前启动的任务还没跑完 | 在手机上打开同一个 SnowRemote 终端，查看输出、输入命令，或用语音回复。短时断网时，任务继续在电脑上运行。 |
| 只想看编辑器 | 在支持单窗口控制的电脑上选中应用窗口。需要看全局时切回桌面，还可以让桌面适配手机竖屏。 |
| 用 Mac 触摸板控制电脑 | 双指滑动滚动，捏合通过快捷键缩放远端应用。点进远程画面后，可用 macOS 的「在页面之间轻扫」手势后退或前进。VNC/RDP 下捏合可将画面放大至两倍，放大后双指滑动平移。 |
| 安卓手机控制 Windows | 放大后双指滑动仍然滚动。在桌面的「更多」中可开启隐私屏保，电脑端按 `Ctrl+Shift+F11` 退出。也可以[把手机当麦克风](./docs/live-microphone.md)。 |
| 刚改完网页，想在手机上试 | 把电脑的本地开发端口转发到手机，用手机浏览器打开预览。 |
| 同时用两台电脑 | 分屏显示两台电脑，点哪一边就在哪一边输入。切走时保留连接。 |
| 给远端应用发一张图 | 用「互传」发送图片、文件或文字，或直接粘贴到远程窗口。 |
| 让 AI 使用远程终端 | 在「设置 → MCP」里只勾选需要的电脑和 SSH 服务器。接入的工具可以读取终端历史并执行命令。[权限说明](./docs/terminal-mcp.md) |

## 支持的平台

| 平台 | 角色 | 安装方式 |
| --- | --- | --- |
| macOS | 控制端和被控端 | Apple Silicon / Intel，`.dmg` |
| Windows | 控制端和被控端 | x64 / ARM64，`setup.exe` |
| Linux | 控制端和被控端 | x64 / ARM64，`.deb`、`.rpm`（图形控制可用 X11 或兼容的 Wayland 会话） |
| iPhone / iPad | 控制端 | [TestFlight](https://snowremote.com/download/ios) · [SwiftUI 源码](./ios/) |
| Android | 控制端 | [APK](https://snowremote.com/download/android) · [Compose 源码](./android/) |

## 连接与无人值守

**在外面怎么连？** 优先使用可用的局域网直连路径；跨网时搭配内置 Tailscale 或 WireGuard 直连。手动连接默认使用 TCP `24946`，局域网发现使用 mDNS（`_snowremote._tcp`）与 UDP `24947`（兼容旧版 `7891`）。

**网络断了怎么办？** 桌面控制端会自动重试，手机回到前台后继续重连。只要被控服务和终端进程仍在运行，就能接回原会话。整机重启后，已经退出的进程无法靠重连恢复。

**电脑重启后呢？** 原地升级保留已有自启选择。桌面版和 Windows 登录任务在系统用户登录后启动。Linux 服务沿用原有 systemd 配置。无人值守电脑升级前请保留备用连接，并确认重启后被控服务能自行启动。

**谁能控制我的电脑？** SnowRemote 通过设备密钥和端到端加密（mTLS 1.3）核对身份；同一账号下互信，局域网新设备首次接入必须经电脑端确认。设备丢失后请及时在「设备互联」中移除。

## 参与开发

桌面端使用 Go 和 [MyGo](https://github.com/egoist/mygo)。iOS 和 Android 共用 [Go 连接核心](./mobilecore/)。在项目根目录运行以下命令即可构建桌面程序和独立被控端。

```sh
go mod download
make build
./bin/snowremote
```

[构建各平台](./docs/build.md) · [贡献指南](./CONTRIBUTING.md) · [技术支持](https://snowremote.com/support)

## 文档

| 文档 | 内容 |
| --- | --- |
| [从源码构建](./docs/build.md) | macOS、Windows、Linux、iOS、Android 构建与测试包说明 |
| [进阶使用](./docs/usage.md) | Tailscale、跨设备分屏、MCP 和 Skydive |
| [远程终端 MCP](./docs/terminal-mcp.md) | 选择可访问的电脑、接入示例和撤销授权 |
| [实时麦克风](./docs/live-microphone.md) | 跨端语音传输与权限说明 |

## 许可证

SnowRemote 自有代码采用 [Limited Redistribution License (SuInk)](./LICENSE)。允许非商业自用、修改和自部署，禁止公开分发修改版。第 5 条（NO CLAUDE）排除对 Anthropic 及相关主体的授权。普通用户仍可为获准的用途使用 Claude 或 Claude Code。

[第三方组件与许可](./THIRD_PARTY_NOTICES.md)
