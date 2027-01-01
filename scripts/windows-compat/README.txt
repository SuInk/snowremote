SnowRemote Windows 7 SP1 便携测试版 / Portable test build

解压后双击 SnowRemote.exe。386 为 32 位（需要 SSE2），amd64 为 64 位。
图形版已内置被控服务。仅在需要单独运行被控端时使用 snowremoted.exe。
兼容版不自动更新。旧系统没有 ConPTY，32 位采集使用 GDI 和 JPEG，不支持内置终端。
建议在隔离环境测试，暂未验证所有驱动、管理员控制及登录功能。

Extract all files and run SnowRemote.exe. Use 386 for x86 (SSE2) or amd64 for x64.
The GUI includes the host. Run snowremoted.exe only for standalone hosting.
Unsigned test build without automatic updates. Windows 7 lacks ConPTY. The x86 build has no terminal.
