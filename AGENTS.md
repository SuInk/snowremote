# SnowRemote 仓库维护约定

开发环境、目录和验证命令见[贡献指南](./CONTRIBUTING.md)。本仓库维护跨平台客户端，外部服务的实现单独维护。

## 开发与验证

- 修改界面时检查中英文显示。桌面端翻译见 [locales/en.json](./internal/uiapp/locales/en.json)。中英文自述文件和贡献指南分别维护。
- 改动连接、配对和会话逻辑时，说明控制端与被控端的版本兼容性。测试数据使用虚构的设备名和账号，日志与截图去除敏感信息。
- 按改动范围验证。Go 检查用 `make check`，同时验证两个移动端构建用 `make check-all`。提交说明写明实际验证的平台和未覆盖的情况。

## 发布

- [打包工作流](./.github/workflows/package.yml) 在主分支构建测试包。只有推送与 [mygo.json](./mygo.json) 版本匹配的版本标签才会创建发布。普通改动无需改版本或打标签。
- 改动测试包名称、架构或格式时，同步检查 [打包脚本](./scripts/package-ci.sh)、[发布清单](./scripts/release-manifest.py) 和[构建指南](./docs/build.md)。运行 `python3 scripts/test_release_manifest.py` 检查平台映射、下载地址与校验逻辑。
- 本仓库的测试包与正式版更新渠道分开。避免将测试包接入正式更新源或在测试打包中引入正式签名密钥。
