package uiapp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MARK: - 合盖也保持唤醒 (Mac laptops)
//
// No power assertion holds a MacBook awake with its lid closed; only `pmset disablesleep 1` does, as
// root. As in SleepCat, turning this on asks for an administrator once, to write a sudoers rule that
// allows those two exact commands (on and off) and nothing else; from then on it is silent.
//
// disablesleep outlives the app that set it, so a small shell waits beside the app: when the app
// ends, however it ends, the shell turns it off.

const lidRulePath = "/etc/sudoers.d/anyremote"

// Replaced in tests.
var (
	sudoPath  = "/usr/bin/sudo"
	pmsetPath = "/usr/bin/pmset"
	lidEvery  = 10 * time.Second
)

// sleepDisabled is whether disablesleep is on, whoever set it.
func sleepDisabled() (bool, error) {
	out, err := exec.Command(pmsetPath, "-g").Output()
	if err != nil {
		return false, err
	}
	return parseSleepDisabled(string(out)), nil
}

func parseSleepDisabled(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "SleepDisabled" {
			return f[1] == "1"
		}
	}
	return false
}

func setSleepDisabled(on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	if out, err := exec.Command(sudoPath, "-n", pmsetPath, "-a", "disablesleep", v).CombinedOutput(); err != nil {
		return fmt.Errorf("pmset disablesleep %s: %v %s", v, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// lidRuleInstalled is whether both commands run without a password; it asks nothing.
func lidRuleInstalled() bool {
	for _, v := range []string{"1", "0"} {
		if exec.Command(sudoPath, "-n", "-l", pmsetPath, "-a", "disablesleep", v).Run() != nil {
			return false
		}
	}
	return true
}

func lidRule(uid int) string {
	return fmt.Sprintf("#%d ALL=(root) NOPASSWD: %s -a disablesleep 1, %s -a disablesleep 0", uid, pmsetPath, pmsetPath)
}

// lidRuleScript writes the rule, run as root. visudo checks it first: a broken file there breaks sudo.
func lidRuleScript(uid int) string {
	return `set -e; t=$(/usr/bin/mktemp); trap '/bin/rm -f "$t"' EXIT; ` +
		`/usr/bin/printf '%s\n' '` + lidRule(uid) + `' > "$t"; /usr/sbin/visudo -c -q -f "$t"; ` +
		`/usr/bin/install -m 0440 -o root -g wheel "$t" ` + lidRulePath
}

var errLidCanceled = errors.New("canceled")

// installLidRule asks for an administrator, in macOS's own dialog, and writes the rule.
func installLidRule() error {
	quote := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	out, err := exec.Command("/usr/bin/osascript", "-e", "do shell script "+quote(lidRuleScript(os.Getuid()))+
		" with prompt "+quote(tr("AnyRemote 要让这台 Mac 合上盖子也不睡眠。只需授权这一次。"))+
		" with administrator privileges").CombinedOutput()
	if lidRuleInstalled() {
		return nil
	}
	if strings.Contains(string(out), "-128") {
		return errLidCanceled
	}
	return fmt.Errorf("%v %s", err, strings.TrimSpace(string(out)))
}

// lidKeeper keeps disablesleep on while wanted. All its work is on its own goroutine: pmset is slow.
type lidKeeper struct {
	want   chan bool
	mark   string // a file, there while disablesleep is ours: a crash of the Mac leaves it
	report func(error)
	done   chan struct{} // closed when run ends

	guard   *exec.Cmd // turns it off once guardIn closes, also by the end of this process
	guardIn io.Closer
}

func newLidKeeper(configDir string, report func(error)) *lidKeeper {
	k := &lidKeeper{want: make(chan bool), mark: filepath.Join(configDir, "lid-awake"), report: report, done: make(chan struct{})}
	go k.run()
	return k
}

func (k *lidKeeper) run() {
	defer close(k.done)
	want, last := false, ""
	t := time.NewTicker(lidEvery)
	defer t.Stop()
	for {
		asked := false
		select {
		case w, ok := <-k.want:
			if !ok {
				return
			}
			want, asked = w, true
		case <-t.C: // macOS clears it at times, around sleep and wake
		}
		err := k.sync(want)
		if now := fmt.Sprint(err); asked || now != last {
			last = now
			k.report(err)
		}
	}
}

func (k *lidKeeper) ours() bool {
	_, err := os.Stat(k.mark)
	return err == nil
}

func (k *lidKeeper) sync(want bool) error {
	if !want && !k.ours() {
		return nil
	}
	on, err := sleepDisabled()
	if err != nil {
		return err
	}
	if !want {
		k.endGuard()
		if on, err = sleepDisabled(); err == nil && on { // left by a crash, or the guard failed
			err = setSleepDisabled(false)
		}
		if err == nil {
			err = os.Remove(k.mark)
		}
		return err
	}
	if on && !k.ours() {
		return nil // SleepCat's, or the user's own: not ours to turn off later
	}
	if err := os.WriteFile(k.mark, nil, 0o600); err != nil {
		return err
	}
	if err := k.startGuard(); err != nil {
		return err
	}
	if on {
		return nil
	}
	return setSleepDisabled(true)
}

func (k *lidKeeper) startGuard() error {
	if k.guard != nil {
		return nil
	}
	// $0 -n $1 …: sudo and pmset. Signals are ignored, so logging out doesn't end it early.
	cmd := exec.Command("/bin/sh", "-c", `trap '' HUP INT TERM; /bin/cat >/dev/null; exec "$0" -n "$1" -a disablesleep 0`, sudoPath, pmsetPath)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	k.guard, k.guardIn = cmd, in
	return nil
}

func (k *lidKeeper) endGuard() {
	if k.guard == nil {
		return
	}
	_ = k.guardIn.Close()
	_ = k.guard.Wait()
	k.guard, k.guardIn = nil, nil
}

// applyLidAwake holds the lid's sleep off, or lets go of it.
func (a *App) applyLidAwake(want bool) {
	if a.lid == nil {
		mark := filepath.Join(a.configDir, "lid-awake")
		if _, err := os.Stat(mark); !want && err != nil {
			return // never used
		}
		a.lid = newLidKeeper(a.configDir, func(err error) {
			a.runUI(func() { a.setLidErr(err) })
		})
	}
	k := a.lid
	a.lidSeq++
	seq := a.lidSeq
	go func() {
		// The keeper may be busy with pmset. Only the newest wish goes in.
		a.lidMu.Lock()
		defer a.lidMu.Unlock()
		if seq > a.lidSent {
			a.lidSent = seq
			k.want <- want
		}
	}()
}

func (a *App) setLidErr(err error) {
	a.lidErr = ""
	if err != nil {
		a.lidErr = err.Error()
	}
}

// setLidAwake is the switch. On, it first gets the rule in place; without it the switch stays off.
func (a *App) setLidAwake(on bool) {
	if a.lidAsking {
		return
	}
	a.lidErr = ""
	if !on {
		a.settings.LidAwake = false
		a.saveSettings()
		a.applyKeepAwake()
		return
	}
	a.lidAsking = true
	go func() {
		var err error
		if !lidRuleInstalled() {
			err = installLidRule()
		}
		a.runUI(func() {
			a.lidAsking = false
			if err != nil {
				if !errors.Is(err, errLidCanceled) {
					a.setLidErr(err)
				}
				return
			}
			a.settings.LidAwake = true
			a.saveSettings()
			a.applyKeepAwake()
		})
	}()
}

// lidSubtitle is the line under the switch: what it does, or what went wrong.
func (a *App) lidSubtitle() string {
	switch {
	case a.lidAsking:
		return tr("在弹出的窗口里输入这台 Mac 的管理员密码…")
	case a.lidErr != "" && a.settings.LidAwake:
		return tr("没有生效。关掉再打开，重新授权一次。")
	case a.lidErr != "":
		return tr("没有设置成功，再试一次。") + " " + strconv.Quote(a.lidErr)
	}
	return tr("合上盖子也能连上。Mac 会继续发热、耗电，放进包里前先关掉。第一次打开要输一次管理员密码。")
}
