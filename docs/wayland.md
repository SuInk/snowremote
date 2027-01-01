# Wayland 远程控制

在被控电脑已登录的图形桌面中启动新版 SnowRemote。控制端沿用现有协议。每次启动共享时，GNOME 和 KDE Plasma 会根据本机的系统策略决定是否显示授权提示。只支持一个活动共享会话和一块屏幕。

- GNOME 上选择要共享的显示器，打开「允许远程交互」。如果只授权观看，鼠标和键盘不可用。
- 中英文混合输入需要 `wl-clipboard`。GNOME 上请同时允许剪贴板访问。发送非 ASCII 文字时会临时粘贴，目标应用须支持 Ctrl+V。原剪贴板是图片、文件或富文本时不会覆盖它。KDE 会向 Klipper 标记临时文本不应保存，其他剪贴板管理器仍可能记录内容。GNOME 下不轮询剪贴板，以免打断键盘焦点。
- 不保证无人值守连接或远程解锁。默认 WSLg 桌面缺少相应协议。Sway 需安装 `grim` 和 `wtype`。终端和文件传输可独立使用。

Ubuntu 24.04 可在现有桌面中安装以下依赖。按桌面选择对应门户，确认用户会话中的 PipeWire 和 WirePlumber 已启动。

```sh
sudo apt install pipewire wireplumber xdg-desktop-portal wl-clipboard gstreamer1.0-tools gstreamer1.0-pipewire gstreamer1.0-plugins-base gstreamer1.0-plugins-good
# GNOME
sudo apt install xdg-desktop-portal-gnome
# KDE Plasma
sudo apt install xdg-desktop-portal-kde kde-spectacle libkf5screen-bin
```

在 WSL2 的 Ubuntu 24.04 amd64 上用真实 GNOME Shell 46 / Mutter 和 KDE Plasma 5.27 / KWin 虚拟显示器测试，控制端与被控端通过本机 TCP 连接。两边均验证了 GTK、Qt 原生窗口的动态画面、拖动、滚动、中英文和回车。GNOME 使用 PipeWire。KWin 5 的单个虚拟输出在授权后使用 Spectacle 截图，帧率受截图工具限制。尚未验证 KDE 物理显示器的 PipeWire 画面、Plasma 6、多显示器和手机跨网络连接。

## English

Start the updated host in a logged-in desktop session. Existing controllers use the same protocol. Install the shared Ubuntu 24.04 packages above plus the portal for your desktop. Run PipeWire and WirePlumber in the user session. The desktop controls consent. Select one display and allow remote interaction when prompted. Only one active portal session is supported. Unattended access and remote unlock are not guaranteed.

Mixed-language input uses a temporary clipboard selection and Ctrl+V. On GNOME allow clipboard access. Leave the clipboard empty or containing plain text. Images, files and rich selections are protected. Klipper receives a no-history hint, but other clipboard managers may retain pasted text. Automatic clipboard polling is disabled on GNOME to preserve keyboard focus. Sway needs `grim` and `wtype`. Stock WSLg lacks full-desktop sharing. Terminal and file transfers work independently.

Verified on Ubuntu 24.04 amd64 under WSL2 using virtual displays with GNOME Shell 46 / Mutter and KDE Plasma 5.27 / KWin. Local TCP tests with native GTK and Qt windows covered changing frames, drag, scroll, repeated bilingual input and Return. GNOME used PipeWire. A single virtual KWin output used Spectacle after authorization, with lower capture speed. Physical KDE PipeWire capture, Plasma 6, multiple displays and phone connections over external networks remain untested.
