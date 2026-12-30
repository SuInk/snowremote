package permissionflow

import "strings"

func resolveGuideLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	switch {
	case strings.HasPrefix(l, "zh-tw"), strings.HasPrefix(l, "zh-hk"), strings.HasPrefix(l, "zh-mo"), strings.Contains(l, "hant"):
		return "zh-Hant"
	case strings.HasPrefix(l, "zh"):
		return "zh-Hans"
	case strings.HasPrefix(l, "ja"):
		return "ja"
	default:
		return "en"
	}
}

type l10nBundle struct{ tag string }

func localL10nIn(locale string) l10nBundle { return l10nBundle{tag: resolveGuideLocale(locale)} }

func (b l10nBundle) pick(en, zhHans, zhHant, ja string) string {
	switch b.tag {
	case "zh-Hans":
		return zhHans
	case "zh-Hant":
		return zhHant
	case "ja":
		return ja
	default:
		return en
	}
}

func (b l10nBundle) Close() string { return b.pick("Close", "关闭", "關閉", "閉じる") }
func (b l10nBundle) GuideDragHint() string { return b.pick("Drag", "拖动", "拖曳", "ドラッグ") }
func (b l10nBundle) GuideDrag(app, perm string) string {
	switch b.tag {
	case "zh-Hans":
		return "将 " + app + " 拖到上方列表中以允许" + perm + "。"
	case "zh-Hant":
		return "將 " + app + " 拖到上方清單中以允許" + perm + "。"
	case "ja":
		return perm + "を許可するには、" + app + " を上のリストにドラッグしてください。"
	default:
		return "Drag " + app + " to the list above to allow " + perm + "."
	}
}
func (b l10nBundle) PermissionDeviceControlAndDataAccess() string {
	return b.pick("Device Control and Data Access", "设备控制与数据访问", "裝置控制與資料存取", "デバイス制御とデータアクセス")
}
func (b l10nBundle) PermissionAccessibility() string {
	return b.pick("Accessibility", "辅助功能", "輔助使用", "アクセシビリティ")
}
func (b l10nBundle) PermissionScreenRecording() string {
	return b.pick("Screen Recording", "录屏与系统录音", "螢幕錄製與系統錄音", "画面収録とシステムオーディオ録音")
}
func (b l10nBundle) PermissionInputMonitoring() string {
	return b.pick("Input Monitoring", "输入监控", "輸入監控", "入力監視")
}
func (b l10nBundle) PermissionFullDiskAccess() string {
	return b.pick("Full Disk Access", "完全磁盘访问权限", "完全磁碟取用權限", "フルディスクアクセス")
}
func (b l10nBundle) PermissionAppManagement() string {
	return b.pick("App Management", "App 管理", "App 管理", "アプリ管理")
}
func (b l10nBundle) PermissionDeveloperTools() string {
	return b.pick("Developer Tools", "开发者工具", "開發者工具", "デベロッパツール")
}
func (b l10nBundle) PermissionMicrophone() string {
	return b.pick("Microphone", "麦克风", "麥克風", "マイク")
}
func (b l10nBundle) PermissionCamera() string {
	return b.pick("Camera", "相机", "相機", "カメラ")
}
func (b l10nBundle) PermissionCalendars() string {
	return b.pick("Calendars", "日历", "行事曆", "カレンダー")
}
func (b l10nBundle) PermissionReminders() string {
	return b.pick("Reminders", "提醒事项", "提醒事項", "リマインダー")
}
func (b l10nBundle) PermissionBluetooth() string {
	return b.pick("Bluetooth", "蓝牙", "藍牙", "Bluetooth")
}
func (b l10nBundle) PermissionMediaAppleMusic() string {
	return b.pick("Media & Apple Music", "媒体与 Apple Music", "媒體與 Apple Music", "メディアと Apple Music")
}
