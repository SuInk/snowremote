package uiapp

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - How busy the computer is
//
// Under its screen on the 主页, as server monitors show it: processor, memory, disk and network. Asked
// for every two seconds while it is on screen, never else.

const (
	statsEvery = 2 * time.Second
	statsKept  = 40 // points of a line
	statsHigh  = 92
)

type homeStats struct {
	host      string
	now       protocol.SystemStats
	cpu, down []float32
	asking    bool
	drawn     time.Time // when it last was on screen
}

// onSystemStats takes an answer of the connected computer.
func (a *App) onSystemStats(host string, s protocol.SystemStats) {
	if a.stats.host != host {
		a.stats = homeStats{host: host, asking: a.stats.asking, drawn: a.stats.drawn}
	}
	keep := func(l []float32, v float32) []float32 {
		l = append(l, v)
		return l[max(0, len(l)-statsKept):]
	}
	a.stats.now = s
	a.stats.cpu, a.stats.down = keep(a.stats.cpu, float32(s.CPU)), keep(a.stats.down, float32(s.NetDown+s.NetUp))
}

// askSystemStats keeps asking while the numbers are on screen: the window hidden, nothing draws them.
func (a *App) askSystemStats() {
	a.stats.drawn = time.Now()
	if a.stats.asking {
		return
	}
	a.stats.asking = true
	go func() {
		for {
			more := make(chan bool, 1)
			a.runUI(func() {
				a.stats.asking = a.conn != nil && time.Since(a.stats.drawn) < 3*statsEvery
				if a.stats.asking {
					conn := a.conn
					go func() { _ = conn.GetSystemStats() }()
				}
				more <- a.stats.asking
			})
			select {
			case m := <-more:
				if !m {
					return
				}
			case <-time.After(time.Minute): // the app is closing
				return
			}
			time.Sleep(statsEvery)
		}
	}()
}

// showsStats is whether that computer tells how busy it is.
func (a *App) showsStats(d sideDevice) bool {
	return d.kind == devPC && a.conn != nil && a.sideConnected(d.pc) && a.snapshot.Host.SystemStats
}

func (a *App) renderHomeStats(c *ui.Context, w float32) {
	t := c.Theme()
	a.askSystemStats()
	s := a.stats.now
	if a.stats.host != a.snapshot.Host.HostID {
		s = protocol.SystemStats{} // the last computer's
	}
	known := s.MemTotal > 0
	num := func(v string) string {
		if !known {
			return "–"
		}
		return v
	}
	percent := func(used, total uint64) (string, float32) {
		if total == 0 {
			return "–", 0
		}
		p := float32(used) / float32(total)
		return fmt.Sprintf("%.0f%%", p*100), p
	}
	line := func(points []float32, top float32) func() {
		return func() { statLine(c, points, top) }
	}
	bar := func(p, high float32) func() {
		return func() {
			col := macAccent(t)
			if p >= high {
				col = t.Danger
			}
			ui.Box(c).FillWidth().Height(5).Radius(2.5).Clip().Background(t.Text.Alpha(0.1)).Children(func() {
				b := ui.Box(c.Key("bar")).Height(5).Radius(2.5).Background(col)
				b.WidthPercent(b.AnimateTo("p", p*100, ui.Animation{Duration: 400 * time.Millisecond}))
			})
		}
	}
	cores := ""
	if s.Cores > 0 {
		cores = fmt.Sprintf(tr("%d 核"), s.Cores)
	}
	mem, memP := percent(s.MemUsed, s.MemTotal)
	disk, diskP := percent(s.DiskUsed, s.DiskTotal)
	unit := 1024.0
	if a.snapshot.Host.OS == "darwin" { // as the Mac itself counts disks
		unit = 1000
	}
	memNote, diskNote := "", ""
	if known {
		memNote = fmt.Sprintf(tr("共 %s"), byteText(float64(s.MemTotal), 1024))
		diskNote = fmt.Sprintf(tr("剩 %s"), byteText(float64(s.DiskTotal-min(s.DiskUsed, s.DiskTotal)), unit))
	}
	cpuPoints, netPoints := a.stats.cpu, a.stats.down
	if !known {
		cpuPoints, netPoints = nil, nil
	}
	cells := []struct {
		key, name, value, note string
		graph                  func()
	}{
		{"cpu", "CPU", num(fmt.Sprintf("%.0f%%", s.CPU)), cores, line(cpuPoints, 100)},
		{"mem", tr("内存"), mem, memNote, bar(memP, 0.95)},
		{"disk", tr("硬盘"), disk, diskNote, bar(diskP, 0.92)},
		{"net", tr("网络"), num("↓ " + byteText(float64(s.NetDown), 1024) + "/s"), num("↑ " + byteText(float64(s.NetUp), 1024) + "/s"), line(netPoints, 0)},
	}
	cols := 4
	if w < 460 {
		cols = 2
	}
	ui.Column(c.Key("home-stats")).Width(w).Radius(12).Background(glassFill(t)).Border(0.5, t.Text.Alpha(0.12)).Children(func() {
		for r := 0; r < len(cells); r += cols {
			ui.Row(c).FillWidth().Height(statsHigh).AlignItems(ui.Stretch).Children(func() {
				for i := r; i < r+cols; i++ {
					it := cells[i]
					if i > r {
						ui.Box(c).Width(1).Margin(16, 0).Background(t.Text.Alpha(0.08)).Shrink(0)
					}
					ui.Column(c.Key("stat-"+it.key)).Grow(1).Basis(0).MinWidth(0).Padding(12, 14).Children(func() {
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, it.name).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(0)
							ui.Text(c, it.note).FontSize(11).TextColor(t.TextMuted.Alpha(0.8)).FontFeatures("tnum").TextAlign(ui.End).Grow(1).MinWidth(0).SingleLine()
						})
						size := float32(18)
						if it.key == "net" {
							size = 14.5
						}
						ui.Row(c).FillWidth().Height(26).AlignItems(ui.Center).Children(func() {
							ui.Text(c, it.value).FontSize(size).FontWeight(600).FontFeatures("tnum").SingleLine()
						})
						ui.Box(c).FillWidth().Grow(1).MinHeight(0).Justify(ui.Center).Children(it.graph)
					})
				}
			})
		}
	})
}

// statLine draws the last points from the right, up to top; 0 is the highest of them.
func statLine(c *ui.Context, points []float32, top float32) {
	col := macAccent(c.Theme())
	if top <= 0 {
		top = 50 << 10 // so that next to nothing doesn't look like much
		for _, p := range points {
			top = max(top, p)
		}
	}
	ui.Box(c).FillWidth().Height(20).Draw(func(p *ui.Painter, r ui.Rect) {
		if len(points) < 2 {
			return
		}
		step := r.W / float32(statsKept-1)
		at := make([][2]float32, len(points))
		for i, v := range points {
			at[i] = [2]float32{r.X + r.W - step*float32(len(points)-1-i), r.Y + r.H - 1 - (r.H-2)*min(v/top, 1)}
		}
		p.StrokePolyline(at, 1.5, col)
	})
}

// byteText is a size with three digits at most: 13.7 GB, 245 GB, 80 KB.
func byteText(n, unit float64) string {
	names := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	i := 0
	for n >= unit && i < len(names)-1 {
		n /= unit
		i++
	}
	if n < 99.5 && i > 0 && math.Abs(n-math.Round(n)) >= 0.05 {
		return fmt.Sprintf("%.1f %s", n, names[i])
	}
	return fmt.Sprintf("%.0f %s", n, names[i])
}
