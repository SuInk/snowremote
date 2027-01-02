# 从源码构建 SnowRemote

在仓库根目录运行下面的命令。Go 版本见 [go.mod](../go.mod)。桌面版已内置被控服务。

桌面端基于 Go + [MyGo](https://github.com/egoist/mygo)（原生 GPU 直绘，零 WebView）+ `pion/webrtc` + 无 CGO (`purego`) 原生桥接；iPhone 端为原生 SwiftUI（`ios/`），Android 端为原生 Compose（`android/`），移动端核心复用 Go 代码（`mobilecore/`）。

```sh
make build        # 编译本机客户端 snowremote
make test         # 运行 internal 下的 Go 测试
make check        # 三平台交叉编译与 vet，在本机运行全量 Go 测试
make check-all    # make check + 编译 iOS 模拟器版 & Android 调试版（需 Xcode 与 Android SDK）
./bin/snowremote  # 启动本机桌面客户端（默认内嵌本机被控服务）
```

## 打包队列与重试

不同 PR 的 Go 检查可并行，同一个 PR 推送新提交时会取消旧检查。合入主分支后，打包按分支排队，从确定 Canary 版本号到发布串行执行，避免后一次合并取消前一轮打包。不同标签的打包独立运行。

GitHub Actions 的 Package clients 会将各平台上传的临时包保留三天。若某个平台构建失败、排队超时或任务被取消，可在临时包到期前选择 **Re-run failed jobs**，复用同一次运行中已成功上传的包。重试只替换重新构建的平台。若包已过期或缺失，选择 **Re-run all jobs**。全部平台校验通过后才会发布。

## 正式版自动同步

[Sync signed stable release](../.github/workflows/sync-stable.yml) 每小时第 12、42 分钟检查一次 `SuInk/anyremote-releases` 的最新正式版，也可在 Actions 手动运行。签名发布仍在原渠道完成，以便旧客户端继续升级。同步任务无需私钥。它只导入高于本仓库 Latest 的正式版，跳过预发布和已发布版本。

任务校验 GitHub 摘要、`SHA256SUMS`、六个平台架构的更新包签名和 Android 正式签名，改写下载地址并生成 `latest.json`。上传草稿后再次核对所有附件，全部一致才发布为 [Latest](https://github.com/SuInk/snowremote/releases/latest)。已有草稿可重跑补齐，摘要冲突时请检查草稿。同步标签记录官方发布时主分支的快照，安装包来自原签名发布，未从标签重新编译。

正式版附件包含 10 个常规安装包、两份 Win7 安装测试包和 `latest.json`，支持通过 `releases/latest/download/` 永久直链下载。GitHub 另附两份源码。正式版和预览版的 `SHA256SUMS` 仅用于构建时校验，下载后可用 `jq -r '.releases[0].assets[] | "\(.sha256)  \(.name)"' latest.json | shasum -a 256 -c -` 核验同目录下的常规安装包。

- 新桌面客户端从 `releases/latest/download/latest.json` 的 `releases[0].updates[系统-架构]` 读取对应的 MyGo 更新清单。签名压缩包与增量包按版本存入同仓库的 `desktop-updates` 预发布页，同名内容不同会停止发布。测试通道优先查询固定的 `canary` 签名清单，缺失时读取正式版。带编号的 Canary、Beta 和 RC 仅供手动下载。
- Android 读取同一仓库的 `releases/latest/download/latest.json`，按设备架构匹配 `packages` 中的正式版 APK（如 `snowremote-android-arm64.apk`）并核对 SHA-256。iOS 的 App Store 和 TestFlight 流程保持不变。
- 本地检查需要 Python 3、`cryptography`、GitHub CLI 和含 Build Tools 的 `ANDROID_HOME`。运行 `python3 scripts/test_sync_stable.py` 和 `python3 scripts/test_release_manifest.py`。运行 `python3 scripts/sync_stable.py` 可预检待同步版本，默认不上传。

## Windows 安装包与 Win7 兼容版

在 macOS 或 Linux 上安装 Go、Git、Python 3.9+ 和 NSIS 后运行 `make build-windows-app`。它生成 x64、ARM64 安装包和以下两个 Win7 SP1 安装测试包。只构建 Win7 时运行 `make build-windows-compat`，同样需要 NSIS。CI 使用 `./scripts/package-ci.sh windows <空目录>` 归集四个文件并校验 SHA-256。

| 文件（位于 `dist/windows-compat/`） | 系统 |
| --- | --- |
| `snowremote-windows-win7-386-<版本>.exe` | 32 位 x86，要求 SSE2 |
| `snowremote-windows-win7-amd64-<版本>.exe` | 64 位 x64 |

GitHub 发布时将上述两个文件重命名为 `snowremote-windows-win7-386.exe` 和 `snowremote-windows-win7-amd64.exe`。正式版 RPM 的公开文件名为 `snowremote-linux-amd64.rpm` 和 `snowremote-linux-arm64.rpm`，包内仍使用 RPM 原生架构名。

两包共用 `cmd/snowremote`、`cmd/snowremoted`、MyGo 构建命令和 `mygo.json` 版本。点击安装后自动打开。首次启动默认注册登录自启，使用「设置 → 通用 → 启动和语言」管理自启和托盘。请先从托盘退出旧版。测试包不注册自动更新。清单用 win7 区分 Windows 10/11 的同架构 EXE。Win7 使用 GDI 采集，不支持 ConPTY。32 位默认使用 JPEG，不支持内置终端和虚拟显示驱动。

[构建脚本](../scripts/windows-compat/build.py) 在临时目录应用 [Go 1.27.5 兼容补丁](https://github.com/XTLS/go-win7/blob/build/go-1-27.diff)，重建链接器。仅 386 使用 MyGo v0.10.0 的 Win32 参数和回调适配，其他架构保留上游实现。升级依赖时需重新核对两个补丁和版本检查，在两种架构的虚拟机上分别验证启动、菜单、画面和输入。

## macOS 发布签名与公证

本机执行 `./scripts/package-ci.sh macos "$PWD/dist/signed"`，输出目录需要为空。脚本自动选用钥匙串里唯一有效的 Developer ID Application。存在多张证书时，用 `MACOS_SIGN_IDENTITY` 指定证书全名或 SHA-1 指纹。

主分支构建临时签名的 macOS 预览包。推送与 `mygo.json` 基础版本匹配的 Beta 或 RC 标签时，独立的 macOS 任务使用 GitHub 环境 `macos-release`。该环境仅允许发布标签，保存加密凭据 `MACOS_CERT_P12_BASE64`、`MACOS_CERT_PASSWORD` 和变量 `MACOS_CERT_SHA256`（大写十六进制，无分隔符）。更换证书时同步更新这三项。凭据缺失、证书不匹配或签名校验失败会中止发布。

macOS 版本标签打包时，脚本还会核对两个架构的应用标识和开发团队。更换同一团队的证书无需修改这项检查。如果要迁移团队或应用标识，请先验证旧版升级后的录屏与控制权限，并准备重新授权指引。

在同一受限环境中配置 `APPLE_ID`、`APPLE_TEAM_ID` 和 `APPLE_APP_PASSWORD` 三项机密。发布任务将凭据写入临时钥匙串，任务结束时清理。更新 App 专用密码时，需同步更新本机钥匙串和环境机密。

首次发布前，在本机运行以下命令，按提示输入开发者 Apple 账户、团队 ID 和 [App 专用密码](https://support.apple.com/zh-cn/102654)。凭据保存在钥匙串中，配置名称与 `mygo.json` 一致。

```sh
xcrun notarytool store-credentials SnowRemote-Notary
./scripts/check-macos-notary.sh
```

发布时，MyGo 先提交签名后的应用，通过公证并附加票据后再制作磁盘映像。磁盘映像也会单独签名和公证。脚本对两个架构的应用和磁盘映像分别验证票据，任一步失败都会中止发布。日常开发构建无需公证。

## Android 调试版

准备 JDK 17、Android SDK、NDK 和 gomobile。在仓库根目录运行以下命令，生成移动共享库和调试 APK，不会自动安装到手机。

```sh
./scripts/build-android.sh build
(cd android && ./gradlew :app:testDebugUnitTest)
```

## iPhone 原生版构建

`mobilecore/` 通过 `gomobile` 打包为 `ios/Frameworks/Mobilecore.xcframework`，脚本在 Go 代码有变更时会自动重建：

```sh
make ios-sim                            # 编译模拟器版
make install-iphone                     # 编译、签名并安装到已连接的 iPhone
make build-ios-ipa                      # 新应用 com.snowremote.app
./scripts/build-ios-native.sh release-legacy  # 原测试组 net.0oq.anyremote
./scripts/build-ios-native.sh sideload  # 仅生成侧载包，无需 Apple 签名证书
```

- TestFlight 使用 `dist/snowremote-appstore.ipa`（新 ID）或 `dist/snowremote-legacy-appstore.ipa`（旧 ID）。两个包都显示 SnowRemote，各自上传到对应的 App Store Connect 记录。无 `-appstore` 后缀的 IPA 只供重签侧载。
- 同一版本重新提审可用 `IOS_BUILD_NUMBER=2025 make build-ios-ipa` 指定更高构建号。旧 ID 的打包命令也接受该变量。
- TestFlight 应用内提醒由服务后台管理。部署包含该功能的服务端和 iOS 版后，等新构建对官网链接对应的公开测试组开放，再到「后台 → TestFlight」填写版本号、构建号、最低系统版本和实际到期时间，点「发布提醒」。上传或打包不会自动发布提醒。替换、撤回和到期在客户端下次检查时生效。
- 测试版从 `GET /v1/updates/testflight` 读取最新一条有效提醒，先按版本号、再按构建号比较，跳过只影响这一个构建。正式版继续查询 App Store。
- 迁移期间先让原测试组更新到带迁移卡片的构建。新 ID 等待外测审核时，保持 `website/src/site.ts` 的 `SNOWREMOTE_INVITE_CODE` 为 `null`，保留原邀请入口。核对账号服务允许两个 Apple 登录客户端 ID，并在新应用上实测登录、配对和连接。
- 新测试组通过审核且公开链接能安装后，将 `SNOWREMOTE_INVITE_CODE` 设为新链接 `/join/` 后的八位邀请码并部署官网。确认 `https://snowremote.com/download/testflight.json` 返回新码。官网与旧版迁移卡片共用此开关，不需要重新打包。旧版在前台自动检查（成功后间隔六小时），也可以在设置中手动检查。关闭卡片后，设置仍保留入口。回退时清空新码为 `null` 并重新部署，客户端下次检查会撤下卡片。
- 后台的版本提醒只有一个发布位。切换时先撤下旧提醒，再按新测试组的实际可用版本发布。未升级到带迁移卡片构建的用户仍使用原链接，可通过 iOS 公告另行告知。
- 每次提交 TestFlight 时，核对 [加密实现](crypto-review.md)、第三方依赖和分发地区。当前按 0.2.18 使用标准加密且暂不在法国分发的问卷结果，在 `ios/Info.plist` 中设置 `ITSAppUsesNonExemptEncryption` 为 `false`。加密实现、豁免条件或法国分发计划变化时，重新核对 [Apple 出口合规要求](https://developer.apple.com/help/app-store-connect/manage-app-information/overview-of-export-compliance/)。上传后检查构建状态，补齐待处理的声明。

## 官网

在 `website/` 目录使用 Node.js 22 和 npm 安装锁定的依赖，然后运行类型检查与构建。构建过程中会尝试刷新正式版下载信息。

```sh
cd website
npm ci
npm run typecheck
npm run build
```

[返回首页](../README.md) · [贡献指南](../CONTRIBUTING.md)
