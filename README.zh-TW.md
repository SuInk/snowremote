<div align="center">

# SnowRemote

[简体中文](./README.md) · **繁體中文** · [English](./README.en.md) · [日本語](./README.ja.md) · [한국어](./README.ko.md) · [Français](./README.fr.md) · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**把電腦和 AI，裝進口袋。**

桌面自動貼合手機螢幕，告別雙指放大。單一視窗、常駐終端機與 Claude Code、Codex，離桌也能順手掌控。<br />
支援 20+ 款 AI 語音輸入、待確認任務自動置頂，以及未安裝客戶端的 SSH / VNC / RDP 伺服器直連。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[官網](https://snowremote.com/zh-TW/) · [快速使用](#快速使用) · [正式版](https://github.com/SuInk/snowremote/releases/latest) · [從原始碼建置](./docs/build.md) · [更新日誌](https://snowremote.com/zh-TW/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.webp"><img src="./docs/assets/mac-devices.webp" width="76%" alt="桌面端連線 Mac Studio，查看螢幕預覽、系統狀態與執行中的終端" /></a>
  <a href="./docs/assets/phone-terminal.webp"><img src="./docs/assets/phone-terminal.webp" width="22%" alt="在手機上查看 Claude Code 的測試結果並用語音回覆" /></a>
</p>

## 快速使用

### ① 下載與安裝

在被控電腦與控制端（手機或另一台電腦）分別安裝 SnowRemote，點擊下方連結直接從 [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest) 下載最新正式版：

| 平台 | 下載 | 系統需求與說明 |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+；已簽章並公證，拖入 `Applications` 即可 |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11；執行安裝程式，首次啟動依提示允許防火牆存取 |
| **Windows 7（相容版）** | [64 位元](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32 位元](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Windows 7 相容安裝包；32 位元不含內建終端機，畫面可能延遲 |
| **Linux** | Ubuntu / Debian (`.deb`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | 支援 X11 與 Wayland（GNOME、KDE 等） |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+（ARM64）；正式簽章套件，可直接覆蓋升級 |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+；IPA 需自簽安裝 |

<sub>桌面端內建控制端與被控服務，支援應用程式內自動更新；手機與平板作為控制端。各安裝包的 SHA-256 校驗值見發布頁的 [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json)。</sub>

- **macOS 權限**：Mac 作為被控端時，首次開啟請依系統提示在 **系統設定 → 隱私權與安全性** 中允許「螢幕錄製」與「輔助使用」。
- **Linux 安裝與桌面環境**：下載後透過套件管理器安裝（`sudo apt install ./snowremote-linux-*.deb` 或 `sudo dnf install ./snowremote-linux-*.rpm`）。支援 X11；Wayland 下請在已登入的桌面工作階段內啟動被控端，GNOME 與 KDE Plasma 透過系統遠端桌面入口授權分享，Sway 需安裝 `grim` 與 `wtype`，詳見 [Wayland 說明](./docs/wayland.md)。
- **iOS 側載**：不使用 TestFlight 時，下載 [IPA 安裝包](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) 後可用 [AltStore](https://altstore.io/)、[SideStore](https://sidestore.io/) 或 [Sideloadly](https://sideloadly.io/) 自簽安裝。

### ② 找到並授權電腦

- **在同一 Wi-Fi 下**：開啟手機的「電腦」頁，點選自動發現的電腦。核對手機與電腦上的 6 位數字一致後，在電腦彈窗點「允許」即可連線，之後會自動記住這台裝置。
- **多裝置免確認 / 跨網直連**：可選擇登入 SnowRemote 帳號（同一帳號裝置自動互信），或使用配對碼關聯；跨網直連請搭配內建 Tailscale（支援多帳號與 Headscale）或自有 WireGuard（直連，不含中繼）。

> [!TIP]
> 更多跨網、分割畫面與進階用法見 [進階使用](./docs/usage.md)。

## 能做什麼

| 情境 | 怎麼用 |
| --- | --- |
| 桌面貼合手機，告別雙指放大 | 電腦畫面自動「跟隨手機 / iPad」調整成手邊螢幕比例（無顯示器 Mac 也能產生虛擬螢幕），離開自動還原；點選輸入框即自動彈出手機鍵盤。 |
| 出門前跑的任務與 AI 還沒完 | 電腦端終端機具備 1 MiB 環形緩衝獨立常駐，斷網不中斷；適配 Claude、Codex、Cursor 等 20+ 款 AI 直接語音輸入，「待確認 / 工作中」自動置頂。 |
| 只看單一視窗，或同時操作兩台電腦 | 可單獨串流某個應用視窗，也能隨時切回整塊桌面，或以分割畫面並排控制兩台電腦，點哪一邊就在哪一邊輸入。 |
| 用 Mac 觸控板或 Android 順手操控 | Mac 觸控板支援雙指捲動、捏合縮放與輕掃前後頁；Android 控制 Windows 支援隱私黑幕防窺（`Ctrl+Shift+F11` 退出）與[把手機當電腦麥克風](./docs/live-microphone.md)。 |
| 用手機橫向玩電腦遊戲 | 行動端支援遊戲視角、虛擬搖桿、自訂懸浮按鍵與預設配置，觸控即可操作電腦遊戲。 |
| 沒裝 SnowRemote 的伺服器也要管 | 填入位址與憑證即可直連 **SSH**（含 Linux 系統資源監控）、**VNC** 與 **RDP**，伺服器無須安裝任何元件。 |
| 剛改完本機網頁，想在手機上測 | 把遠端 `localhost:3000`、`5173` 經同一條加密通道轉發到手機瀏覽器直接預覽；照片、檔案與剪貼簿一鍵雙向互通（支援圖片斷點續傳）。 |
| 讓本機 AI 安全使用遠端終端 | 在「設定 → MCP」按需勾選允許存取的電腦與 SSH 伺服器，接入的工具即可讀取終端歷史並執行指令。[權限說明](./docs/terminal-mcp.md) |

## 連線與無人值守

**在外面怎麼連？** 優先使用可用的區域網路直連；跨網時搭配內建 Tailscale 或 WireGuard 直連。手動連線預設使用 TCP `24946`，區域網路發現使用 mDNS（`_snowremote._tcp`）與 UDP `24947`（相容舊版 `7891`）。

**網路斷了怎麼辦？** 桌面控制端會自動重試，手機回到前景後會繼續重連。只要被控服務與終端程序仍在執行，就能接回原本的工作階段。鎖定畫面下支援直接內嵌輸入系統密碼解鎖。

**電腦重開機後呢？** 原地升級保留原本的開機自啟設定。桌面版與 Windows 登入排程會在系統使用者登入後啟動；Linux 服務沿用原有 systemd 設定。無人值守電腦升級前請保留備用連線方式。

**誰能控制我的電腦？** SnowRemote 以裝置金鑰與端對端加密（X25519 + ML-KEM-768 / mTLS 1.3）核對身分；同一帳號裝置自動互信，區域網路新裝置首次連線必須經電腦端點選確認。裝置遺失時請儘速在「裝置互聯」中移除。

**從舊版 AnyRemote 升級？** 請保留原本的應用資料，直接覆蓋升級，不要先登出帳號、解除安裝或清除設定。原有的裝置信任關係與設定會自動遷移保留；升級完成並確認連線正常後，記得解除安裝原本的 AnyRemote 應用。

## 參與開發

桌面端使用 Go 與 [MyGo](https://github.com/egoist/mygo)；iOS（[SwiftUI](./ios/)）與 Android（[Compose](./android/)）共用 [Go 連線核心](./mobilecore/)。在專案根目錄執行以下指令即可建置並啟動桌面程式：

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
| [Wayland 遠端控制](./docs/wayland.md) | GNOME、KDE Plasma 與 Sway 下的 Wayland 授權與說明 |

## 授權條款

SnowRemote 自有程式碼採用 [Limited Redistribution License (SuInk)](./LICENSE)。允許非商業自用、修改與自部署，禁止公開散佈修改版。第 5 條（NO CLAUDE）排除對 Anthropic 及相關主體的授權；一般使用者仍可於獲准用途內使用 Claude 或 Claude Code。

[第三方元件與授權](./THIRD_PARTY_NOTICES.md)
