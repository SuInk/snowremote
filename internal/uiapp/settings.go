package uiapp

import (
	"anyremote/internal/account"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"anyremote/internal/auth"
	"anyremote/internal/platform"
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

// UserSettings persists all display, input, shortcut, and network preferences across launches.
type UserSettings struct {
	// nil uses the default VNC/RDP toolbar. An empty list leaves only More.
	DeskTools []string `json:"desk_tools"`
	// Display & Encoding
	Preset           qualityPreset `json:"preset"`
	StreamCodec      string        `json:"stream_codec,omitempty"` // "": auto, "hevc444", "hevc", "h264"
	StreamFPS        int           `json:"stream_fps,omitempty"`   // 0: auto, 30, 60, 120
	CustomFPS        int           `json:"custom_fps"`
	CustomMaxWidth   int           `json:"custom_max_width"`
	CustomQuality    int           `json:"custom_quality"`
	AutoFitRemoteWin  bool   `json:"auto_fit_remote_win"`
	ShowStatsHUD      bool   `json:"show_stats_hud"`
	AutoHideStreamBar bool   `json:"auto_hide_stream_bar,omitempty"`
	DesktopFitMode    string `json:"desktop_fit_mode,omitempty"` // "": remote (跟随被控), "local" (跟随本机), "custom" (自定义)
	DesktopCustomW    int    `json:"desktop_custom_w,omitempty"` // custom logical width (560..1920)
	DesktopCustomH    int    `json:"desktop_custom_h,omitempty"` // custom logical height (560..1920)
	// SoundOff: don't play the other computer's sound (远程声音), which is on by default.
	SoundOff bool `json:"sound_off,omitempty"`

	// Pointer, Keyboard & Clipboard
	ViewOnly          bool    `json:"view_only"`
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
	// The conversation beside a computer's 主页: its width as dragged, 0 the usual one, and whether it was
	// closed (mac_home_side.go).
	HomeChatWidth  float32 `json:"home_chat_width,omitempty"`
	HomeChatHidden bool    `json:"home_chat_hidden,omitempty"`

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
	// Local display names, keyed by remote computer ID.
	ComputerAliases map[string]string `json:"computer_aliases,omitempty"`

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
	// What this Mac's own screens show while a device covers them (privacy_ui.go): the look, the words,
	// and the picture's file name beside this file.
	PrivacyStyle   platform.CurtainStyle `json:"privacy_style,omitempty"`
	PrivacyText    string                `json:"privacy_text,omitempty"`
	PrivacyPicture string                `json:"privacy_picture,omitempty"`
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
	// Persist explicit false values so older shared preferences are inherited only once.
	ConnectNotifyOff      bool `json:"connect_notify_off,omitempty"`
	MessageNotifyOff      bool `json:"message_notify_off"`
	AnnouncementNotifyOff bool `json:"announcement_notify_off"`
	ReplyNotifyOff        bool `json:"reply_notify_off"`
	FileNotifyOff         bool `json:"file_notify_off,omitempty"`
	// 通用: closing the window quits the app, instead of putting it away (menu_bar_stay.go).
	QuitOnClose bool `json:"quit_on_close,omitempty"`
	// 被控端 (Windows): disable automatic foreground window/display resizing for phone clients.
	PhoneFitOff bool `json:"phone_fit_off,omitempty"`
	// LoginItemSet: 开机时打开 was turned on by default, or set by the user; it is left alone since
	// (login_item.go). The system keeps whether it is on.
	LoginItemSet bool `json:"login_item_set,omitempty"`
	// AdminAsked: whether to reach administrators' windows too was answered once (admin_control_ui.go).
	// The system keeps whether it is on.
	AdminAsked bool `json:"admin_asked,omitempty"`
	// A previous installation may have enabled the service before RDP handoff.
	AdminRDPUpdateAsked bool `json:"admin_rdp_update_asked,omitempty"`
	// LANFirewallAsked: whether to let the local network through Windows Firewall was answered once
	// (lan_firewall_ui.go). The system keeps the rule.
	LANFirewallAsked bool `json:"lan_firewall_asked,omitempty"`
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
const appVersion = "0.2.24"

func defaultUserSettings() UserSettings {
	return UserSettings{
		Preset:            qualityAuto,
		CustomFPS:         60,
		CustomMaxWidth:    1920,
		CustomQuality:     80,
		AutoFitRemoteWin:  false,
		ShowStatsHUD:      false,
		ViewOnly:          false,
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
	saved := struct {
		*UserSettings
		MessageNotifyOff      *bool `json:"message_notify_off"`
		AnnouncementNotifyOff *bool `json:"announcement_notify_off"`
		ReplyNotifyOff        *bool `json:"reply_notify_off"`
	}{UserSettings: &cfg}
	_ = json.Unmarshal(raw, &saved)
	cfg.MessageNotifyOff = cfg.FileNotifyOff
	if saved.MessageNotifyOff != nil {
		cfg.MessageNotifyOff = *saved.MessageNotifyOff
	}
	cfg.AnnouncementNotifyOff, cfg.ReplyNotifyOff = cfg.MessageNotifyOff, cfg.MessageNotifyOff
	if saved.AnnouncementNotifyOff != nil {
		cfg.AnnouncementNotifyOff = *saved.AnnouncementNotifyOff
	}
	if saved.ReplyNotifyOff != nil {
		cfg.ReplyNotifyOff = *saved.ReplyNotifyOff
	}
	if cfg.CustomFPS < 10 || cfg.CustomFPS > 144 {
		cfg.CustomFPS = 60
	}
	if cfg.CustomMaxWidth < 640 || cfg.CustomMaxWidth > 3840 {
		cfg.CustomMaxWidth = 1920
	}
	if cfg.CustomQuality < 30 || cfg.CustomQuality > 98 {
		cfg.CustomQuality = 80
	}
	if cfg.ScrollSpeed <= 0.1 || cfg.ScrollSpeed > 5.0 {
		cfg.ScrollSpeed = 1.0
	}
	if cfg.BrowserLayout != "grid" && cfg.BrowserLayout != "list" {
		cfg.BrowserLayout = "grid"
	}
	// These knobs left the settings page; with no way to change them back, use the defaults.
	d := defaultUserSettings()
	cfg.CustomFPS, cfg.CustomMaxWidth, cfg.CustomQuality = d.CustomFPS, d.CustomMaxWidth, d.CustomQuality
	cfg.AutoFitRemoteWin = d.AutoFitRemoteWin // ShowStatsHUD is the picture bar's 性能 switch again
	cfg.InvertScroll, cfg.ScrollSpeed, cfg.ShowRemoteCursor = d.InvertScroll, d.ScrollSpeed, d.ShowRemoteCursor
	if cfg.Preset == qualityCustom {
		cfg.Preset = qualityAuto
	}
	switch cfg.StreamCodec {
	case "", "hevc444", "hevc", "h264":
	default:
		cfg.StreamCodec = ""
	}
	switch cfg.StreamFPS {
	case 0, 30, 60, 120:
	default:
		cfg.StreamFPS = 0
	}
	return cfg
}

func saveUserSettings(dir string, cfg UserSettings) {
	p := settingsFilePath(dir)
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	if prev, err := os.ReadFile(p); err == nil && bytes.Equal(prev, raw) {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, raw, 0o600)
}
