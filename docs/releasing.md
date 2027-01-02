# SnowRemote 全平台发版指南

## 1. 确定源码与版本

1. 查看 `git status -sb`、`git fetch origin main` 和待合并 PR。选定通过检查的提交，记录完整 SHA。在空目录用 `git worktree add --detach "$RELEASE_DIR/src" "$SHA"` 准备源码。所有平台、双份 iOS 归档和说明都以这个提交为准。
2. 核对 `gh release view -R SuInk/anyremote-releases`、`gh release view -R SuInk/snowremote` 和[官网清单](https://snowremote.com/download/releases.json)。如有未同步正式版，先查明差异。默认以最新正式版的第三段加一，例如 1.0.4 → 1.0.5。排除预发布、草稿和本地历史配置，检查目标标签是否已占用。
3. 在隔离的发布副本设置 `mygo.json` 版本，核对更新公钥和发布源。Android 的 versionCode、iOS 的构建号分别检查。不要把发布密钥、证书、签名配置或私人日志提交入库。
4. 按[贡献指南](../CONTRIBUTING.md)做开发验证。运行 `make check`、`python3 scripts/check-mobile-parity.py`、`python3 scripts/test_release_manifest.py` 和 `python3 scripts/test_sync_stable.py`。准备好 Android SDK、JDK、Python cryptography，检查跳过的测试。双移动端开发验证用 `make check-all`。发布还需真实签名构建。

## 2. 先启动 TestFlight 双版本

在 App Store Connect 选中 SnowRemote（`com.snowremote.app`），查看目标外部测试组中实际处于测试中的最新版本。另查全部上传记录，包括处理、审核和过期的 build。

| 归档 | 营销版本 | 构建号 |
| --- | --- | --- |
| 现有外测版 | 保持最新已对外开放的版本 | 高于该版本已上传的最大 build |
| 新版 | 本轮目标版本 | 使用未占用的新 build，已上传过则继续加一 |

两个归档使用相同代码和 Bundle ID。不要把旧应用 ID 当成旧版本。若两个营销版本恰好相同，先确认下一条新版本线，避免重复提交。把版本与 build 对应关系写进发布记录。

分别设置下列变量运行两次。每次使用独立输出目录，共用工作区时顺序构建，避免写入同一个 Framework 或 DerivedData。

```sh
out="$RELEASE_DIR/tf-$version-$build"
mkdir -p "$out"
ANYREMOTE_VERSION="$version" IOS_BUILD_NUMBER="$build" \
  ./scripts/build-ios-native.sh release "$out/snowremote.ipa"
python3 scripts/verify-ios-ipa.py "$out/snowremote-appstore.ipa" appstore "$version" "$build"
python3 scripts/verify-ios-ipa.py "$out/snowremote.ipa" sideload "$version" "$build"
```

- 用 Transporter 上传两份已验证的 `-appstore.ipa`。也可用 Xcode 保留两个独立 xcarchive，再分别上传。脚本的本地导出不会提交审核。
- 测试说明面向现有用户。用一两句自然、简短的话介绍可感知的变化和建议体验的操作。省去内部术语、工单、构建流水、审核安排和宣传口号。不同语言分别撰写。
- 处理完成后核对版本、构建号、测试说明、加密合规和目标组。把两个 build 分别加入对应外测组，在同一轮提交 Beta App Review。若一条已在审，保留现有审核并记录待办。若 Apple 直接允许测试，记录实际状态。参考 [Apple 外部测试指南](https://developer.apple.com/help/app-store-connect/test-a-beta-version/invite-external-testers/)。
- 分开记录上传成功、处理完成、已提交、审核中、可外测。仅在公开邀请链接可安装对应版本后更新外测提示。外测授权不包含提交 App Store 正式上架。

## 3. 其他平台并行构建，统一发布

启动 iOS 后即可用同一提交的独立副本并行打包。使用维护者签名环境，参考[构建指南](build.md)。若签名发布脚本只存在于维护环境，先核对脚本路径与配置。公开仓库的 CI 测试包不能用于正式更新。

- macOS 两种架构验证 Developer ID、应用和 DMG 公证票据、Gatekeeper。
- Windows x64 和 ARM64 核对安装器及更新包。在同一版本源码运行 `WIN7_SIGNED_RELEASE=1 make build-windows-compat`，将 `dist/windows-compat/` 中 Win7 SP1 的 386 和 amd64 两个带版本号的 EXE、两个更新归档和对应签名清单一起纳入签名源附件及 SHA256SUMS。使用现有桌面签名流程对 snowremote-<版本>-win7-<架构>.tar.gz 签名，生成 update-win7-<架构>.json。清单键为 win7-386、win7-amd64，不得使用普通 Windows 更新归档。
- Linux amd64 和 arm64 核对 DEB、RPM 与更新归档内容一致。
- Android 验证 APK 签名指纹与上版一致，核对包名、版本号和 ABI。iOS 只把新版本侧载 IPA 放进公开下载目录。
- 核对含 Win7 的八份桌面更新清单的版本、URL、大小、签名与归档。保留旧客户端需要的文件名和安装脚本。生成 SHA256SUMS 并逐项复核，确认无签名专用文件或 App Store IPA。

在 SuInk/anyremote-releases 创建正式版草稿。上传全部附件，逐项比对远端名称、大小和 SHA-256。确认版本未被占用、说明匹配本次改动后，一次性发布为 Latest，无需等 TestFlight 审核。已有草稿只补缺少的文件，遇到同名摘要冲突先查明原因。

## 4. 验证与交付

运行 `gh workflow run sync-stable.yml -R SuInk/snowremote --ref main` 或等待定时同步。确认公开 Latest、latest.json、含 Win7 的八份桌面更新和十个常规安装包及两个 Win7 安装包匹配。逐个平台检查官网实际下载、版本号、架构和校验值。核对 Win7 两份 EXE 的下载摘要，再将官网 WIN7_PREVIEW 更新为对应正式版号并验证两条直链。

记录提交、正式版链接、各平台验证、两条 TestFlight 进度和未覆盖场景。失败时保留签名包和日志，从失败步骤继续。CI 构建只复用同一运行 ID 的产物，缺失或过期时全量重跑。已公开的版本有误时递增版本修复，避免覆盖用户已下载的文件。

## GitHub 发布页与更新摘要

按 [AGENTS.md](../AGENTS.md) 的发布说明规则准备[版本文稿](../.github/release-notes/v1.0.5.md)。先合并文稿，再发布签名源。签名源正文继续供官网和应用内更新使用。公开 GitHub 页面由同步任务读取同名文稿生成，下载表取自正式包映射。没有独立文稿时，保留签名源正文并补充安装和升级指引。

在仓库根目录预览，替换为本次和上一正式版的标签。运行脚本需要安装 cryptography。

```sh
PYTHONPATH=scripts python3 -c 'import sync_stable as s; print(s.release_notes({"tag_name":"v1.0.5", "body":""}, "v1.0.4"))'
```

同步任务只为新建的正式版草稿生成说明。重试时核对已有草稿，已发布页面如需勘误，只修改说明并复核附件摘要，不重打标签或替换附件。
