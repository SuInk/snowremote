package uiapp

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/sshconn"
)

// MARK: - SSH server usage
//
// While a server's terminal is open, its usage is read every few seconds over the same
// connection, as Rayon shows it: CPU, memory, disk, load and network, in a strip above the
// terminal and as a CPU figure beside the server in the sidebar.

const sshStatsEvery = 3 * time.Second

// pollSSHStats samples the server of t until its session ends or t is replaced.
func (a *App) pollSSHStats(id string, t *sshTerm) {
	s := t.sess
	go func() {
		tick := time.NewTicker(sshStatsEvery)
		defer tick.Stop()
		for {
			st := s.Stats()
			a.runUI(func() {
				if a.sshTerms[id] == t && t.sess == s {
					t.stats = &st
				}
			})
			select {
			case <-s.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func sshPercent(used, total uint64) (float64, string) {
	if total == 0 {
		return 0, "—"
	}
	f := float64(used) / float64(total)
	return f, fmt.Sprintf("%.0f%%", 100*f)
}

func sshCPU(s *sshconn.Stats) (float64, string) {
	if s.CPU < 0 {
		return 0, "—"
	}
	return s.CPU / 100, fmt.Sprintf("%.0f%%", s.CPU)
}

// sshLevelColor is the bar's color: warning from 75%, danger from 90%.
func sshLevelColor(t *ui.Theme, f float64) ui.Color {
	switch {
	case f >= 0.9:
		return t.Danger
	case f >= 0.75:
		return t.Warning
	}
	return t.Success
}

// sshSidebarCPU is the server's CPU, small, at the end of its sidebar row.
func sshSidebarCPU(c *ui.Context, s *sshconn.Stats) {
	if s == nil || !s.OK || !s.Linux || s.CPU < 0 {
		return
	}
	t := c.Theme()
	f, txt := sshCPU(s)
	col := t.TextMuted
	if f >= 0.75 {
		col = sshLevelColor(t, f)
	}
	ui.Text(c, txt).FontSize(11).Font("monospace").TextColor(col).Shrink(0)
}

// renderSSHStatsStrip is the usage above a server's terminal: a short meter for CPU, memory and
// disk, then load, network and uptime.
func renderSSHStatsStrip(c *ui.Context, s *sshconn.Stats) {
	if s == nil {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Height(34).Shrink(0).Padding(0, 16).Gap(18).AlignItems(ui.Center).Clip().Children(func() {
		switch {
		case !s.OK:
			ui.Text(c, tr("读不到服务器状态：")+s.Error).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			return
		case !s.Linux:
			ui.Text(c, tr("不是 Linux 服务器，读不到资源占用")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			return
		}
		meter := func(label string, f float64, val, tip string) {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Tooltip(tip).Children(func() {
				ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
				ui.Row(c).Width(54).Height(5).Radius(2.5).Clip().Background(t.Text.Alpha(0.09)).Children(func() {
					on := float32(max(0, min(1, f)) * 1000)
					if on > 0 {
						ui.Box(c).Grow(on).Basis(0).FillHeight().Background(sshLevelColor(t, f))
					}
					if on < 1000 {
						ui.Box(c).Grow(1000 - on).Basis(0).FillHeight()
					}
				})
				ui.Text(c, val).FontSize(11).Font("monospace").Width(32)
			})
		}
		info := func(label, val string) {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
				ui.Text(c, val).FontSize(11).Font("monospace")
			})
		}
		f, v := sshCPU(s)
		meter("CPU", f, v, fmt.Sprintf(tr("%d 核"), s.Cores))
		f, v = sshPercent(s.MemUsed, s.MemTotal)
		meter(tr("内存"), f, v, sshconn.Bytes(float64(s.MemUsed))+" / "+sshconn.Bytes(float64(s.MemTotal)))
		f, v = sshPercent(s.DiskUsed, s.DiskTotal)
		meter(tr("磁盘"), f, v, sshconn.Bytes(float64(s.DiskUsed))+" / "+sshconn.Bytes(float64(s.DiskTotal)))
		info(tr("负载"), fmt.Sprintf("%.2f", s.Load1))
		info("↓", sshconn.Bytes(s.RxRate)+"/s")
		info("↑", sshconn.Bytes(s.TxRate)+"/s")
		ui.Spacer(c)
		if s.Uptime > 0 {
			info(tr("已运行"), sshUptime(s.Uptime))
		}
	})
}

func sshUptime(sec float64) string {
	d := int64(sec)
	switch {
	case d >= 86400:
		return fmt.Sprintf(tr("%d 天"), d/86400)
	case d >= 3600:
		return fmt.Sprintf(tr("%d 小时"), d/3600)
	}
	return fmt.Sprintf(tr("%d 分钟"), d/60)
}
