package uiapp

import (
	"testing"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
	"anyremote/internal/terminalmcp"
)

func TestEditComputerName(t *testing.T) {
	a, tt := adminApp(t)
	const id = "studio"
	a.authStore.PinAuthenticatedHost(id, "test-key", "Studio")
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: id, Hostname: "Studio", HasGUI: true}, Endpoint: "192.0.2.11:7890"}}
	a.page, a.deviceSel = navDevices, "all"
	defer english.Store(english.Load())
	edit := func(name, menu, title string) {
		t.Helper()
		tt.Advance(time.Second)
		if err := tt.RightClick(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		if err := tt.ChooseMenuItem(menu); err != nil {
			t.Fatal(err, tt.Menu())
		}
		tt.Frame()
		tt.Advance(time.Second)
		if a.computerEdit.draft != name {
			t.Fatalf("draft = %q, want %q", a.computerEdit.draft, name)
		}
		if !tt.HasText(title) {
			t.Fatal(tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		tt.Advance(time.Second)
	}
	tt.Frame()
	edit("Studio", "编辑…", "编辑电脑名称")
	snap(t, tt, "computer-name-zh.png")
	tt.Type("工作室")
	tt.Frame()
	click("保存")
	check := func(name string) {
		t.Helper()
		choices, _ := a.mcpChoices(terminalmcp.Access{Devices: []string{id}})
		if len(choices) != 1 || choices[0].name != name || !choices[0].checked || choices[0].unverified || !tt.HasText(name) {
			t.Fatalf("wanted %q: %+v, %v", name, choices, tt.Texts())
		}
	}
	check("工作室")
	if got := loadUserSettings(a.configDir).ComputerAliases[id]; got != "工作室" {
		t.Fatal(got)
	}
	a.discovered = nil
	setShownLanguage("en")
	tt.Frame()
	check("工作室")
	edit("工作室", "Edit…", "Edit computer name")
	snap(t, tt, "computer-name-en.png")
	click("Cancel")
	check("工作室")
	edit("工作室", "Edit…", "Edit computer name")
	click("Restore original name")
	check("Studio")
	a.setComputerAlias(id, "Lab")
	if err := a.deleteComputer(id); err != nil {
		t.Fatal(err)
	}
	if loadUserSettings(a.configDir).ComputerAliases[id] != "" {
		t.Fatal("alias survived removal")
	}
}

func TestEditAccountComputerName(t *testing.T) {
	a, tt := adminApp(t)
	const id = "sample"
	a.settings.AccountService = "http://127.0.0.1:1"
	if err := a.acct.Restore(accountsession.Saved{AccountID: "acct", RefreshToken: "test", ServiceURL: a.settings.AccountService}); err != nil {
		t.Fatal(err)
	}
	a.acctStatus = accountsession.Status{AccountID: "acct", DeviceStatus: account.StatusActive,
		Devices:       []account.AccountDevice{{DeviceID: id, Name: "Office", Platform: "mac"}},
		DeviceAliases: map[string]string{id: "Office"}}
	a.acctFetchedAt = time.Now()
	a.authStore.PinAuthenticatedHost(id, "test-key", "Studio")
	a.discovered = []discovery.DiscoveredHost{{Host: protocol.HostInfo{HostID: id, Hostname: "Studio", HasGUI: true}, Endpoint: "192.0.2.11:7890"}}
	a.page, a.deviceSel = navDevices, "all"
	a.computerEdit = computerNameEdit{open: true, id: id, current: "Office", draft: "Office"}
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText(tr("同步到账号")) || a.computerEdit.syncName {
		t.Fatal(tt.Texts())
	}
	for _, name := range []string{"Office", "Local", "Office"} {
		choices, _ := a.mcpChoices(terminalmcp.Access{})
		if len(choices) != 1 || choices[0].name != name || choices[0].checked {
			t.Fatal(choices)
		}
		if name == "Office" {
			a.setComputerAlias(id, "Local")
		} else {
			a.setComputerAlias(id, "")
		}
	}
}
