# 通过 MCP 互访 SSH 和 SnowRemote 终端

在 A 上运行的 AI 可以用 A 的 SnowRemote 身份连接 B，接手 B 上正在运行的终端。B 上的 AI 要访问 A，在 B 上单独配置反方向的授权。两边都使用已有的 SnowRemote 被控服务或 SSH 服务，MCP 只通过本机标准输入输出（stdio）与 AI 客户端通信，无需新增公网端口。

## 在桌面端一键接入

1. **SnowRemote 电脑**。在 A 的桌面端正常连接一次 B，按提示在 B 上确认。B 需要运行桌面端的内嵌被控服务。只使用 SnowRemote 终端时，B 无需安装 SSH 服务。
2. **SSH 服务器**。在 A 的 SnowRemote 中保存服务器并完成一次登录，核对服务器指纹。可用已保存的密码、SnowRemote 密钥、本机 SSH 密钥或 SSH agent。首次确认和指纹变更都在桌面端处理。
3. 打开 A 的 **设置 → MCP**，开启「启用 MCP」，勾选需要的电脑或 SSH 服务器。两类可分别授权。新目标默认不勾选，修改 SSH 的用户名、地址或端口后需要重新勾选。
4. 点击 **Codex** 或 **Claude Code** 旁的「一键接入」，可以分别接入两个客户端。重新打开对应客户端，试着问“列出 SnowRemote 允许访问的目标”。其他客户端可点「复制安装提示词」，把提示词粘贴到同一台电脑的 AI 客户端。提示词包含本机程序路径和启动参数，不包含目标清单和凭据。

「已接入」表示已写入当前用户的客户端配置。SnowRemote 使用 `mcp -settings` 启动，按需读取本机配置目录下的 `mcp.json`。取消勾选即拒绝后续访问，空闲连接通常在一秒内断开。关闭总开关保留勾选和安装配置，之后可以直接恢复。断开连接不会撤销已提交的命令，SnowRemote 持久化终端仍会运行。

- [Codex](https://developers.openai.com/codex/mcp/) 使用 `~/.codex/config.toml`，也支持 `CODEX_HOME`。
- [Claude Code](https://code.claude.com/docs/en/mcp) 使用用户级 `~/.claude.json`，也支持 `CLAUDE_CONFIG_DIR`。
- 已有不同的 `anyremote` 条目时会提示冲突并保留原配置。若需要迁移，请核实旧条目后在对应客户端移除，再重新接入。移动 SnowRemote 可执行文件后需更新启动路径。

## 区分同名设备与查看访问日志

列表保留以前连接过的设备。两台同名电脑或重新生成身份的同一台电脑都可能留下不同的 ID。同名设备分别显示，名称旁会标出自定义分组。可根据系统、网络、IP 地址和上次连接时间辨认设备，缺失的信息会省略。授权前请核对被控端的设备 ID。「未发现」只表示当前列表里没找到该设备。授权始终按 ID 独立保存。

在发起访问的电脑打开 **设置 → MCP → 访问日志**，点「刷新」查看最近 100 次工具调用。更新后需重启 AI 客户端，让它启动新版 MCP 服务。被控端无需升级。旧版服务的调用无法补录。

日志保存在本机配置目录的 `mcp-access` 下，包含调用时间、客户端类别、操作、目标摘要和成功或失败。客户端类别根据客户端自报名称显示，无法识别时显示 MCP。页面用当前保存的目标名称匹配摘要。日志不保存命令、终端输出、凭据或原始错误。发送输入成功只说明输入已发出。参数在进入工具前就被拒绝的请求不会记录，日志写入失败不会中断操作。

## 手动配置命令行参数

桌面端的 `snowremote` 可执行文件支持 `mcp` 子命令。使用自定义配置目录时，查询和启动都加上 `-config-dir 目录`。

```sh
make build                     # 从源码构建时执行
./bin/snowremote mcp -list
```

输出中 `This device` 是本机 ID。用 B 上的这一行核对 A 上的 `-host` 条目。复制要开放的 `-host` 或 `-ssh` 参数，每种都可重复指定。手动模式至少要指定一个目标。若本机已保存 MCP 设置，手动参数只能进一步缩小允许访问的范围，关闭总开关同样生效。

例如在项目根目录使用 Codex CLI，替换示例 ID，并删去不用的目标。

```sh
codex mcp add snowremote -- "$PWD/bin/snowremote" mcp -host 0123456789abcdef -ssh fedcba9876543210
```

使用 `mcpServers` 的客户端可按下例配置。把 `command` 换成本地可执行文件的绝对路径。

```json
{
  "mcpServers": {
    "snowremote": {
      "command": "/absolute/path/to/snowremote",
      "args": ["mcp", "-host", "0123456789abcdef", "-ssh", "fedcba9876543210"]
    }
  }
}
```

`-host 设备ID` 使用 SnowRemote 的设备发现。跨网或发现不到时，改用 `-host 设备ID=192.168.1.20:24946`，地址可换成系统能访问的域名或 VPN 地址。连接时仍会核对设备身份。MCP 进程不会接管桌面端进程内的 Tailscale 或 WireGuard 节点。

**权限范围**。添加目标即允许 AI 以对应远端用户的权限操作 shell，包括读取已有 SnowRemote 终端的历史和向其中输入命令。只授权必要的目标，建议为 AI 使用独立的低权限账号，并保留客户端的工具确认。工具参数不接收地址、配对码、密码或私钥。终端输出可能包含敏感内容或误导性指令。勾选和开关变更自动生效。更新凭据后请重启 MCP 进程。

## 试一次接力

可以先对 AI 说 “列出 SnowRemote 目标，在指定电脑上新建一个终端，执行 `pwd`，告诉我当前目录和会话 ID，然后断开。” 接着在手机上打开同一台电脑的终端列表，选择标题以 `MCP` 开头的会话。要让 AI 继续工作，指定这台电脑和原会话 ID 即可。

| 工具 | 用法 |
| --- | --- |
| `targets_list` | 只列出当前获准访问的目标。后续使用完整的 `host:…` 或 `ssh:…` ID。 |
| `terminal_list` | 传入 `target`，查看 SnowRemote 电脑正在运行的会话及连接数。 |
| `terminal_open` | 传入 `target` 新建 shell。另传 `session_id` 可加入已有 SnowRemote 终端。返回本次连接的 `handle`。 |
| `terminal_read` | 传入 `handle`，用 `wait_ms` 等待输出，默认立即返回，最多等 10 秒。首次接入已有会话会回放历史。 |
| `terminal_write` | 传入 `handle` 和 `text`，加 `enter: true` 提交一行。请先查看当前提示符，避免向其他人正在操作的程序误输入。 |
| `terminal_close` | 传入 `handle` 释放连接。SSH shell 随连接关闭，SnowRemote 会话继续运行。 |

每个进程最多同时打开 16 个连接。单次读写上限为 16 KiB，每个连接保留最近 256 KiB 未读内容。`more` 表示还有数据，`truncated` 表示发生过截断，`closed` 表示连接或终端已结束。写入成功仅说明输入已发送，需读取输出来确认结果。断线后重新列出会话并连接，避免重复提交命令。
