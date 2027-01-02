<div align="center">

# SnowRemote

[简体中文](./README.md) · [繁體中文](./README.zh-TW.md) · [English](./README.en.md) · **日本語** · [한국어](./README.ko.md) · [Français](./README.fr.md) · [Deutsch](./README.de.md) · [Nederlands](./README.nl.md) · [Español](./README.es.md)

**PC も AI も、いつでもポケットに。**

PC 画面をスマホに自動フィット、ピンチ拡大は不要。単一ウィンドウや常駐ターミナル、Claude Code・Codex を外出先から自在に操れます。<br />
20 以上の AI ツールへの音声入力、承認待ちの自動ピン留め、エージェント不要の SSH / VNC / RDP 接続に対応。

<sub>macOS · Windows · Linux · iPhone · iPad · Android</sub>

[![Release](https://img.shields.io/github/v/release/SuInk/snowremote?color=159f6c)](https://github.com/SuInk/snowremote/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.5%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Limited%20Redistribution-informational)](./LICENSE)

[公式サイト](https://snowremote.com/ja/) · [クイックスタート](#クイックスタート) · [リリース](https://github.com/SuInk/snowremote/releases/latest) · [ビルドガイド](./docs/build.md) · [更新履歴](https://snowremote.com/ja/#changelog)

</div>

<p align="center">
  <a href="./docs/assets/mac-devices.en.webp"><img src="./docs/assets/mac-devices.en.webp" width="76%" alt="Mac Studio の画面プレビュー、システム状態、実行中のターミナルを表示するデスクトップ版" /></a>
  <a href="./docs/assets/phone-terminal.en.webp"><img src="./docs/assets/phone-terminal.en.webp" width="22%" alt="スマホで Claude Code のテスト結果を確認して音声で返信" /></a>
</p>

## クイックスタート

### ① ダウンロードとインストール

ホスト PC と操作側（スマホまたは別の PC）に SnowRemote をインストールします。以下のリンクから [GitHub Releases](https://github.com/SuInk/snowremote/releases/latest) の最新安定版を直接ダウンロードできます：

| プラットフォーム | ダウンロード | 動作要件・補足 |
| --- | --- | --- |
| **macOS** | [Apple Silicon](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-arm64.dmg) · [Intel](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-macos-amd64.dmg) | macOS 13.0+；署名・公証済み、`Applications` へドラッグ |
| **Windows** | [x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-amd64.exe) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-arm64.exe) | Windows 10 / 11；インストーラーを実行し初回起動時はファイアウォールを許可 |
| **Windows 7（互換版）** | [64 ビット](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-amd64.exe) · [32 ビット](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-windows-win7-386.exe) | Windows 7 互換インストーラー；32 ビット版は内蔵ターミナル非対応、描画に遅延が出る場合があります |
| **Linux** | Ubuntu / Debian (`.deb`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.deb) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.deb)<br>Fedora / RHEL (`.rpm`)：[x64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-amd64.rpm) · [ARM64](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-linux-arm64.rpm) | X11 / Wayland 対応（GNOME・KDE など） |
| **Android** | [APK](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-android-arm64.apk) | Android 8.0+（ARM64）；正式署名版、そのまま上書き更新可能 |
| **iPhone / iPad** | [TestFlight](https://snowremote.com/download/ios) · [IPA](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) | iOS / iPadOS 18.0+；IPA はサイドロード署名が必要 |

<sub>デスクトップ版はクライアント・ホスト一体型でアプリ内自動更新に対応し、スマホ・タブレットは操作側として動作します。各インストーラーの SHA-256 は [`latest.json`](https://github.com/SuInk/snowremote/releases/latest/download/latest.json) で確認できます。</sub>

- **macOS の権限**：Mac をホストとして遠隔操作する場合は、初回起動時の案内に従って **システム設定 → プライバシーとセキュリティ** で「画面収録」と「アクセシビリティ」を許可してください。
- **Linux の導入とデスクトップ環境**：ダウンロード後にパッケージマネージャーで導入します（`sudo apt install ./snowremote-linux-*.deb` または `sudo dnf install ./snowremote-linux-*.rpm`）。X11 に対応し、Wayland ではログイン中のデスクトップセッション内でホストを起動します（GNOME / KDE Plasma はデスクトップポータル経由で共有、Sway は `grim` と `wtype` が必要）。詳細は [Wayland の要件とテスト範囲](./docs/wayland.md#english) を参照してください。
- **iOS サイドロード**：TestFlight を使わない場合は [IPA パッケージ](https://github.com/SuInk/snowremote/releases/latest/download/snowremote-ios-arm64.ipa) をダウンロードし、[AltStore](https://altstore.io/)・[SideStore](https://sidestore.io/)・[Sideloadly](https://sideloadly.io/) で署名導入できます。

### ② PC を見つけて承認

- **同じ Wi-Fi 内**：スマホの「PC」タブで自動検出された PC をタップします。スマホと PC に表示される 6 桁の確認コードが一致していることを確認し、PC 側のダイアログで「許可」をクリックすると接続されます（以降は自動で記憶されます）。
- **複数端末の自動信頼 / 外出先からの直接接続**：SnowRemote アカウントにログイン（同一アカウント端末を自動信頼）またはペアリングコードで連携できます。外部ネットワークからの直接接続には内蔵 **Tailscale**（複数アカウント・Headscale 対応）または **WireGuard** をご利用ください（直接接続・中継なし）。

> [!TIP]
> Tailscale や画面分割などの応用は [高度な使い方](./docs/usage.md) をご覧ください。

## できること

| シーン | 使い方 |
| --- | --- |
| スマホ画面に自動フィット、拡大操作不要 | PC デスクトップをスマホや iPad の縦横比率に自動変形（モニター未接続の Mac でも仮想画面を生成）し、終了時に自動復元。入力欄をタップするとスマホのキーボードが自動で開きます。 |
| 外出前に回した処理や AI をそのまま継続 | ホスト側ターミナルは 1 MiB リングバッファ付きで常駐し、一時的な回線断でも継続。Claude・Codex・Cursor など 20 以上の AI へ直接音声入力でき、「承認待ち・実行中」を最上部に表示します。 |
| 単体ウィンドウ表示や 2 台同時分割 | 特定のアプリウィンドウだけを配信したり、デスクトップ全体へ切り替えたり、2 台の PC を上下・左右に並べてタップした側へすぐ入力できます。 |
| Mac トラックパッドや Android での快適操作 | Mac トラックパッドの 2 本指スクロール・ピンチ拡大・ページスワイプに対応。Android から Windows 操作時はプライバシー黒画面（`Ctrl+Shift+F11` で解除）や[スマホのマイク共有](./docs/live-microphone.md)も利用可能。 |
| スマホで PC ゲームを操作 | モバイル側でゲーム視点モード、仮想スティック、カスタムフローティングキーとプリセット配置に対応。 |
| SnowRemote 未導入のサーバーも管理 | アドレスと認証情報だけで **SSH**（Linux のリソース監視付き）・**VNC**・**RDP** に直接接続でき、サーバー側への追加導入は不要です。 |
| ローカル開発サーバーの確認とファイル共有 | リモートの `localhost:3000` や `5173` を暗号化経路のまま手元のスマホブラウザへ転送。画像・ファイル送信やクリップボード双方向同期（画像の途中再開対応）もワンタップ。 |
| ローカル AI からリモートターミナルを安全に操作 | 「設定 → MCP」で許可する PC や SSH サーバーだけを選択し、ローカルのエージェントから履歴参照やコマンド実行を行えます。[権限ガイド](./docs/terminal-mcp.md) |

## 接続と無人運用

**外出先からの接続**：LAN 内で直接接続できる場合は LAN を優先し、外部ネットワークからは内蔵 **Tailscale** または **WireGuard** で直接接続します。手動接続の既定ポートは TCP `24946`、LAN 検出は mDNS（`_snowremote._tcp`）および UDP `24947`（旧版 `7891` 互換）です。

**回線断とロック画面**：デスクトップ操作側は自動再接続し、スマホはフォアグラウンド復帰時に再接続します。ホストとターミナルプロセスが稼働していれば元のセッションにそのまま戻れ、ロック画面もリモート画面内からログインパスワードで直接解除できます。

**再起動後の挙動**：上書き更新でも自動起動設定は保持されます。デスクトップ版および Windows タスクはユーザーサインイン後に起動し、Linux は既存の systemd ユーザーサービスを引き継ぎます。無人機を更新する前は予備の接続手段を確保してください。

**セキュリティ**：デバイス鍵とエンドツーエンド暗号化（**X25519 + ML-KEM-768 / mTLS 1.3**）で認証します。同一アカウントの端末は自動相互信頼され、LAN 上の新規端末は PC 側での明示的な承認が必要です。端末を紛失した場合は「デバイス接続」から速やかに削除してください。

**旧 AnyRemote からのアップグレード**：既存データを消さずにそのまま上書きインストールしてください（事前にログアウト・アンインストール・設定削除を行わないでください）。デバイスの信頼関係や設定は自動で引き継がれます。アップグレード完了後に接続を確認したら、旧 AnyRemote アプリをアンインストールしてください。

## 開発への参加

デスクトップ版は Go と [MyGo](https://github.com/egoist/mygo) で構築され、iOS（[SwiftUI](./ios/)）・Android（[Compose](./android/)）は [Go モバイルコア](./mobilecore/) を共有しています。リポジトリ直下で以下を実行するとデスクトップ版をビルドして起動できます：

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
| [Wayland リモート操作](./docs/wayland.md#english) | GNOME・KDE Plasma・Sway での Wayland 要件と設定 |

## ライセンス

SnowRemote の独自コードは [Limited Redistribution License (SuInk)](./LICENSE) の下で提供されます。非商用の個人利用・改変・セルフデプロイは許可されますが、改変版の公開再配布は禁止されています。第 5 条（NO CLAUDE）により Anthropic および関連法人への許諾は除外されますが、一般ユーザーが許可された目的で Claude や Claude Code を利用することは引き続き可能です。

[サードパーティコンポーネントとライセンス](./THIRD_PARTY_NOTICES.md)
