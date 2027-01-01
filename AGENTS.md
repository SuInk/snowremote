# SnowRemote 仓库维护约定

开发环境、目录和验证命令见[贡献指南](./CONTRIBUTING.md)。本仓库维护跨平台客户端，外部服务的实现单独维护。

## 开发与验证

- 先看工作区、目标分支和远端进度。已有未提交改动时，用独立 worktree 从目标提交开发或打包，保留原目录。记录基线 SHA，提交前检查差异，只提交本次改动。
- 同一个 PR 更新后可取消旧检查，不同 PR 的检查互不取消。合并后的打包按分支排队。失败或取消后，已上传的包保留三天，优先重试失败任务。

- 修改界面时检查中英文显示。桌面端翻译见 [locales/en.json](./internal/uiapp/locales/en.json)。中英文自述文件和贡献指南分别维护。
- 改动连接、配对和会话逻辑时，说明控制端与被控端的版本兼容性。测试数据使用虚构的设备名和账号，日志与截图去除敏感信息。
- 按改动范围验证。Go 检查用 `make check`，同时验证两个移动端构建用 `make check-all`。提交说明写明实际验证的平台和未覆盖的情况。

## 发布

- 全平台发布先读[发版指南](./docs/releasing.md)。默认以上一正式版末位加一，例如 1.0.4 → 1.0.5。普通开发无需改版本或打标签。
- 先启动 iOS 双版本构建。对 TestFlight 最新已开放外测的版本递增 build，再对新版本分配新 build。同一提交、同一应用、两个独立归档。两份都上传并在同一轮提交外测审核，分别记录结果。
- macOS、Windows、Linux、Android 和新版本侧载 IPA 并行准备，校验齐全后一起发布，无需等待 Apple 审核。核对签名源、公开镜像、官网、更新清单和实际下载。
- [打包工作流](./.github/workflows/package.yml) 在 main 生成 Canary，Beta 和 RC 标签按工作流核对版本。正式签名包通过[同步工作流](./.github/workflows/sync-stable.yml)导入。
- 改动测试包名称、架构或格式时，同步检查 [打包脚本](./scripts/package-ci.sh)、[发布清单](./scripts/release-manifest.py) 和[构建指南](./docs/build.md)。运行 `python3 scripts/test_release_manifest.py` 检查平台映射、下载地址与校验逻辑。
- 本仓库的测试包与正式版更新渠道分开。避免将测试包接入正式更新源或在测试打包中引入正式签名密钥。
