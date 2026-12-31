<div align="center">

# SnowRemote

[简体中文](./README.md) · **繁體中文** · [English](./README.en.md) · [日本語](./README.ja.md)

**程式碼在電腦上跑，出門用手機接著改。**<br />
*Keep code running on your computer. Pick it up on your phone.*

SnowRemote 是一款跨平台遠端桌面與終端工具。只看單一應用視窗、切回整塊桌面，或回到剛才的終端。<br />
當 Claude Code 或 Codex 等你確認時，拿出手機就能繼續。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/anyremote-releases?color=159f6c)](https://github.com/SuInk/anyremote-releases/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[官網](https://snowremote.com/zh-TW/) · [下載與安裝](#下載與安裝) · [正式版](https://github.com/SuInk/anyremote-releases/releases/latest) · [從原始碼建置](./docs/build.md) · [更新日誌](https://snowremote.com/zh-TW/#changelog)

</div>

<p align="center">
  <img src="https://snowremote.com/img/phone-desktop.webp" width="30%" alt="在手機上操作適配直向螢幕的電腦桌面" />
  <img src="https://snowremote.com/img/phone-switcher.webp" width="30%" alt="切換電腦上的視窗與應用" />
  <img src="https://snowremote.com/img/phone-terminal.webp" width="30%" alt="在手機上繼續使用 Claude Code 終端" />
</p>

> [!IMPORTANT]
> **從舊版 AnyRemote 升級？** 請保留原本的應用資料，直接覆蓋升級，不要先登出帳號、解除安裝或清除設定。原有的裝置信任關係與設定會自動遷移保留。

## 三分鐘連上電腦

**① [兩端安裝](#下載與安裝)**　在要控制的電腦和手機上開啟 SnowRemote。桌面版已內建被控服務。首次控制 Mac 時，請在「系統設定 → 隱私權與安全性」中允許「螢幕錄製」與「輔助使用」。

**② 找到並授權電腦**

- **在同一 Wi-Fi 下**：開啟手機的「電腦」頁，點選自動發現的電腦。核對手機與電腦上的 6 位數字一致後，在電腦彈窗點「允許」即可連線，之後會自動記住這台裝置。
- **多裝置免確認 / 跨網直連**：可選擇登入 SnowRemote 帳號（同一帳號裝置自動互信）；跨網直連請搭配內建 Tailscale 或 WireGuard（直連，不含中繼）。

> [!TIP]
> 無介面伺服器請在終端執行 `snowremoted allow <核對碼>` 放行首次連線。更多跨網、分割畫面與進階用法見 [進階使用](./docs/usage.md)。

## 能做什麼

| 情境 | 怎麼用 |
| --- | --- |
| 出門前啟動的任務還沒跑完 | 在手機上開啟同一個 SnowRemote 終端，查看輸出、輸入指令或用語音回覆。短暫斷網時，任務仍繼續在電腦上執行。 |
| 只想看編輯器 | 在支援單視窗控制的電腦上選取應用視窗；需要看全局時切回桌面，也能讓桌面適配手機直向螢幕。 |
| 剛改完網頁，想在手機上測 | 把電腦的本機開發連接埠轉發到手機，用手機瀏覽器直接預覽。 |
| 同時用兩台電腦 | 分割畫面顯示兩台電腦，點哪一邊就在哪一邊輸入，切換時保持連線。 |
| 傳一張圖到遠端應用 | 使用「互傳」傳送圖片、檔案或文字，或直接貼到遠端視窗。 |
| 讓 AI 使用遠端終端 | 在「設定 → MCP」只勾選需要的電腦與 SSH 伺服器，接入的工具可讀取終端歷史並執行指令。[權限說明](./docs/terminal-mcp.md) |

## 下載與安裝

在**被控電腦**與**手機 / 另一台控制端電腦**分別安裝 SnowRemote 即可（桌面版已內建用戶端與被控服務，支援背景增量自動更新；以下連結自動指向最新正式版）：

| 平台 | 一鍵下載（最新正式版） | 系統需求與說明 |
| --- | --- | --- |
| **macOS** | [**Apple Silicon (`.dmg`)**](https://snowremote.com/download/mac) · [**Intel (`.dmg`)**](https://snowremote.com/download/mac-intel) | macOS 13.0+；拖入 `Applications` 即可 |
| **Windows** | [**64 位元 x64 (`setup.exe`)**](https://snowremote.com/download/windows-x64) · [**ARM64 (`setup.exe`)**](https://snowremote.com/download/windows-arm64) | Windows 10 / 11；雙擊安裝，自動設定開機啟動與防火牆提示 |
| **Linux 桌面版** | [**x64 `.deb`**](https://snowremote.com/download/linux-amd64) · [**ARM64 `.deb`**](https://snowremote.com/download/linux-arm64) · [**x64 `.rpm`**](https://snowremote.com/download/linux-amd64-rpm) · [**ARM64 `.rpm`**](https://snowremote.com/download/linux-arm64-rpm) | Ubuntu / Debian / Fedora 等（畫面與鍵鼠需 X11 工作階段） |
| **Android** | [**正式簽章 `.apk`**](https://snowremote.com/download/android) | Android 8.0+；套件名稱與簽章一致時可直接覆蓋升級 |
| **iPhone / iPad** | [**TestFlight**](https://snowremote.com/download/ios) · [側載版 `.ipa`](https://snowremote.com/download/ios-ipa) | iOS / iPadOS 18.0+；見下方側載說明 |

> [!TIP]
> 完整歷史版本、免安裝壓縮檔與 `SHA256SUMS` 校驗檔可在 [GitHub Releases](https://github.com/SuInk/anyremote-releases/releases/latest) 查看。

### 各平台安裝重點

- **macOS（被控必看）**：開啟 `.dmg` 拖入「應用程式」後，若這台 Mac 需要**被手機或其他電腦控制**，首次開啟請依提示在 **系統設定 › 隱私權與安全性** 開啟 **螢幕錄製** 與 **輔助使用**。
  - 也可在終端一鍵安裝到 `/Applications`：
    ```sh
    curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
    ```
- **Windows**：雙擊 `setup.exe` 安裝（首次跳出防火牆視窗請勾選允許），或在 PowerShell 一鍵靜默安裝：
  ```powershell
  irm https://dl.0oq.net/anyremote/latest/install.ps1 | iex
  ```
- **Linux 桌面版**：
  ```sh
  # Debian / Ubuntu（在下載目錄執行）
  sudo apt install ./snowremote_*_amd64.deb      # ARM64 用 ./snowremote_*_arm64.deb

  # Fedora / RHEL / openSUSE
  sudo dnf install ./snowremote-*.x86_64.rpm     # ARM64 用 ./snowremote-*.aarch64.rpm

  # 或免 root 一鍵安裝至目前使用者目錄 (~/.local/snowremote.app)
  curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
  ```
  *註：Linux 遠端畫面與鍵鼠擷取目前支援 **X11（Xorg）** 工作階段；Wayland 工作階段下仍可正常使用持久化終端與檔案互傳。*
- **iPhone / iPad（`.ipa` 側載）**：下載 [`.ipa`](https://snowremote.com/download/ios-ipa) 後，可用 [AltStore](https://altstore.io/)、[SideStore](https://sidestore.io/) 或 [Sideloadly](https://sideloadly.io/)（免費 Apple ID 即可自簽安裝）安裝；若有安裝 Xcode 的 Mac，也可插線在專案根目錄執行 `make install-iphone` 直接編譯安裝。

### 無介面伺服器安裝（`snowremoted`）

沒有桌面環境的 Linux 或 Windows 伺服器只需安裝輕量背景被控服務 `snowremoted`（首次安裝會自動核對 `SHA-256` 並註冊使用者級自啟服務）：

**Linux 伺服器（`x86_64` / `arm64`，systemd 使用者服務）**

```sh
# 1. 一鍵下載並註冊啟動 systemd 使用者服務
curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh

# 2. 讓服務在退出 SSH 後與重新開機時維持背景常駐（建議）
sudo loginctl enable-linger "$USER"

# 3. 查看執行狀態與內建 Tailscale 跨網登入連結
journalctl --user -u snowremoted -n 30 -f
```

- **首次授權手機接入**：手機點選這台伺服器連線時會顯示核對碼，在伺服器終端執行 `snowremoted allow <核對碼>` 即可放行（之後依裝置金鑰自動信任）。
- **可選虛擬桌面 / 解除安裝**：無螢幕伺服器如需執行 X11 圖形程式，請先安裝 `xvfb` 再加上 `--xvfb`（`curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh -s -- --xvfb`）；解除安裝請執行 `curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh -s -- --uninstall`。

**Windows 伺服器 / 常駐被控端（PowerShell，`x64` / `ARM64`）**

```powershell
# 一鍵下載並註冊登入時啟動的工作排程（系統管理員 PowerShell 下會自動放行防火牆連接埠）
irm https://dl.0oq.net/anyremote/latest/install-windows-host.ps1 | iex
```

## 支援的平台

| 平台 | 角色 | 安裝方式 |
| --- | --- | --- |
| macOS | 控制端與被控端 | Apple Silicon / Intel，`.dmg` |
| Windows | 控制端與被控端 | x64 / ARM64，`setup.exe` 或 `snowremoted` |
| Linux | 控制端與被控端 | x64 / ARM64，`.deb`、`.rpm` 或 `snowremoted`（圖形控制需 X11 或 Xvfb） |
| iPhone / iPad | 控制端 | [TestFlight](https://snowremote.com/download/ios) · [SwiftUI 原始碼](./ios/) |
| Android | 控制端 | [APK](https://snowremote.com/download/android) · [Compose 原始碼](./android/) |

## 連線與無人值守

**在外面怎麼連？** 優先使用可用的區域網路直連；跨網時搭配內建 Tailscale 或 WireGuard 直連。手動連線預設使用 TCP `24946`，區域網路發現使用 UDP `7891`。

**網路斷了怎麼辦？** 桌面控制端會自動重試，手機回到前景後會繼續重連。只要被控服務與終端程序仍在執行，就能接回原本的工作階段。整機重新開機後，已結束的程序無法透過重連恢復。

**電腦重開機後呢？** 原地升級保留原本的開機自啟設定。桌面版與 Windows 登入排程會在系統使用者登入後啟動；Linux 服務沿用原有 systemd 設定。無人值守電腦升級前請保留備用連線方式。

**誰能控制我的電腦？** SnowRemote 以裝置金鑰與端對端加密（mTLS 1.3）核對身分；同一帳號裝置自動互信，區域網路新裝置首次連線必須經電腦端點選確認。裝置遺失時請儘速在「裝置互聯」中移除。

## 參與開發

桌面端使用 Go 與 [MyGo](https://github.com/egoist/mygo)；iOS 與 Android 共用 [Go 連線核心](./mobilecore/)。在專案根目錄執行以下指令即可建置桌面程式與獨立被控端：

```sh
go mod download
make build
./bin/snowremote
```

[建置各平台](./docs/build.md) · [貢獻指南](./CONTRIBUTING.md) · [技術支援](https://snowremote.com/support)

## 文件

| 文件 | 內容 |
| --- | --- |
| [從原始碼建置](./docs/build.md) | macOS、Windows、Linux、iOS、Android 建置與測試包說明 |
| [進階使用](./docs/usage.md) | Tailscale、跨裝置分割畫面、MCP 與 Skydive |
| [遠端終端 MCP](./docs/terminal-mcp.md) | 選取可存取的電腦、接入範例與撤銷授權 |
| [即時麥克風](./docs/live-microphone.md) | 跨端語音傳輸與權限說明 |

## 授權條款

SnowRemote 自有程式碼採用 [Limited Redistribution License (SuInk)](./LICENSE)。允許非商業自用、修改與自部署，禁止公開散佈修改版。第 5 條（NO CLAUDE）排除對 Anthropic 及相關主體的授權；一般使用者仍可於獲准用途內使用 Claude 或 Claude Code。

[第三方元件與授權](./THIRD_PARTY_NOTICES.md)
