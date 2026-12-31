<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · **日本語**

**コードは PC で動かしたまま、外出先からスマホで続きを。**<br />
*Keep code running on your computer. Pick it up on your phone.*

SnowRemote はクロスプラットフォーム対応のリモートデスクトップ＆ターミナルアプリです。アプリ単体ウィンドウの表示、デスクトップ全体への切り替え、直前のターミナルへの復帰をスムーズに行えます。<br />
Claude Code や Codex が承認待ちで止まったときも、スマホからそのまま続けられます。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/anyremote-releases?color=159f6c)](https://github.com/SuInk/anyremote-releases/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[公式サイト](https://snowremote.com/ja/) · [ダウンロードとインストール](#ダウンロードとインストール) · [リリース](https://github.com/SuInk/anyremote-releases/releases/latest) · [ビルドガイド](./docs/build.md) · [更新履歴](https://snowremote.com/ja/#changelog)

</div>

<p align="center">
  <img src="https://snowremote.com/img/phone-desktop.webp" width="30%" alt="スマホ縦画面にフィットしたリモートデスクトップ" />
  <img src="https://snowremote.com/img/phone-switcher.webp" width="30%" alt="PC のウィンドウやアプリを切り替え" />
  <img src="https://snowremote.com/img/phone-terminal.webp" width="30%" alt="スマホで Claude Code ターミナルを続行" />
</p>

> [!IMPORTANT]
> **旧 AnyRemote からのアップグレード**：既存データを消さずにそのまま上書きインストールしてください（事前にログアウト・アンインストール・設定削除を行わないでください）。デバイスの信頼関係や設定は自動で引き継がれます。

## 3 分で PC に接続

**① [両端末にインストール](#ダウンロードとインストール)**　操作したい PC とスマホで SnowRemote を起動します。デスクトップ版にはホスト機能が内蔵されています。Mac を初めて操作する場合は「システム設定 → プライバシーとセキュリティ」で **画面収録** と **アクセシビリティ** を許可してください。

**② PC を見つけて承認**

- **同じ Wi-Fi 内**：スマホの「PC」タブで自動検出された PC をタップします。スマホと PC に表示される 6 桁の確認コードが一致していることを確認し、PC 側のダイアログで「許可」をクリックすると接続されます（以降は自動で記憶されます）。
- **複数端末の自動信頼 / 外出先からの直接接続**：SnowRemote アカウントにログインすると同一アカウントの端末同士が自動で相互信頼されます。外部ネットワークからの直接接続には内蔵の **Tailscale** または **WireGuard** をご利用ください（直接接続・中継なし）。

> [!TIP]
> ヘッドレスサーバーでは `snowremoted allow <確認コード>` で初回接続を承認できます。Tailscale や画面分割などの応用は [高度な使い方](./docs/usage.md) をご覧ください。

## できること

| シーン | 使い方 |
| --- | --- |
| 外出前に回した処理がまだ終わらない | スマホから同じ SnowRemote ターミナルを開いて出力確認・コマンド入力・音声入力ができます。一時的な回線断でも PC 側のプロセスは継続します。 |
| エディタだけ見たい | 対応ホストではアプリ単体ウィンドウを選択可能。全体を見たいときはデスクトップへ切り替え、スマホ縦画面に最適化表示できます。 |
| 編集した Web ページをスマホで確認したい | PC のローカル開発ポートをスマホへ転送し、スマホブラウザでそのままプレビューできます。 |
| 2 台の PC を同時に使う | 画面分割で 2 台を並べて表示し、タップした側へすぐ入力可能。切り替えても接続を維持します。 |
| リモートのアプリへ画像を送る | 「共有」から画像・ファイル・テキストを送信、またはリモートウィンドウへ直接ペーストできます。 |
| AI ツールからリモートターミナルを使う | 「設定 → MCP」で許可する PC や SSH サーバーだけを選択。接続されたツールから履歴参照やコマンド実行が可能です。[権限ガイド](./docs/terminal-mcp.md) |

## ダウンロードとインストール

**ホスト PC** と **スマホ / 操作側 PC** に SnowRemote をインストールします（デスクトップ版はクライアント・ホスト一体型でバックグラウンド差分自動更新に対応。以下は最新安定版への直リンクです）：

| プラットフォーム | ダウンロード（最新安定版） | 動作要件・補足 |
| --- | --- | --- |
| **macOS** | [**Apple Silicon (`.dmg`)**](https://snowremote.com/download/mac) · [**Intel (`.dmg`)**](https://snowremote.com/download/mac-intel) | macOS 13.0+；`Applications` へドラッグ |
| **Windows** | [**x64 (`setup.exe`)**](https://snowremote.com/download/windows-x64) · [**ARM64 (`setup.exe`)**](https://snowremote.com/download/windows-arm64) | Windows 10 / 11；自動起動とファイアウォール案内付きインストーラー |
| **Linux デスクトップ** | [**x64 `.deb`**](https://snowremote.com/download/linux-amd64) · [**ARM64 `.deb`**](https://snowremote.com/download/linux-arm64) · [**x64 `.rpm`**](https://snowremote.com/download/linux-amd64-rpm) · [**ARM64 `.rpm`**](https://snowremote.com/download/linux-arm64-rpm) | Ubuntu / Debian / Fedora など（画面・入力制御は X11 セッションが必要） |
| **Android** | [**署名済み `.apk`**](https://snowremote.com/download/android) | Android 8.0+；パッケージ名と署名が一致すれば上書き更新可能 |
| **iPhone / iPad** | [**TestFlight**](https://snowremote.com/download/ios) · [サイドロード `.ipa`](https://snowremote.com/download/ios-ipa) | iOS / iPadOS 18.0+；サイドロード手順は下記参照 |

> [!TIP]
> 過去バージョン・ポータブル版・`SHA256SUMS` は [GitHub Releases](https://github.com/SuInk/anyremote-releases/releases/latest) で確認できます。

### プラットフォーム別のポイント

- **macOS（ホスト設定）**：`.dmg` から「アプリケーション」へコピー後、他の端末から操作する場合は **システム設定 › プライバシーとセキュリティ** で **画面収録** と **アクセシビリティ** を有効にしてください。
  - ターミナルから `/Applications` へワンライン導入：
    ```sh
    curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
    ```
- **Windows**：`setup.exe` を実行（初回ファイアウォール確認は許可）、または PowerShell からサイレントインストール：
  ```powershell
  irm https://dl.0oq.net/anyremote/latest/install.ps1 | iex
  ```
- **Linux デスクトップ**：
  ```sh
  # Debian / Ubuntu
  sudo apt install ./snowremote_*_amd64.deb      # ARM64: ./snowremote_*_arm64.deb

  # Fedora / RHEL / openSUSE
  sudo dnf install ./snowremote-*.x86_64.rpm     # ARM64: ./snowremote-*.aarch64.rpm

  # root 不要で ~/.local/snowremote.app へ導入
  curl -fsSL https://dl.0oq.net/anyremote/latest/install.sh | sh
  ```
  *注：Linux のリモート画面・入力制御は現在 **X11（Xorg）** セッション対応です。永続ターミナルとファイル転送は Wayland でも利用できます。*
- **iPhone / iPad（`.ipa` サイドロード）**：[`.ipa`](https://snowremote.com/download/ios-ipa) をダウンロードし、[AltStore](https://altstore.io/)・[SideStore](https://sidestore.io/)・[Sideloadly](https://sideloadly.io/)（無料 Apple ID 対応）でインストールできます。Xcode 入りの Mac があれば、リポジトリ直下で `make install-iphone` でも直接ビルド導入可能です。

### ヘッドレスサーバー導入（`snowremoted`）

GUI のない Linux / Windows サーバーには軽量デーモン `snowremoted` のみを導入できます（`SHA-256` 検証とユーザー単位の自動起動登録を自動実行）：

**Linux サーバー（`x86_64` / `arm64`、systemd ユーザーサービス）**

```sh
# 1. systemd ユーザーサービスとしてダウンロード＆起動
curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh

# 2. SSH ログアウト後や再起動後も常駐させる（推奨）
sudo loginctl enable-linger "$USER"

# 3. 稼働状況と内蔵 Tailscale ログイン URL を確認
journalctl --user -u snowremoted -n 30 -f
```

- **初回接続の承認**：スマホ側に表示された 6 桁コードを使ってサーバー側で `snowremoted allow <コード>` を実行します。
- **仮想ディスプレイ / アンインストール**：X11 GUI アプリを使う場合は `xvfb` を導入のうえ `--xvfb` を指定（`curl -fsSL https://dl.0oq.net/anyremote/latest/install-linux-host.sh | sh -s -- --xvfb`）。アンインストールは `--uninstall` を指定します。

**Windows サーバー / 常駐ホスト（PowerShell、`x64` / `ARM64`）**

```powershell
# ログオン時起動タスクとして登録（管理者 PowerShell ではファイアウォールも自動許可）
irm https://dl.0oq.net/anyremote/latest/install-windows-host.ps1 | iex
```

## 対応プラットフォーム

| プラットフォーム | 役割 | 導入方法 |
| --- | --- | --- |
| macOS | 操作側・ホスト側 | Apple Silicon / Intel `.dmg` |
| Windows | 操作側・ホスト側 | x64 / ARM64 `setup.exe` または `snowremoted` |
| Linux | 操作側・ホスト側 | x64 / ARM64 `.deb` / `.rpm` または `snowremoted`（GUI は X11 / Xvfb） |
| iPhone / iPad | 操作側 | [TestFlight](https://snowremote.com/download/ios) · [SwiftUI ソース](./ios/) |
| Android | 操作側 | [APK](https://snowremote.com/download/android) · [Compose ソース](./android/) |

## 接続と無人運用

**外出先からの接続**：LAN 内で直接接続できる場合は LAN を優先し、外部ネットワークからは内蔵 **Tailscale** または **WireGuard** で直接接続します。手動接続の既定ポートは TCP `24946`、LAN 検出は UDP `7891` です。

**回線断からの復帰**：デスクトップ操作側は自動再接続し、スマホはフォアグラウンド復帰時に再接続します。ホストとターミナルプロセスが稼働していれば、元のセッションにそのまま戻れます。

**再起動後の挙動**：上書き更新でも自動起動設定は保持されます。デスクトップ版および Windows タスクはユーザーサインイン後に起動し、Linux は既存の systemd ユーザーサービスを引き継ぎます。無人機を更新する前は予備の接続手段を確保してください。

**セキュリティ**：デバイス鍵とエンドツーエンド暗号化（**mTLS 1.3**）で認証します。同一アカウントの端末は自動相互信頼され、LAN 上の新規端末は PC 側での明示的な承認が必要です。端末を紛失した場合は「デバイス接続」から速やかに削除してください。

## 開発への参加

デスクトップ版は Go と [MyGo](https://github.com/egoist/mygo) で構築され、iOS・Android は [Go モバイルコア](./mobilecore/) を共有しています。リポジトリ直下で以下を実行するとデスクトップ版とスタンドアロンホストをビルドできます：

```sh
go mod download
make build
./bin/snowremote
```

[ビルドガイド](./docs/build.md) · [コントリビュートガイド](./CONTRIBUTING.en.md) · [サポート](https://snowremote.com/support#en)

## ドキュメント

| ドキュメント | 内容 |
| --- | --- |
| [ビルドガイド](./docs/build.md) | macOS・Windows・Linux・iOS・Android のビルドとテストパッケージ |
| [高度な使い方](./docs/usage.md) | Tailscale・画面分割・MCP・Skydive |
| [リモートターミナル MCP](./docs/terminal-mcp.md) | 対象 PC / SSH の選択、設定例、権限取り消し |
| [ライブマイク](./docs/live-microphone.md) | クロスデバイス音声入力と権限設定 |

## ライセンス

SnowRemote の独自コードは [Limited Redistribution License (SuInk)](./LICENSE) の下で提供されます。非商用の個人利用・改変・セルフデプロイは許可されますが、改変版の公開再配布は禁止されています。第 5 条（NO CLAUDE）により Anthropic および関連法人への許諾は除外されますが、一般ユーザーが許可された目的で Claude や Claude Code を利用することは引き続き可能です。

[サードパーティコンポーネントとライセンス](./THIRD_PARTY_NOTICES.md)
