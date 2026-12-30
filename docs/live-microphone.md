# 说话：把手机当电脑的麦克风

> 这个功能暂时隐藏。恢复时把 `internal/platform/platform.go` 里的 `OfferMicrophone` 改成 `true`，再把本页放回 README。

更新手机和电脑上的 SnowRemote。手机连接电脑，进入远程画面，点工具栏「说话」，确认「开始说话」并允许麦克风权限。Skydive 也可以使用控制栏的波形按钮。手机红色传音栏会显示电脑返回的接收方式。

| 电脑环境 | 如何收听 |
| --- | --- |
| Linux 桌面 | 以桌面登录用户运行 SnowRemote。开始说话后在应用中选择 **AnyRemote Mic**。停止时设备自动移除。支持已有的 PipeWire 和带 `module-pipe-source` 的 PulseAudio。 |
| Windows 系统麦克风 | 在 SnowRemote 的「设置 → 设备连接 → 手机麦克风设备」中点「安装驱动…」。已有标准 VB-CABLE 时可直接在应用里选 **CABLE Output**。 |
| Windows 无虚拟音频线 | 直接向当前 Windows 账户的本机命名管道 `\\.\pipe\AnyRemoteMic` 提供实时 WAV 流。适用于支持流式音频的 Agent。只接受系统麦克风的应用需要已有的虚拟音频设备。 |
| macOS | 首次使用在 SnowRemote「设置 → 设备连接 → AnyRemote Mic → 安装插件…」中授权，重启 Mac。之后说话时系统会自动用 **AnyRemote Mic**；应用里单独指定过麦克风的，要改成它。插件随应用提供。 |

应用需要打开语音模式，例如 Skydive 的 Start Voice。只接收文字的接口无法收听。请保持日常使用的扬声器输出。在 Mac 上，说话期间 SnowRemote 会把系统的默认麦克风切到 AnyRemote Mic，停下就切回原来的，跟随系统设置的应用不用另外选麦克风。其他系统上不改默认输入，任何系统上都不改默认输出，也不会在找不到指定设备时把声音播放到扬声器。附近的 iPhone 还可以直接使用 [Apple 连续互通](https://support.apple.com/zh-cn/guide/mac-help/mchl77879b8a/mac)，在 Mac 应用中选择那台 iPhone 即可，无需安装插件，也不用点「说话」。

**传音与停止**　锁屏或切换应用时可继续传音。点「停止传音」或退出远程画面即可结束，断线或连续 4 秒没有音频时电脑会释放接收端。停止传音和停止 Agent 任务是两个独立操作。SnowRemote 通过加密连接传输单声道 PCM，不转写、不保存录音、不模拟键盘输入。工具栏「听写」是独立的语音转文字功能。

同一时间只允许一台手机向电脑传音。所有有权限读取该设备或管道的应用都可能听到声音，接收应用如何处理音频由该应用决定。

## Windows 虚拟麦克风

Windows 桌面安装版和便携版内置 [VB-Audio 的 VB-CABLE 标准版](https://www.vb-cable.com/)原包。VB-CABLE 是捐赠软件，欢迎到官网支持作者。专业环境分发前请查阅 [VB-Audio 授权条款](https://vb-audio.com/Services/licensing.htm)。

1. 在电脑上点击「安装驱动…」后，SnowRemote 会核对内置原包和安装程序签名。确认 Windows 管理员授权，在 VB-Audio 窗口中点击 **Install Driver**。完成后保存工作并重启电脑。手机传音不会自动触发安装。
2. 在 Windows「设置 → 系统 → 声音」中确认日常扬声器仍是默认输出。连接电脑后在手机上点「说话」。SnowRemote 会将声音写入 **CABLE Input**，请在需要收听的应用中选择 **CABLE Output** 作为麦克风。
3. 如要移除驱动，先停止传音并切换回日常麦克风，在 Windows「已安装的应用」中卸载 VB-CABLE，然后重启。卸载 SnowRemote 不会自动删除其他应用可能共用的音频驱动。

**检查收音设备**　在「手机麦克风设备」中点「重新检测」。检测只读取音频设备名称，不会录音或播放声音。缺少 CABLE Input 时检查播放设备，缺少 CABLE Output 时检查录音设备。设备重名或编号不匹配时，只保留一对同编号且使用原名的设备处于启用状态。调整后请停止传音，再重新点「说话」，确认手机显示 **CABLE Output**。

如果手机显示「Windows 本机管道」，可在电脑设置页点「复制地址」，让支持流式 WAV 的本机程序读取。只接收系统麦克风的应用需要先启用虚拟音频设备。

开发构建使用 `make build-windows-app`，或在仓库根目录先运行 `go run ./internal/winmic/cmd/prepare` 再构建桌面程序。构建工具从 VB-Audio 官方地址获取标准原包，校验固定 SHA-256。已缓存原包时可离线构建。未预备原包的源码构建不会显示安装入口。Windows 命令行被控端不携带安装器。

## Windows 本机管道

手机显示「Windows 本机管道」后，支持流式 WAV 输入的程序可用二进制模式打开 `\\.\pipe\AnyRemoteMic`。每个读取端从连接时开始收音，前 44 字节为 RIFF/WAVE 头，长度字段为 `0xffffffff`，之后为单声道 PCM16 小端音频。采样率从 WAV 头读取。停止时连接关闭，下次开启需要重新打开管道。最多同时接入 16 个读取端，读取过慢时会丢弃积压帧。不开放 TCP 端口。

## macOS 插件管理

**卸载插件**时先停止传音并切换回其他麦克风。在 Finder 中按 ⇧⌘G 前往 `/Library/Audio/Plug-Ins/HAL/`，仅将 `AnyRemoteMic.driver` 移到废纸篓，然后重启 Mac。删除 SnowRemote.app 不会移除已安装的系统插件。

**开发测试**时，`make build-app-libs` 会一并构建 [Core Audio 插件](https://developer.apple.com/documentation/coreaudio/creating-an-audio-server-driver-plug-in)和内置安装包。运行 `./scripts/test-mac-mic.sh` 可在未安装驱动的情况下验证插件加载及多路读取。默认开发构建使用临时签名，安装包未签名。对外分发时可通过 `MIC_DRIVER_SIGN_IDENTITY` 和 `MIC_INSTALLER_SIGN_IDENTITY` 分别指定驱动和安装包签名身份，另行完成公证。
