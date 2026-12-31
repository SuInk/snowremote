<div align="center">

# SnowRemote

**简体中文** · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · [日本語](./README.ja.md)

**代码在电脑上跑，出门用手机接着改。**<br />
*Keep code running on your computer. Pick it up on your phone.*

SnowRemote 是一款跨平台远程桌面和终端工具。只看一个应用窗口，切到整块桌面，或者回到刚才的终端。<br />
Claude Code 或 Codex 等你确认时，拿出手机就能继续。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/anyremote-releases?color=159f6c)](https://github.com/SuInk/anyremote-releases/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[官网](https://snowremote.com) · [下载与安装](#下载与安装) · [正式版](https://github.com/SuInk/anyremote-releases/releases/latest) · [从源码构建](./docs/build.md) · [更新日志](https://snowremote.com/#changelog)

</div>

<p align="center">
  <img src="https://snowremote.com/img/phone-desktop.webp" width="30%" alt="在手机上操作适配竖屏的电脑桌面" />
  <img src="https://snowremote.com/img/phone-switcher.webp" width="30%" alt="切换电脑上的窗口和应用" />
  <img src="https://snowremote.com/img/phone-terminal.webp" width="30%" alt="在手机上继续使用 Claude Code 终端" />
</p>

> [!IMPORTANT]
> **从旧版 AnyRemote 升级？** 请保留原应用数据，直接覆盖升级，不要先退出账号、卸载或清空配置。原有设备信任关系与配置会自动迁移保留。

## 三分钟连上电脑

**① [两端安装](#下载与安装)**　在要控制的电脑和手机上打开 SnowRemote。桌面版已经包含被控服务。首次控制 Mac 时，在「系统设置 → 隐私与安全性」中允许屏幕录制和辅助功能。

**② 找到并授权电脑**

- **在同一 Wi-Fi 下**：打开手机的「电脑」页，点选自动发现的电脑。核对手机和电脑上的 6 位数字一致后，在电脑弹窗点「允许」即可连接，之后自动记住这台设备。
- **多设备免确认 / 跨网直连**：可选登录 SnowRemote 账号（同一账号设备自动互信）；跨网直连请搭配内置 Tailscale 或 WireGuard（直连，不含中继）。

> [!TIP]
> 无界面服务器上用 `snowremoted allow <核对码>` 确认首次接入。更多跨网、分屏与进阶用法见 [进阶使用](./docs/usage.md)。

## 能做什么

| 场景 | 怎么用 |
| --- | --- |
| 出门前启动的任务还没跑完 | 在手机上打开同一个 SnowRemote 终端，查看输出、输入命令，或用语音回复。短时断网时，任务继续在电脑上运行。 |
| 只想看编辑器 | 在支持单窗口控制的电脑上选中应用窗口。需要看全局时切回桌面，还可以让桌面适配手机竖屏。 |
| 安卓手机控制 Windows | 放大后双指滑动仍然滚动。在桌面的「更多」中可开启隐私屏保，电脑端按 `Ctrl+Shift+F11` 退出。也可以[把手机当麦克风](./docs/live-microphone.md)。 |
| 刚改完网页，想在手机上试 | 把电脑的本地开发端口转发到手机，用手机浏览器打开预览。 |
| 同时用两台电脑 | 分屏显示两台电脑，点哪一边就在哪一边输入。切走时保留连接。 |
| 给远端应用发一张图 | 用「互传」发送图片、文件或文字，或直接粘贴到远程窗口。 |
| 让 AI 使用远程终端 | 在「设置 → MCP」里只勾选需要的电脑和 SSH 服务器。接入的工具可以读取终端历史并执行命令。[权限说明](./docs/terminal-mcp.md) |

## 下载与安装

在**被控电脑**和**手机 / 另一台控制端电脑**上分别安装 SnowRemote 即可（桌面版已内置客户端与被控服务，支持后台增量自动更新；以下直链均走加速镜像并自动指向最新正式版）：

| 平台 | 一键下载（最新正式版） | 系统要求与说明 |
| --- | --- | --- |
| **macOS** | [**Apple Silicon (`.dmg`)**](https://snowremote.com/download/mac) · [**Intel (`.dmg`)**](https://snowremote.com/download/mac-intel) | macOS 13.0+；拖入 `Applications` 即可 |
| **Windows** | [**64 位 x64 (`setup.exe`)**](https://snowremote.com/download/windows-x64) · [**ARM64 (`setup.exe`)**](https://snowremote.com/download/windows-arm64) | Windows 10 / 11；双击安装，自动配置自启与防火墙提示 |
| **Linux 桌面版** | [**x64 `.deb`**](https://snowremote.com/download/linux-amd64) · [**ARM64 `.deb`**](https://snowremote.com/download/linux-arm64) · [**x64 `.rpm`**](https://snowremote.com/download/linux-amd64-rpm) · [**ARM64 `.rpm`**](https://snowremote.com/download/linux-arm64-rpm) | Ubuntu / Debian / Fedora 等（画面与键鼠需 X11 会话） |
| **Android** | [**正式签名 `.apk`**](https://snowremote.com/download/android) | Android 8.0+；包名及签名一致时可覆盖升级 |
| **iPhone / iPad** | [**TestFlight**](https://snowremote.com/download/ios) · [侧载版 `.ipa`](https://snowremote.com/download/ios-ipa) | iOS / iPadOS 18.0+；见下方侧载说明 |

> [!TIP]
> 全部历史版本、免安装压缩包与 `SHA256SUMS` 校验文件可在 [GitHub Releases](https://github.com/SuInk/anyremote-releases/releases/latest) 查看。

### 各平台安装要点

- **macOS（被控必看）**：打开 `.dmg` 拖入「应用程序」后，若这台 Mac 需要**被手机或其他电脑控制**，首次打开请按提示在 **系统设置 › 隐私与安全性** 中开启 **屏幕录制** 与 **辅助功能** 两个开关（不开启则无法采集画面或注入键鼠）。
  - 也可在终端免图形引导一键安装到 `/Applications`：
    ```sh
    curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
    ```
- **Windows**：双击 `setup.exe` 完成安装（首次弹出系统防火墙窗口请勾选允许），或在 PowerShell 中一键静默安装：
  ```powershell
  irm https://dl.0oq.net/anyremote/latest/install.ps1 | iex
  ```
- **Linux 桌面版**：
  ```sh
  # Debian / Ubuntu（在下载目录执行）
  sudo apt install ./snowremote_*_amd64.deb      # ARM64 用 ./snowremote_*_arm64.deb

  # Fedora / RHEL / openSUSE
  sudo dnf install ./snowremote-*.x86_64.rpm     # ARM64 用 ./snowremote-*.aarch64.rpm

  # 或免 root 一键安装到当前用户目录 (~/.local/snowremote.app)
  curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
  ```
  *注：Linux 远程画面与键鼠采集目前支持 **X11（Xorg）** 会话；Wayland 会话下可正常使用持久化终端与文件互传。*
- **iPhone / iPad（`.ipa` 侧载）**：下载 [`.ipa`](https://snowremote.com/download/ios-ipa) 后，可用 [AltStore](https://altstore.io/)、[SideStore](https://sidestore.io/) 或 [Sideloadly](https://sideloadly.io/)（免费 Apple ID 即可自签安装）安装；若手头有装了 Xcode 的 Mac，也可插线在仓库根目录执行 `make install-iphone` 直接编译装机。

### 无界面服务器安装（`snowremoted`）

没有桌面环境的 Linux 或 Windows 服务器只需安装轻量后台被控守护进程 `snowremoted`（首次安装会自动核对 `SHA-256` 并注册用户级自启服务）：

**Linux 服务器（`x86_64` / `arm64`，systemd 用户服务）**

```sh
# 1. 一键下载并注册启动 systemd 用户服务
curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh

# 2. 让服务在退出 SSH 后及重启开机时保持后台常驻（推荐）
sudo loginctl enable-linger "$USER"

# 3. 查看运行状态与内置 Tailscale 跨网登录链接
journalctl --user -u snowremoted -n 30 -f
```

- **首次授权手机接入**：手机点这台服务器连接时会显示核对码，在服务器终端执行 `snowremoted allow <核对码>` 即可放行（之后按设备密钥自动信任）。
- **可选虚拟桌面 / 卸载**：无显示器服务器如需跑 X11 图形程序，先装 `xvfb` 再传 `--xvfb`（`curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh -s -- --xvfb`）；卸载执行 `curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh -s -- --uninstall`。

**Windows 服务器 / 常驻被控端（PowerShell，`x64` / `ARM64`）**

```powershell
# 一键下载并注册用户登录时启动的计划任务（管理员 PowerShell 下会自动放行防火墙端口）
irm https://dl.0oq.net/anyremote/latest/install-windows-host.ps1 | iex
```

## 支持的平台

| 平台 | 角色 | 安装方式 |
| --- | --- | --- |
| macOS | 控制端和被控端 | Apple Silicon / Intel，`.dmg` |
| Windows | 控制端和被控端 | x64 / ARM64，`setup.exe` 或 `snowremoted` |
| Linux | 控制端和被控端 | x64 / ARM64，`.deb`、`.rpm` 或 `snowremoted`（图形控制需要 X11 或 Xvfb） |
| iPhone / iPad | 控制端 | [TestFlight](https://snowremote.com/download/ios) · [SwiftUI 源码](./ios/) |
| Android | 控制端 | [APK](https://snowremote.com/download/android) · [Compose 源码](./android/) |

## 连接与无人值守

**在外面怎么连？** 优先使用可用的局域网直连路径；跨网时搭配内置 Tailscale 或 WireGuard 直连。手动连接默认使用 TCP `24946`，局域网发现使用 UDP `7891`。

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
