package platform

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"anyremote/internal/protocol"
)

// A new device is let in by the person at this computer, who is asked only when it comes over the local
// network: with Windows Firewall in the way there, nobody is ever asked and nothing says why. SnowRemote
// adds the one rule it needs, for itself and the local network only. That takes an administrator:
//
//	-allow-lan   run as administrator: adds the rule

const fwRules = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`

var (
	clsidFwPolicy2 = windows.GUID{Data1: 0xE2B3C97F, Data2: 0x6AE1, Data3: 0x41AC, Data4: [8]byte{0x81, 0x7A, 0xF6, 0xF9, 0x21, 0x66, 0xD7, 0xDD}}
	iidFwPolicy2   = windows.GUID{Data1: 0x98325047, Data2: 0xC671, Data3: 0x4174, Data4: [8]byte{0x8D, 0x81, 0xDE, 0xFC, 0xD3, 0xF0, 0x31, 0x86}}
)

// guardedNetworks are the kinds of network the computer is on now where Windows Firewall keeps out what
// no rule lets in: 0 with the firewall off, or another in its place.
func guardedNetworks() (on int) {
	done := make(chan struct{})
	mfThread(func() {
		defer close(done)
		var p uintptr
		const inProcess = 1
		if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFwPolicy2)), 0, inProcess,
			uintptr(unsafe.Pointer(&iidFwPolicy2)), uintptr(unsafe.Pointer(&p))); comFailed(hr) {
			return
		}
		defer comFree(&p)
		const currentProfiles, enabled, defaultInbound, block = 7, 8, 23, 0
		var now int32
		if comFailed(comCall(p, currentProfiles, uintptr(unsafe.Pointer(&now)))) {
			return
		}
		for _, one := range []int{fwDomain, fwPrivate, fwPublic} {
			var is int16
			var action int32
			if int(now)&one != 0 &&
				!comFailed(comCall(p, enabled, uintptr(one), uintptr(unsafe.Pointer(&is)))) && is != 0 &&
				!comFailed(comCall(p, defaultInbound, uintptr(one), uintptr(unsafe.Pointer(&action)))) && action == block {
				on |= one
			}
		}
	})
	<-done
	return on
}

// LANAccess is whether the devices on the local network reach this program.
func LANAccess() LANState {
	exe, err := os.Executable()
	if err != nil {
		return LANOpen
	}
	return lanAccess(exe)
}

func lanAccess(exe string) LANState {
	on := guardedNetworks()
	if on == 0 {
		return LANOpen
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, fwRules, registry.QUERY_VALUE)
	if err != nil {
		return LANOpen // unknown: nothing to bother anyone with
	}
	defer k.Close()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return LANOpen
	}
	expand := func(s string) string {
		if long, err := registry.ExpandString(s); err == nil {
			return long
		}
		return s
	}
	var rules []fwRule
	for _, n := range names {
		if text, _, err := k.GetStringValue(n); err == nil {
			if r, ok := parseFirewallRule(text, exe, protocol.DefaultPort, expand); ok {
				rules = append(rules, r)
			}
		}
	}
	return lanState(rules, on)
}

// AllowLAN lets the devices on the local network reach this program. Windows asks the person at the
// computer first; it returns once that is answered and done.
func AllowLAN() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	code, err := runElevated(exe, "-allow-lan")
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("代码 %d", code)
	}
	return nil
}

// openLAN adds the rule for exe, as administrator. Those that block exe go first when over says so: the
// person has just asked for that.
func openLAN(exe string, over bool) error {
	switch lanAccess(exe) {
	case LANOpen:
		return nil
	case LANBlocked:
		if !over {
			return nil
		}
		if err := netsh("delete", "rule", "name=all", "dir=in", "program="+exe); err != nil {
			log.Printf("firewall: %v", err)
		}
	}
	return netsh("add", "rule", "name=SnowRemote", "dir=in", "action=allow", "program="+exe,
		"remoteip=LocalSubnet", "profile=any", "enable=yes")
}

func netsh(args ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(dir, "netsh.exe"), append([]string{"advfirewall", "firewall"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("netsh %s: %w: %s", args[0], err, out)
	}
	return nil
}
