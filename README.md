<div align="center">

# SnowRemote

**简体中文** · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md) · [한국어](./README.ko.md) · [Français](./README.fr.md) · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**把电脑和 AI，装进口袋。**

桌面自动贴合手机屏幕，告别双指放大。单窗口、常驻终端与 Claude Code、Codex，离桌也能顺手掌控。<br />
支持 20+ 款 AI 语音输入、待确认任务自动置顶，以及未装客户端的 SSH / VNC / RDP 服务器直连。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[官网](https://snowremote.com) · [快速使用](#快速使用) · [正式版](https://github.com/SuInk/snowremote/releases/latest) · [从源码构建](./docs/build.md) · [更新日志](https://snowremote.com/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.webp"><img src="./docs/assets/mac-devices.webp" width="76%" alt="桌面端连接 Mac Studio，查看屏幕预览、系统状态和运行中的终端" /></a>
  <a href="./docs/assets/phone-terminal.webp"><img src="./docs/assets/phone-terminal.webp" width="22%" alt="在手机上查看 Claude Code 的测试结果并用语音回复" /></a>
</p>

## 快速使用

### ① 下载与安装

在被控电脑和控制端（手机或另一台电脑）上分别安装 SnowRemote，点击下方链接直接从 [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest) 下载最新正式版：

| 平台 | 下载 | 系统要求与说明 |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+；已签名并公证，拖入 `Applications` 即可 |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11；运行安装程序，首次启动按提示允许防火墙访问 |
| **Windows 7（兼容版）** | [64 位](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32 位](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Windows 7 兼容安装包；32 位不含内置终端，画面可能延迟 |
| **Linux** | Ubuntu / Debian (`.deb`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | 支持 X11 与 Wayland（GNOME、KDE 等） |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+（ARM64）；正式签名包，可直接覆盖升级 |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+；IPA 需自签安装 |

<sub>桌面端内置控制端与被控服务，支持应用内自动更新；手机与平板作为控制端。各安装包的 SHA-256 校验值见发布页的 [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json)。</sub>

- **macOS 权限**：Mac 作为被控端时，首次打开请按系统提示在 **系统设置 → 隐私与安全性** 中允许「屏幕录制」与「辅助功能」。
- **Linux 安装与桌面环境**：下载后通过包管理器安装（`sudo apt install ./snowremote-linux-*.deb` 或 `sudo dnf install ./snowremote-linux-*.rpm`）。支持 X11；Wayland 下需在已登录的桌面会话中启动被控端，GNOME 与 KDE Plasma 通过系统远程桌面门户授权共享，Sway 需安装 `grim` 和 `wtype`，详见 [Wayland 说明](./docs/wayland.md)。
- **iOS 侧载**：不使用 TestFlight 时，下载 [IPA 安装包](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) 后可用 [AltStore](https://altstore.io/)、[SideStore](https://sidestore.io/) 或 [Sideloadly](https://sideloadly.io/) 自签安装。

### ② 找到并授权电脑

- **在同一 Wi-Fi 下**：打开手机的「电脑」页，点选自动发现的电脑。核对手机和电脑上的 6 位数字一致后，在电脑弹窗点「允许」即可连接，之后自动记住这台设备。
- **多设备免确认 / 跨网直连**：可选登录 SnowRemote 账号（同一账号设备自动互信），或使用匹配码关联；跨网直连请搭配内置 Tailscale（支持多账号与 Headscale）或自有 WireGuard（直连，不含中继）。

> [!TIP]
> 更多跨网、分屏与进阶用法见 [进阶使用](./docs/usage.md)。

## 能做什么

| 场景 | 怎么用 |
| --- | --- |
| 桌面贴合手机，告别双指放大 | 电脑画面自动「跟随手机 / iPad」变成竖屏或手头屏幕尺寸（无显示器 Mac 也能生成虚拟屏），退出自动还原；点击输入框自动弹起手机键盘。 |
| 出门前跑的任务与 AI 还没完 | 电脑端终端带 1 MiB 环形缓冲独立常驻，断网不中断；适配 Claude、Codex、Cursor 等 20+ 款 AI 直接语音说话，「待确认 / 工作中」状态自动置顶。 |
| 只想看单个窗口，或同时看两台电脑 | 可单独串流一个应用窗口，也可随时切回整块桌面，或分屏并排操作两台电脑，点哪一边就在哪一边输入。 |
| 用 Mac 触摸板或安卓手机顺手操控 | Mac 触摸板支持双指滚动、捏合缩放与轻扫前进后退；安卓控 Windows 支持隐私黑屏防窥（`Ctrl+Shift+F11` 退出）及[把手机当电脑麦克风](./docs/live-microphone.md)。 |
| 用手机横屏玩电脑游戏 | 移动端支持游戏视角、虚拟摇杆、自定义悬浮按键与预设布局，触屏直接操作电脑端游戏。 |
| 没装 SnowRemote 的服务器也要管 | 填入地址和凭据即可直连 **SSH**（含 Linux 系统状态监控）、**VNC** 和 **RDP**，服务器上无需安装任何组件。 |
| 刚改完本地网页，想在手机上试 | 把远端 `localhost:3000`、`5173` 经同一条加密通道转发到手头设备浏览器直接预览；照片、文件与剪贴板一键双向互通（支持图片断点续传）。 |
| 让本地 AI 安全使用远程终端 | 在「设置 → MCP」里按需勾选允许访问的电脑和 SSH 服务器，接入的工具即可读取终端历史并执行命令。[权限说明](./docs/terminal-mcp.md) |

## 连接与无人值守

**在外面怎么连？** 优先使用可用的局域网直连路径；跨网时搭配内置 Tailscale 或 WireGuard 直连。手动连接默认使用 TCP `24946`，局域网发现使用 mDNS（`_snowremote._tcp`）与 UDP `24947`（兼容旧版 `7891`）。

**网络断了怎么办？** 桌面控制端会自动重试，手机回到前台后继续重连。只要被控服务和终端进程仍在运行，就能接回原会话。锁屏状态下支持直接内联输入系统密码解锁。

**电脑重启后呢？** 原地升级保留已有自启选择。桌面版和 Windows 登录任务在系统用户登录后启动。Linux 服务沿用原有 systemd 配置。无人值守电脑升级前请保留备用连接，并确认重启后被控服务能自行启动。

**谁能控制我的电脑？** SnowRemote 通过设备密钥和端到端加密（X25519 + ML-KEM-768 / mTLS 1.3）核对身份；同一账号下互信，局域网新设备首次接入必须经电脑端确认。设备丢失后请及时在「设备互联」中移除。

**从旧版 AnyRemote 升级？** 请保留原应用数据，直接覆盖升级，不要先退出账号、卸载或清空配置。原有设备信任关系与配置会自动迁移保留；升级完成并确认连接正常后，记得卸载原来的 AnyRemote 应用。

## 参与开发

桌面端使用 Go 和 [MyGo](https://github.com/egoist/mygo)；iOS（[SwiftUI](./ios/)）和 Android（[Compose](./android/)）共用 [Go 连接核心](./mobilecore/)。在项目根目录运行以下命令即可构建并启动桌面程序：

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
| [Wayland 远程控制](./docs/wayland.md) | GNOME、KDE Plasma 与 Sway 下的 Wayland 授权与说明 |

## 许可证

SnowRemote 自有代码采用 [Limited Redistribution License (SuInk)](./LICENSE)。允许非商业自用、修改和自部署，禁止公开分发修改版。第 5 条（NO CLAUDE）排除对 Anthropic 及相关主体的授权。普通用户仍可为获准的用途使用 Claude 或 Claude Code。

[第三方组件与许可](./THIRD_PARTY_NOTICES.md)
