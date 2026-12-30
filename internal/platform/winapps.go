package platform

import (
	"path"
	"strings"
)

// winAppsFolder is where Windows has everything its Start menu can open, by application ID.
const winAppsFolder = `shell:AppsFolder\`

// winStartApp makes an entry of Windows' list of apps an InstalledApp, or not: the list also has
// uninstallers, manuals and web links. target and args are what its shortcut opens, "" for one from
// the Store.
func winStartApp(name, id, target, args string) (InstalledApp, bool) {
	name, id = strings.TrimSpace(name), strings.TrimSpace(id)
	low := strings.ToLower(name)
	if name == "" || id == "" || strings.Contains(id, "://") || low == "snowremote" || low == "anyremote" {
		return InstalledApp{}, false
	}
	for _, w := range []string{"uninstall", "卸载", "readme", "release notes", "documentation"} {
		if strings.Contains(low, w) {
			return InstalledApp{}, false
		}
	}
	app := InstalledApp{Name: name, Path: winAppsFolder + id}
	if strings.EqualFold(id, "Microsoft.Windows.Explorer") {
		app.Exe = "explorer"
		return app, true
	}
	if target == "" {
		app.BundleID = id // its windows are known by it
		return app, true
	}
	file := path.Base(strings.ReplaceAll(target, `\`, "/"))
	ext := strings.ToLower(path.Ext(file))
	switch ext {
	case ".exe":
	case ".msc", ".bat", ".cmd", ".com":
		return app, true
	default:
		return InstalledApp{}, false
	}
	exe := file[:len(file)-len(ext)]
	if l := strings.ToLower(exe); strings.HasPrefix(l, "unins") || l == "msiexec" {
		return InstalledApp{}, false
	}
	// Discord and others start through their updater, which is told the program's name.
	if f := strings.Fields(args); len(f) >= 2 && strings.EqualFold(f[0], "--processStart") {
		p := strings.Trim(f[1], `"`)
		app.Exe = strings.TrimSuffix(strings.TrimSuffix(p, ".exe"), ".EXE")
	} else if len(f) == 0 {
		app.Exe = exe
	}
	return app, true
}
