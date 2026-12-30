<div align="center">

# SnowRemote

**简体中文** · [English](./README.en.md)

跨平台远程桌面与终端。用手机看整个桌面、只操作一个窗口，或回到刚才的终端。<br />
Claude Code 或 Codex 等你确认时，打开手机就能继续。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![正式版](https://img.shields.io/github/v/release/SuInk/anyremote-releases?label=正式版&color=159f6c)](https://snowremote.com/#download)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![许可证](https://img.shields.io/badge/许可证-有限再分发-informational)](./LICENSE)

**[官网下载正式版](https://snowremote.com/#download)** · [快速上手](#三分钟连上电脑) · [使用指南](./docs/usage.md) · [从源码构建](./docs/build.md)

</div>

<br />

<p align="center">
  <a href="./docs/assets/mac-devices.webp"><img src="./docs/assets/mac-devices.webp" width="76%" alt="桌面端连接 Mac Studio，查看屏幕预览、系统状态和运行中的终端" /></a>
  <a href="./docs/assets/phone-terminal.webp"><img src="./docs/assets/phone-terminal.webp" width="22%" alt="在手机上查看 Claude Code 的测试结果并用语音回复" /></a>
</p>

## 三分钟连上电脑

### ① 两端安装

**[前往 SnowRemote 官网下载](https://snowremote.com/#download)**，在电脑和手机上分别安装正式版。也可以用另一台电脑控制。桌面版已内置被控功能。**账号登录可选**，也可以直接用匹配码关联设备。

| 平台 | 下载 |
| --- | --- |
| macOS | [Apple Silicon](https://snowremote.com/download/mac) · [Intel](https://snowremote.com/download/mac-intel) |
| Windows | [x64](https://snowremote.com/download/windows-x64) · [ARM64](https://snowremote.com/download/windows-arm64) |
| Linux | DEB [x64](https://snowremote.com/download/linux-amd64) · [ARM64](https://snowremote.com/download/linux-arm64)　 RPM [x64](https://snowremote.com/download/linux-amd64-rpm) · [ARM64](https://snowremote.com/download/linux-arm64-rpm) |
| iPhone / iPad | [TestFlight](https://snowremote.com/download/ios) · [IPA 侧载包](https://snowremote.com/download/ios-ipa) |
| Android | [APK 安装包](https://snowremote.com/download/android) |

打开电脑端，开启「允许其他设备控制」。首次控制 Mac 时，在「系统设置 → 隐私与安全性」中允许屏幕录制和辅助功能。

### ② 找到电脑

- **同一 Wi-Fi 下**，打开手机的「电脑」页，点选自动发现的电脑。也可以点「+」后选择「手动输入 IP 或域名连接」，默认端口为 TCP `24946`。
- **出门也要连**，先在电脑上点「关联设备 → 生成匹配码」，再在手机上点「用匹配码关联设备」，进入「设备互联」输入六位数字。
- **已登录同一账号**，可以在设备列表里查看已验证的电脑，按电脑的访问设置直连。跨网连接仍需要可用的网络通道。

> [!IMPORTANT]
> 匹配码 5 分钟内有效，只能使用一次。配对成功的设备可以直接控制电脑，请只在自己的设备上输入匹配码。

### ③ 打开桌面或终端

如果出现连接码，核对两端显示的数字，一致后在电脑上点「允许」。连接后可以进入桌面，选择单个应用窗口，或打开已有的终端会话。

## 在手机上接着做什么

| 场景 | 操作 |
| --- | --- |
| Claude Code 或 Codex 正等你回复 | 打开原来的终端，查看输出，用键盘或语音接着输入。 |
| 只想看编辑器 | 在支持单窗口控制的电脑上选中编辑器，需要其他应用时再切回桌面。 |
| 刚改完网页，想用真机试试 | 打开「端口转发」，把开发端口转到手机，在手机浏览器中预览。 |
| 要同时看两台电脑 | [开启分屏](./docs/usage.md#同时连接多台电脑)，点哪一侧就在哪一侧输入。 |
| 要把截图发到电脑 | 用「互传」发送图片、文件或文字，或粘贴到远程窗口。 |
| 想让 AI 操作远程终端 | 在桌面端「设置 → MCP」中只勾选需要的电脑和 SSH 服务器。[查看权限说明](./docs/terminal-mcp.md) |

更多用法见 [Tailscale 连接](./docs/usage.md#用系统-tailscale-连接) · [手机当麦克风](./docs/live-microphone.md) · [终端 MCP](./docs/terminal-mcp.md)。

## 从源码构建

[GitHub Actions](https://github.com/SuInk/snowremote/actions/workflows/package.yml) 会在客户端代码更新时自动打包五个平台的测试版。[发布页](https://github.com/SuInk/snowremote/releases) 提供各版本的测试包和校验值。自动下载可按[清单说明](./docs/build.md#读取测试包清单)读取 `latest.json`。日常使用请[从官网下载正式版](https://snowremote.com/#download)。

使用 [go.mod](./go.mod) 指定的 Go 版本，在仓库根目录运行以下命令。

```sh
make build
./bin/snowremote
```

<details>
<summary>客户端源码目录与各平台构建命令</summary>

| 组件 | 源码 | 构建命令 |
| --- | --- | --- |
| 桌面应用 | [入口](./cmd/snowremote) · [界面](./internal/uiapp) · [本机被控](./internal/host) · [平台适配](./internal/platform) | `make build` |
| iPhone / iPad | [SwiftUI](./ios) | `make ios-sim` |
| Android | [Kotlin 和 Compose](./android) | `./scripts/build-android.sh build` |
| 移动端共享核心 | [Go](./mobilecore) | 由两个移动端的脚本构建 |

[构建指南](./docs/build.md) 包含桌面打包、移动端开发环境和测试步骤。本仓库包含[账号、公告与反馈](./internal/account)、[设备互联](./internal/devicegroup)的客户端代码。设备协调和中继等功能依赖外部服务，服务端实现不在本仓库内。

</details>

## 参与贡献

欢迎[报告问题或提出建议](https://github.com/SuInk/snowremote/issues)。遇到连接问题时，请注明两端的系统和应用版本、连接方式及复现步骤。分享截图或日志前请遮住账号、地址和配对信息。

[贡献指南](./CONTRIBUTING.md) 介绍了开发环境、各平台测试和提交改动的流程。仓库维护与发布约定见 [AGENTS.md](./AGENTS.md)。

## 许可证

自有代码采用 [Limited Redistribution License (SuInk)](./LICENSE)，允许非商业自用和修改，限制公开分发修改版。第三方组件见[许可与声明](./THIRD_PARTY_NOTICES.md)。
