# 参与 AnyRemote

欢迎提交使用反馈、问题复现步骤和改进建议。涉及未授权控制、隐私泄露或更新异常的报告，请先看[安全报告说明](SECURITY.md)。

## 提交问题

注明两端的系统、版本和连接方式，以及问题发生在发现设备、关联、授权还是远控过程中。请附上最短的复现步骤和预期结果，隐去终端内容、设备编号、配对码、域名、IP 和个人信息。

## 本地开发

Go 版本以 [go.mod](go.mod) 为准。桌面界面位于 `internal/uiapp`，被控服务位于 `internal/host`，手机端共享逻辑位于 `mobilecore`。iOS 和 Android 的界面分别在 `ios` 和 `android`。

在 macOS 或 Linux 的项目根目录运行以下命令。

```sh
go version
go mod download
make build
CGO_ENABLED=0 go test -short ./...
```

- 只改一个包时，先运行该包的测试。提交前用 `make check` 执行三平台编译、静态检查和本机测试。
- iOS 模拟器使用 `make ios-sim`，需要 Xcode 和 iOS SDK。真机请使用自己的签名团队与标识。
- Android 调试包使用 `./scripts/build-android.sh build`，需要 JDK 17、Android SDK 36 和 NDK。脚本会先生成 Go 核心。
- 本地验证设备组时，按[部署说明](docs/device-groups.md)启动独立协调服务。请仅使用自己的测试设备和隔离配置目录。

`make build-app` 会在本机安装应用，发布脚本可能签名、上传构建产物或部署网站。普通开发无需运行发布脚本、配置生产凭据或上传测试数据。

## 代码变更

请先阅读 [LICENSE](LICENSE)。请特别注意第 5 条对 Anthropic 等主体的授权排除。当前许可限制公开发布修改版，提交公开代码补丁前请先向维护者确认授权。获得授权后，每次变更集中解决一个问题，说明可见行为、测试结果和兼容性影响。修改连接、授权或数据采集时，请同时说明对已有设备和隐私设置的影响。

## 移动端同步

新增或修改手机功能时，请同时检查 iOS 与 Android 的入口、权限、失败恢复和后台行为。优先在 `mobilecore` 共享连接和协议逻辑。登录、安装更新和通知使用各自平台的系统接口。

运行 `python3 scripts/check-mobile-parity.py` 检查 iOS 使用的共享接口、事件和错误码在 Android 中是否有对应调用。这个检查按源码名称匹配，无法验证按钮是否可见、参数是否一致。请在两端分别验证实际操作，并在 PR 中记录测试结果。
