package uiapp

import (
	"anyremote/internal/account"
	"encoding/json"
	"os"
	"path/filepath"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

type qualityPreset int

const (
	qualityAuto qualityPreset = iota
	qualityTurbo60
	qualityHD60
	qualityRetina
	qualityDataSaver
	qualityCustom
)

type scaleMode string

const (
	scaleContain   scaleMode = "contain"
	scaleFill      scaleMode = "fill"
	scaleScaleDown scaleMode = "scaledown"
)

// PortraitConvertMode controls how a 16:9 / 16:10 desktop landscape window transforms onto a 9:19.5 portrait phone.
type PortraitConvertMode int

const (
	ConvertPortraitReflow PortraitConvertMode = iota // 跟随手机：将远端流式窗口重设为手机竖向比例，退出自动还原
	ConvertColumnSlice                               // 等高分栏：高度撑满竖屏零黑边，左/中/右三栏横向切换（适合宽屏多栏 IDE）
	ConvertHandheldSplit                             // 掌机半屏：上屏无黑边全景 + 下屏磨砂大拇指触控板与滚轮滑槽
	ConvertRotate90                                  // 90° 满屏：免解系统方向锁，画面旋转 90° 铺满整块竖屏并逆向映射触控
)

// UserSettings persists all display, input, shortcut, and network preferences across launches.
type UserSettings struct {
	// Display & Encoding
	Preset           qualityPreset       `json:"preset"`
	PortraitMode     PortraitConvertMode `json:"portrait_mode"`
	CustomFPS        int                 `json:"custom_fps"`
	CustomMaxWidth   int                 `json:"custom_max_width"`
	CustomQuality    int                 `json:"custom_quality"`
	ScaleMode        scaleMode           `json:"scale_mode"`
	AutoFitRemoteWin bool                `json:"auto_fit_remote_win"`
	ShowStatsHUD     bool                `json:"show_stats_hud"`
	// SoundOff: don't play the other computer's sound (远程声音), which is on by default.
	SoundOff bool `json:"sound_off,omitempty"`

	// Pointer, Keyboard & Clipboard
	ViewOnly          bool    `json:"view_only"`
	TrackpadMode      bool    `json:"trackpad_mode"`
	ShowRemoteCursor  bool    `json:"show_remote_cursor"`
	InvertScroll      bool    `json:"invert_scroll"`
	ScrollSpeed       float64 `json:"scroll_speed"`
	SwapCtrlCmd       bool    `json:"swap_ctrl_cmd"`
	AutoClipboardSync bool    `json:"auto_clipboard_sync"`

	// Network & Workspace Layout
	ForceTCP bool `json:"force_tcp"`

	// The app's own Tailscale node (tailnet_ui.go): on (the default), and a self-hosted control server
	// (Headscale), "" for Tailscale's own. No omitempty on TailnetOn: off must be saved, as on is the default.
	TailnetOn bool `json:"tailnet_on"`
	// TailnetLogin is the Tailscale account last signed in on the built-in node, shown while it starts.
	TailnetLogin      string `json:"tailnet_login,omitempty"`
	TailnetControlURL string `json:"tailnet_control_url,omitempty"`
	// WireGuardOn: join the WireGuard network in wireguard.conf (wireguard_ui.go).
	WireGuardOn bool `json:"wireguard_on,omitempty"`

	// SignInProviders is the account service's ways to sign in as last fetched: the sign-in shows
	// their buttons at once, and the fresh answer replaces them (usually with the same).
	SignInProviders *account.Providers `json:"sign_in_providers,omitempty"`
	BrowserLayout   string             `json:"browser_layout"` // "grid" or "list"

	// SidebarWidth is the Mac sidebar's width as dragged; 0 is the usual one (mac_side_resize.go).
	SidebarWidth float32 `json:"sidebar_width,omitempty"`

	// Who may control this computer: devices on its AnyRemote account or its Tailscale account. The
	// zero value is the default (they come in).
	AccountControlOff bool `json:"account_control_off,omitempty"`
	// LANAskOff: devices on the local network that are on none of this computer's accounts may not ask to
	// connect. The zero value is the default: they may, and the person here allows each once (lan_ask_ui.go).
	LANAskOff bool `json:"lan_ask_off,omitempty"`
	// HostOff: other devices can't control this computer (设置 › 这台 Mac's switch), kept across
	// launches. It can still connect to others.
	HostOff bool `json:"host_off,omitempty"`

	// The AnyRemote account (account_ui.go): the devices on it trust each other without pairing codes.
	// The sign-in itself is in the Keychain, not here.
	AccountService string `json:"account_service,omitempty"`  // "" is defaultAccountService
	AccountUser    string `json:"account_user,omitempty"`     // shown while signed out, to sign in again
	LastSignInWay  string `json:"last_sign_in_way,omitempty"` // "github", …: offered first, as 上次使用

	// Which apps' windows the 窗口 page shows (remote_apps.go), by app ID: AI apps unless hidden,
	// any other app once pinned. The same rule as the phones' home page.
	HomePinned []string `json:"home_pinned,omitempty"`
	HomeHidden []string `json:"home_hidden,omitempty"`

	// Manually added remote window shortcuts shown on the desktop device dashboard & sidebar.
	PinnedWindows []PinnedWindow `json:"pinned_windows,omitempty"`
	// ComputerOrder is the sidebar's computers in the order the user dragged them to, by host ID.
	// Empty: the connected one first, the rest by name.
	ComputerOrder []string `json:"computer_order,omitempty"`
	// DeviceSort orders the computers (device_sort.go); LastUsed is when each was last connected to, by
	// host ID; GroupsOff lists them without their groups. PageSort is each page's own order (desk_bar.go).
	DeviceSort string            `json:"device_sort,omitempty"`
	LastUsed   map[string]int64  `json:"last_used,omitempty"`
	GroupsOff  bool              `json:"groups_off,omitempty"`
	PageSort   map[string]string `json:"page_sort,omitempty"`
	// ComputerGroups are the user's groups of computers, in their order; GroupOf is each computer's
	// group, by host ID (none: 我的设备); FoldedGroups the ones folded in the sidebar.
	ComputerGroups []string          `json:"computer_groups,omitempty"`
	GroupOf        map[string]string `json:"computer_group_of,omitempty"`
	FoldedGroups   []string          `json:"folded_groups,omitempty"`

	// PrivacyCurtain covers the other computer's own screens while its whole desktop shows here (隐私屏保).
	PrivacyCurtain bool `json:"privacy_curtain,omitempty"`
	// WakeTargets is how to wake each computer connected to before, by host ID (wake_ui.go).
	WakeTargets map[string][]protocol.WakeTarget `json:"wake_targets,omitempty"`

	// LastTerminals is what ran on each computer when last connected, by host ID (last_terminals.go).
	LastTerminals map[string][]SavedTerminal `json:"last_terminals,omitempty"`

	// 通用: don't keep this computer from sleeping on its own (by default it is, unless on a low battery).
	KeepAwakeOff bool `json:"keep_awake_off,omitempty"`
	// LidAwake: 保持唤醒 also holds with a MacBook's lid closed (lid_awake.go).
	LidAwake bool `json:"lid_awake,omitempty"`
	// 通用: this Mac's clipboard is not shared with the devices connected to it (on by default).
	ClipboardShareOff bool `json:"clipboard_share_off,omitempty"`
	// 设备连接: this computer doesn't ask its router for ports for direct connections (it does by default).
	PortMappingOff bool `json:"port_mapping_off,omitempty"`
	// 通用: no notification when a device connects to this Mac (on by default).
	ConnectNotifyOff bool `json:"connect_notify_off,omitempty"`
	// 设备连接: no capsule on the screen while a device controls this computer (on by default).
	ControlledNoticeOff bool `json:"controlled_notice_off,omitempty"`
	// ControlledAt is where that capsule was dragged to; nil: the lower right corner.
	ControlledAt *ControlledSpot `json:"controlled_at,omitempty"`
	// 设备连接: no notification when a device sends this Mac a file (on by default).
	FileNotifyOff bool `json:"file_notify_off,omitempty"`
	// 通用: closing the window quits the app, instead of putting it away (menu_bar_stay.go).
	QuitOnClose bool `json:"quit_on_close,omitempty"`
	// LoginItemSet: 开机时打开 was turned on by default, or set by the user; it is left alone since
	// (login_item.go). The system keeps whether it is on.
	LoginItemSet bool `json:"login_item_set,omitempty"`
	// AdminAsked: whether to reach administrators' windows too was answered once (admin_control_ui.go).
	// The system keeps whether it is on.
	AdminAsked bool `json:"admin_asked,omitempty"`
}

// PinnedWindow is a remote window the user manually added as a shortcut on the desktop dashboard.
type PinnedWindow struct {
	HostID   string `json:"host_id,omitempty"`
	WindowID uint32 `json:"window_id,omitempty"`
	AppID    string `json:"app_id"`
	AppName  string `json:"app_name,omitempty"`
	Title    string `json:"title,omitempty"`
}

// appVersion is shown at the foot of the settings page; keep it in step with mygo.json.
const appVersion = "0.2.5"

func defaultUserSettings() UserSettings {
	return UserSettings{
		Preset:            qualityAuto,
		PortraitMode:      ConvertColumnSlice,
		CustomFPS:         60,
		CustomMaxWidth:    1920,
		CustomQuality:     80,
		ScaleMode:         scaleContain,
		AutoFitRemoteWin:  false,
		ShowStatsHUD:      false,
		ViewOnly:          false,
		TrackpadMode:      false,
		ShowRemoteCursor:  false,
		InvertScroll:      false,
		ScrollSpeed:       1.0,
		SwapCtrlCmd:       false,
		AutoClipboardSync: true,
		ForceTCP:          false,
		BrowserLayout:     "grid",
		TailnetOn:         true,
	}
}

// settingsFilePath is ui_settings.json in dir, or in the default config directory when dir is "".
func settingsFilePath(dir string) string {
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	return filepath.Join(dir, "ui_settings.json")
}

func loadUserSettings(dir string) UserSettings {
	cfg := defaultUserSettings()
	raw, err := os.ReadFile(settingsFilePath(dir))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	if cfg.CustomFPS < 10 || cfg.CustomFPS > 144 {
		cfg.CustomFPS = 60
	}
	if cfg.CustomMaxWidth < 640 || cfg.CustomMaxWidth > 3840 {
		cfg.CustomMaxWidth = 1920
	}
	if cfg.CustomQuality < 30 || cfg.CustomQuality > 98 {
		cfg.CustomQuality = 80
	}
	if cfg.ScaleMode != scaleContain && cfg.ScaleMode != scaleFill && cfg.ScaleMode != scaleScaleDown {
		cfg.ScaleMode = scaleContain
	}
	if cfg.ScrollSpeed <= 0.1 || cfg.ScrollSpeed > 5.0 {
		cfg.ScrollSpeed = 1.0
	}
	if cfg.BrowserLayout != "grid" && cfg.BrowserLayout != "list" {
		cfg.BrowserLayout = "grid"
	}
	if cfg.PortraitMode < ConvertPortraitReflow || cfg.PortraitMode > ConvertRotate90 {
		cfg.PortraitMode = ConvertColumnSlice
	}
	// These knobs left the settings page; with no way to change them back, use the defaults.
	d := defaultUserSettings()
	cfg.CustomFPS, cfg.CustomMaxWidth, cfg.CustomQuality = d.CustomFPS, d.CustomMaxWidth, d.CustomQuality
	cfg.ScaleMode, cfg.AutoFitRemoteWin = d.ScaleMode, d.AutoFitRemoteWin // ShowStatsHUD is the picture bar's 性能 switch again
	cfg.InvertScroll, cfg.ScrollSpeed, cfg.ShowRemoteCursor = d.InvertScroll, d.ScrollSpeed, d.ShowRemoteCursor
	if cfg.Preset == qualityCustom {
		cfg.Preset = qualityAuto
	}
	return cfg
}

func saveUserSettings(dir string, cfg UserSettings) {
	p := settingsFilePath(dir)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if raw, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(p, raw, 0o600)
	}
}
