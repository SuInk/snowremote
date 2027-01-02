//go:build linux && !android

package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jezek/xgb/screensaver"
	"github.com/jezek/xgb/xproto"
)

// Compile-time assertions for Linux phase-3 optional interfaces.
var (
	_ PrivacyCurtain = (*linuxProvider)(nil)
	_ DisplayFitter  = (*x11StreamCtrl)(nil)
)

// linuxPrivacy manages X11 physical monitor blanking via xrandr --brightness 0,
// which dims the physical output without affecting XShm framebuffer capture.
type linuxPrivacy struct {
	mu      sync.Mutex
	on      bool
	outputs []string
}

func (p *linuxProvider) SetPrivacyCurtain(on bool) {
	if p.wl != nil {
		return
	}
	p.privacy.mu.Lock()
	defer p.privacy.mu.Unlock()
	if p.privacy.on == on {
		return
	}
	bin, err := exec.LookPath("xrandr")
	if err != nil || bin == "" {
		return
	}
	env := p.guiEnv()
	if on {
		outs := connectedXRandROutputs(bin, env)
		if len(outs) == 0 {
			return
		}
		var args []string
		for _, out := range outs {
			args = append(args, "--output", out, "--brightness", "0")
		}
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		if err := cmd.Run(); err != nil {
			log.Printf("Linux 隐私屏保开启失败：%v", err)
			return
		}
		p.privacy.on = true
		p.privacy.outputs = outs
		return
	}
	outs := p.privacy.outputs
	if len(outs) == 0 {
		outs = connectedXRandROutputs(bin, env)
	}
	if len(outs) > 0 {
		var args []string
		for _, out := range outs {
			args = append(args, "--output", out, "--brightness", "1")
		}
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		_ = cmd.Run()
	}
	p.privacy.on = false
	p.privacy.outputs = nil
}

func (p *linuxProvider) SetPrivacyLook(look CurtainLook) {
	// X11 brightness blanking dims the physical display output directly; look styles are no-ops.
}

type linuxDisplayFitNote struct {
	Output    string `json:"output"`
	OrigMode  string `json:"orig_mode"`
	AddedMode string `json:"added_mode,omitempty"`
	PID       int    `json:"pid"`
}

var activeLinuxProvider atomic.Pointer[linuxProvider]

func linuxDisplayFitNotePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "anyremote", "xrandr_restore.json")
}

func writeLinuxDisplayFitNote(path string, note linuxDisplayFitNote) {
	if path == "" || note.Output == "" || note.OrigMode == "" {
		return
	}
	if note.PID == 0 {
		note.PID = os.Getpid()
	}
	data, err := json.Marshal(note)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

func clearLinuxDisplayFitNote(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}

func linuxProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// undoLeftDisplayFit restores an X11 output left modified by an earlier SnowRemote process that
// crashed or was killed before restoring its original xrandr mode.
func (p *linuxProvider) undoLeftDisplayFit() {
	if p.wl != nil {
		return
	}
	path := linuxDisplayFitNotePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var note linuxDisplayFitNote
	if err := json.Unmarshal(data, &note); err != nil {
		clearLinuxDisplayFitNote(path)
		return
	}
	if note.PID > 0 && note.PID != os.Getpid() && linuxProcessAlive(note.PID) {
		return
	}
	if note.Output == "" || note.OrigMode == "" {
		clearLinuxDisplayFitNote(path)
		return
	}
	bin, err := exec.LookPath("xrandr")
	if err != nil || bin == "" {
		return
	}
	env := p.guiEnv()
	_, _ = runWithEnv(bin, env, "--output", note.Output, "--mode", note.OrigMode)
	if note.AddedMode != "" {
		_, _ = runWithEnv(bin, env, "--delmode", note.Output, note.AddedMode)
		_, _ = runWithEnv(bin, env, "--rmmode", note.AddedMode)
	}
	clearLinuxDisplayFitNote(path)
	log.Printf("Linux 图形: 上次退出前未还原 %s 分辨率，已自动恢复为 %s", note.Output, note.OrigMode)
}

// linuxDisplayFit temporarily applies a phone-shaped or custom resolution on an X11 output via xrandr,
// and restores the original mode when streaming stops or the host exits.
type linuxDisplayFit struct {
	owner     *x11StreamCtrl
	pending   *time.Timer
	mu        sync.Mutex
	output    string
	origMode  string
	addedMode string
	activeW   int
	activeH   int
}

// A late resize or teardown from an old stream must not change a new viewer's display.
func (p *linuxProvider) beginDisplayFit(c *x11StreamCtrl, opts StreamOptions) {
	p.fit.mu.Lock()
	defer p.fit.mu.Unlock()
	if p.fit.pending != nil {
		p.fit.pending.Stop()
		p.fit.pending = nil
	}
	if opts.FitWidth <= 0 || opts.FitHeight <= 0 {
		if p.fit.owner == nil {
			p.fit.owner = c // a later fit update can resize this stream
			p.restoreCurrentFitLocked()
		}
		return
	}
	p.fit.owner = c
	p.applyFitLocked(opts.WindowID, opts.FitWidth, opts.FitHeight, opts.FitExact)
}

func (p *linuxProvider) endDisplayFit(c *x11StreamCtrl, x *x11Session, cause error) {
	p.fit.mu.Lock()
	defer p.fit.mu.Unlock()
	if p.fit.owner != c {
		return
	}
	p.fit.owner = nil
	grace, explicit := displayGraceFor(cause)
	if explicit || p.fit.output == "" {
		p.restoreCurrentFitLocked()
		return
	}
	since := time.Now()
	var retry *time.Timer
	const interval = 500 * time.Millisecond
	retry = time.AfterFunc(interval, func() {
		restore := time.Since(since) >= grace
		if !restore && x.hasScreenSaver && !x.dead.Load() {
			if info, err := screensaver.QueryInfo(x.c, xproto.Drawable(x.root)).Reply(); err == nil && info != nil {
				restore = time.Duration(info.MsSinceUserInput)*time.Millisecond < time.Since(since)
			}
		}
		p.fit.mu.Lock()
		defer p.fit.mu.Unlock()
		if p.fit.pending != retry {
			return
		}
		if !restore {
			retry.Reset(interval)
			return
		}
		p.fit.pending = nil
		p.restoreCurrentFitLocked()
	})
	p.fit.pending = retry
}

func (p *linuxProvider) applyFitLocked(displayID uint32, width, height int, exact bool) {
	pw, ph := FitScreenSize(width, height, exact)
	if pw <= 0 || ph <= 0 {
		p.restoreCurrentFitLocked()
		return
	}
	bin, err := exec.LookPath("xrandr")
	if err != nil || bin == "" {
		return
	}
	env := p.guiEnv()

	targetOut := p.resolveOutputName(displayID, bin, env)
	if targetOut == "" || (p.fit.output == targetOut && p.fit.activeW == pw && p.fit.activeH == ph) {
		return
	}

	// If switching outputs, restore the previous one first.
	if p.fit.output != "" && p.fit.output != targetOut {
		p.restoreDisplayFitLocked(bin, env)
	}

	outBytes, err := runWithEnv(bin, env, "--query")
	if err != nil {
		return
	}
	query := string(outBytes)
	if p.fit.output == "" {
		orig := parseActiveModeForOutput(query, targetOut)
		if orig == "" {
			return
		}
		p.fit.output = targetOut
		p.fit.origMode = orig
	}

	wantName := fmt.Sprintf("%dx%d", pw, ph)
	writeLinuxDisplayFitNote(linuxDisplayFitNotePath(), linuxDisplayFitNote{
		Output:    p.fit.output,
		OrigMode:  p.fit.origMode,
		AddedMode: p.fit.addedMode,
	})
	if outputHasMode(query, targetOut, wantName) {
		if _, err := runWithEnv(bin, env, "--output", targetOut, "--mode", wantName); err == nil {
			p.fit.activeW, p.fit.activeH = pw, ph
			return
		}
	}

	// Create a temporary CVT mode via cvt + xrandr --newmode / --addmode.
	cvtBin, err := exec.LookPath("cvt")
	if err != nil || cvtBin == "" {
		return
	}
	cvtOut, err := runWithEnv(cvtBin, env, fmt.Sprintf("%d", pw), fmt.Sprintf("%d", ph), "60")
	if err != nil {
		return
	}
	modeArgs := parseCVTModeline(string(cvtOut))
	if len(modeArgs) < 2 {
		return
	}
	modeName := fmt.Sprintf("anyremote_%dx%d", pw, ph)
	modeArgs[0] = modeName

	// Clean any stale previous custom mode before adding a new one.
	if p.fit.addedMode != "" && p.fit.addedMode != modeName {
		_, _ = runWithEnv(bin, env, "--delmode", targetOut, p.fit.addedMode)
		_, _ = runWithEnv(bin, env, "--rmmode", p.fit.addedMode)
		p.fit.addedMode = ""
	}

	_, _ = runWithEnv(bin, env, append([]string{"--newmode"}, modeArgs...)...)
	if _, err := runWithEnv(bin, env, "--addmode", targetOut, modeName); err != nil {
		return
	}
	if _, err := runWithEnv(bin, env, "--output", targetOut, "--mode", modeName); err != nil {
		_, _ = runWithEnv(bin, env, "--delmode", targetOut, modeName)
		_, _ = runWithEnv(bin, env, "--rmmode", modeName)
		return
	}
	p.fit.addedMode = modeName
	p.fit.activeW, p.fit.activeH = pw, ph
	writeLinuxDisplayFitNote(linuxDisplayFitNotePath(), linuxDisplayFitNote{
		Output:    p.fit.output,
		OrigMode:  p.fit.origMode,
		AddedMode: p.fit.addedMode,
	})
}

func (p *linuxProvider) restoreDisplayFit() {
	if p.wl != nil {
		return
	}
	p.fit.mu.Lock()
	defer p.fit.mu.Unlock()
	p.fit.owner = nil
	if p.fit.pending != nil {
		p.fit.pending.Stop()
		p.fit.pending = nil
	}
	p.restoreCurrentFitLocked()
}

func (p *linuxProvider) restoreCurrentFitLocked() {
	if p.fit.output == "" {
		return
	}
	bin, err := exec.LookPath("xrandr")
	if err != nil || bin == "" {
		p.fit.output = ""
		p.fit.origMode = ""
		p.fit.addedMode = ""
		p.fit.activeW, p.fit.activeH = 0, 0
		return
	}
	p.restoreDisplayFitLocked(bin, p.guiEnv())
}

func (p *linuxProvider) restoreDisplayFitLocked(bin string, env []string) {
	if p.fit.output != "" && p.fit.origMode != "" {
		_, _ = runWithEnv(bin, env, "--output", p.fit.output, "--mode", p.fit.origMode)
	}
	if p.fit.output != "" && p.fit.addedMode != "" {
		_, _ = runWithEnv(bin, env, "--delmode", p.fit.output, p.fit.addedMode)
		_, _ = runWithEnv(bin, env, "--rmmode", p.fit.addedMode)
	}
	p.fit.output = ""
	p.fit.origMode = ""
	p.fit.addedMode = ""
	p.fit.activeW, p.fit.activeH = 0, 0
	clearLinuxDisplayFitNote(linuxDisplayFitNotePath())
}

func (p *linuxProvider) resolveOutputName(displayID uint32, xrandrBin string, env []string) string {
	if displayID == x11AllDisplaysID {
		return ""
	}
	if x, err := p.session(); err == nil {
		mons := x.randrMonitors()
		idx := int(displayID&^0x80000000) - 1
		if idx >= 0 && idx < len(mons) && mons[idx].name != "" {
			return mons[idx].name
		}
		if len(mons) > 0 && mons[0].name != "" {
			return mons[0].name
		}
	}
	outs := connectedXRandROutputs(xrandrBin, env)
	if len(outs) > 0 {
		return outs[0]
	}
	return ""
}

func runWithEnv(bin string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	return cmd.Output()
}

func connectedXRandROutputs(xrandrBin string, env []string) []string {
	out, err := runWithEnv(xrandrBin, env, "--query")
	if err != nil {
		return nil
	}
	return parseConnectedOutputs(string(out))
}

func parseConnectedOutputs(query string) []string {
	var outs []string
	for _, line := range strings.Split(query, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "connected" {
			outs = append(outs, fields[0])
		}
	}
	return outs
}

var xrandrModeLineRe = regexp.MustCompile(`^\s+(\d+x\d+)\s+.*\*`)

func parseActiveModeForOutput(query, output string) string {
	inOut := false
	for _, line := range strings.Split(query, "\n") {
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			fields := strings.Fields(line)
			inOut = len(fields) >= 2 && fields[0] == output && fields[1] == "connected"
			continue
		}
		if !inOut {
			continue
		}
		if m := xrandrModeLineRe.FindStringSubmatch(line); len(m) == 2 {
			return m[1]
		}
	}
	return ""
}

func outputHasMode(query, output, mode string) bool {
	inOut := false
	for _, line := range strings.Split(query, "\n") {
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			fields := strings.Fields(line)
			inOut = len(fields) >= 2 && fields[0] == output && fields[1] == "connected"
			continue
		}
		if !inOut {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == mode {
			return true
		}
	}
	return false
}

// parseCVTModeline extracts the tokens after "Modeline" from `cvt` output.
func parseCVTModeline(cvtOutput string) []string {
	for _, line := range strings.Split(cvtOutput, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Modeline ") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "Modeline "))
		if len(fields) >= 2 {
			fields[0] = strings.Trim(fields[0], `"`)
			return fields
		}
	}
	return nil
}
