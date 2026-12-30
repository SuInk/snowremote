package platform

import "testing"

func TestWinStartApp(t *testing.T) {
	for _, c := range []struct {
		name, id, target, args string
		exe                    string
		ok                     bool
	}{
		{"微信", `{6D809377}\Tencent\Weixin\Weixin.exe`, `C:\Program Files\Tencent\Weixin\Weixin.exe`, "", "Weixin", true},
		{"Discord", "com.squirrel.Discord.Discord", `C:\Users\a\AppData\Local\Discord\Update.exe`, `--processStart Discord.exe`, "Discord", true},
		{"计算器", "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App", "", "", "", true},
		{"File Explorer", "Microsoft.Windows.Explorer", "", "", "explorer", true},
		{"Gmail", "Chrome._crx_x", `C:\Program Files\Google\Chrome\Application\chrome_proxy.exe`, "--app-id=x", "", true}, // not Chrome's own window
		{"Computer Management", "x", `C:\Windows\system32\compmgmt.msc`, "/s", "", true},
		{"卸载微信", "x", `C:\a\Uninstall.exe`, "", "", false},
		{"Remove it", "x", `C:\a\unins000.exe`, "", "", false},
		{"Website", "https://example.com/", "", "", "", false},
		{"Manual", "x", `C:\a\manual.chm`, "", "", false},
		{"SnowRemote", "x", `C:\a\SnowRemote.exe`, "", "", false},
	} {
		a, ok := winStartApp(c.name, c.id, c.target, c.args)
		store := c.target == "" && c.exe == "" && ok
		if ok != c.ok || a.Exe != c.exe || ok && a.Path != winAppsFolder+c.id || (a.BundleID != "") != store {
			t.Errorf("%s: %+v %v", c.name, a, ok)
		}
	}
}
