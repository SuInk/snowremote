package uiapp

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// How the computers are ordered, in the sidebar and in 全部设备 alike.
const (
	sortRecent = "recent"
	sortByName = "name"
	sortOnline = "online"
	sortByHand = "hand"
)

// deviceSort is the order chosen; before one is, as dragged if any was, else the ones online first.
func (a *App) deviceSort() string {
	switch s := a.settings.DeviceSort; s {
	case sortRecent, sortByName, sortOnline, sortByHand:
		return s
	}
	if len(a.settings.ComputerOrder) > 0 {
		return sortByHand
	}
	return sortOnline
}

// noteUsed remembers when a computer was last connected to.
func (a *App) noteUsed(host string) {
	if host == "" {
		return
	}
	if a.settings.LastUsed == nil {
		a.settings.LastUsed = map[string]int64{}
	}
	delete(a.settings.HiddenOfflineHosts, host)
	a.settings.LastUsed[host] = time.Now().Unix()
	a.saveSettings()
}

// sortDevices orders the online and the offline computers together. Online ones keep the order of
// sidebarComputers among themselves, which ⌘1–⌘9 go by.
func (a *App) sortDevices(list []sideDevice) {
	switch a.deviceSort() {
	case sortRecent:
		sort.SliceStable(list, func(i, j int) bool {
			return a.settings.LastUsed[orderID(list[i])] > a.settings.LastUsed[orderID(list[j])]
		})
	case sortByName:
		sort.SliceStable(list, func(i, j int) bool { return list[i].name < list[j].name })
	case sortByHand:
		place := orderPlaces(a.settings.ComputerOrder)
		sort.SliceStable(list, func(i, j int) bool { return placeOf(place, orderID(list[i])) < placeOf(place, orderID(list[j])) })
	default:
		sort.SliceStable(list, func(i, j int) bool { return list[i].kind == devPC && list[j].kind != devPC })
	}
}

// computerSection is a group's computers, or those in none (name "").
type computerSection struct {
	name string
	rows []sideDevice
}

// computerSections is every other computer as listed: by group, then the rest.
func (a *App) computerSections() []computerSection {
	online := a.sidebarComputers()
	var all []sideDevice
	for _, sc := range online {
		all = append(all, sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc})
	}
	for _, off := range a.offlineSidebarComputers(online) {
		all = append(all, sideDevice{key: "off:" + off.DeviceID, kind: devOffline, name: firstNonEmpty(off.DeviceName, off.DeviceID), offline: off})
	}
	a.sortDevices(all)
	var out []computerSection
	if !a.settings.GroupsOff {
		for _, g := range a.settings.ComputerGroups {
			sec := computerSection{name: g}
			for _, d := range all {
				if a.groupOf(orderID(d)) == g {
					sec.rows = append(sec.rows, d)
				}
			}
			out = append(out, sec)
		}
		// A stale group assignment must not hide a computer.
		all = slices.DeleteFunc(all, func(d sideDevice) bool {
			return slices.Contains(a.settings.ComputerGroups, a.groupOf(orderID(d)))
		})
	}
	return append(out, computerSection{rows: all})
}

// buildDeviceSortMenu is 全部设备's 排序.
func (a *App) buildDeviceSortMenu(m *ui.Menu) {
	cur := a.deviceSort()
	for _, ch := range []sortChoice{
		{sortRecent, tr("最近用过")}, {sortByName, tr("名称")}, {sortOnline, tr("在线的在前")}, {sortByHand, tr("自己拖动排")},
	} {
		if m.Item(ch.label).Checked(ch.id == cur).Chosen() {
			a.settings.DeviceSort = ch.id
			a.saveSettings()
		}
	}
	m.Separator()
	if m.Item(tr("按分组显示")).Checked(!a.settings.GroupsOff).Chosen() {
		a.settings.GroupsOff = !a.settings.GroupsOff
		a.saveSettings()
	}
}

func nameMatches(name, q string) bool { return q == "" || strings.Contains(strings.ToLower(name), q) }
