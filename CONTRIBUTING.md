# 参与贡献

**简体中文** · [English](./CONTRIBUTING.en.md)

修复问题、改进文档、补充测试都很有帮助。涉及新平台、配对流程或协议兼容性的改动，建议先在 [Issues](https://github.com/SuInk/snowremote/issues) 说明使用场景和预期行为。

## 反馈问题

- 写明控制端和被控端的系统、应用版本、连接方式，以及复现步骤、预期结果和实际结果。
- 只附与问题有关的日志。遮住设备地址、账号、匹配码、连接码和令牌，检查截图里是否有私人窗口或终端输出。
- 涉及未授权访问、凭据泄露等安全问题时，请先私下联系维护者，避免公开复现细节。

## 找到代码

| 改动范围 | 入口 |
| --- | --- |
| 桌面界面与本机被控 | [界面](./internal/uiapp) · [被控端](./internal/host) · [系统适配](./internal/platform) |
| 连接和移动端共享逻辑 | [客户端连接](./internal/clientconn) · [移动端核心](./mobilecore) |
| 原生应用 | [iPhone 和 iPad](./ios) · [Android](./android) |
| 构建与发布 | [脚本](./scripts) · [工作流](./.github/workflows) |

本仓库包含客户端。账号、设备协调和中继等外部服务的服务端实现由其他仓库维护。

## 构建与验证

安装 [go.mod](./go.mod) 指定的 Go 版本和 Make，在仓库根目录运行以下命令。

```sh
make build
./bin/snowremote
```

按改动范围选择验证方式，详细环境要求见[构建指南](./docs/build.md)。

| 范围 | 验证方式 |
| --- | --- |
| Go | 用 `gofmt` 格式化改动的文件。可先运行 `CGO_ENABLED=0 go test ./internal/clientconn` 等相关包测试，再用 `make check` 交叉编译、静态检查并运行全量 Go 测试 |
| iPhone 和 iPad | 在装有 Xcode 的 Mac 上运行 `make ios-sim` |
| Android | 运行 `./scripts/build-android.sh build`，再运行 `(cd android && ./gradlew :app:testDebugUnitTest)` |
| 移动端共享核心 | 环境齐全时运行 `make check-all`，覆盖 Go 检查及两个移动端的编译 |
| 界面和文档 | 检查相关语言、窗口尺寸和链接。界面变化请附脱敏截图 |

## 提交改动

1. 先阅读[许可证](./LICENSE)，特别是第 3 条对公开传播修改版的限制。需要公开自己的修改分支时，请先取得作者授权。也可以先在问题报告中描述方案。
2. 以最新的 `main` 为基础，一个分支聚焦一个问题。行为变化时同步更新对应文档，中英文说明分别维护。
3. 向 `main` 提交合并请求。标题写明具体变化，正文首段说明原因和影响，随后列出验证命令、结果和未覆盖的平台。修复问题时请说明根因并尽量补充回归测试。
4. 发布说明会摘录提交正文的首段。普通改动无需修改版本号或推送版本标签。
