package platform

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// The app runs with a user's ordinary rights, and Windows keeps those from the windows of an
// administrator's programs (elevated_windows.go) and from its own secure desktop: the prompt that
// allows a program to be one, and the lock screen. Turned on, once and through that very prompt, a
// service reaches them for the app:
//
//	-admin-control on|off SID   run as administrator: puts the service in place, or takes it away
//	-admin-service              the service; it only keeps a helper in each session of such a user
//	-admin-helper SID APP       the helper, with the system's rights on the user's screen
//	                            (adminhelper_windows.go); it does a few fixed things for APP
//
//	-admin-console SID APP SOURCE    sign-in screen only, for the disconnected RDP session
//
// All are this same program, copied to Program Files: what an ordinary program can change must
// not run with the system's rights.

const (
	adminService = "AnyRemoteAdmin"
	adminVersion = 2 // console sign-in requires explicit authorization of the new service
	adminExe     = "AnyRemoteAdmin.exe"
	adminKey     = `SOFTWARE\AnyRemote\AdminControl` // a key for each user (SID) that turned it on
	adminGone    = 10 * time.Minute                  // an app missing for as long was uninstalled
)

// RunHelper does what the app was started again to do, and quits, when its arguments ask for that.
func RunHelper(args []string) {
	if len(args) < 2 {
		return
	}
	var err error
	switch {
	case args[1] == "-allow-lan" && len(args) == 2: // firewall_windows.go
		var exe string
		if exe, err = os.Executable(); err == nil {
			err = openLAN(exe, true)
		}
	case args[1] == "-admin-control" && len(args) == 4:
		if args[2] == "on" {
			err = installAdmin(args[3])
		} else {
			err = removeAdmin(args[3])
		}
	case args[1] == "-admin-service":
		err = svc.Run(adminService, &adminKeeper{})
	case args[1] == "-admin-helper" && len(args) == 4:
		err = runAdminHelper(args[2], args[3], 0)
	case args[1] == "-admin-console" && len(args) == 5:
		source, parseErr := strconv.ParseUint(args[4], 10, 32)
		if parseErr != nil || source == 0 || uint32(source) == ownSession() {
			os.Exit(1)
		}
		err = runAdminHelper(args[2], args[3], uint32(source))
	default:
		return
	}
	if err != nil {
		log.Printf("%s: %v", args[1], err)
		var step adminStep
		if errors.As(err, &step) {
			os.Exit(step.code)
		}
		os.Exit(1)
	}
	os.Exit(0)
}

// adminStep is what failed, told by the exit code: the app started the installer and only sees that.
type adminStep struct {
	code int
	err  error
}

func (s adminStep) Error() string { return fmt.Sprintf("step %d: %v", s.code, s.err) }

func ownSID() string {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}

// AdminControl is whether it is on for this user.
func AdminControl() AdminState {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, adminKey+`\`+ownSID(), registry.QUERY_VALUE)
	if err != nil {
		return AdminOff
	}
	app, _, _ := k.GetStringValue("App")
	proto, _, _ := k.GetIntegerValue("Protocol")
	k.Close()
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(app, exe) || !adminRunning() {
		return AdminBroken
	}
	if proto != adminVersion {
		return AdminUpdate
	}
	return AdminOn
}

func adminRunning() bool {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(m)
	s, err := windows.OpenService(m, windows.StringToUTF16Ptr(adminService), windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	return windows.QueryServiceStatus(s, &st) == nil &&
		(st.CurrentState == windows.SERVICE_RUNNING || st.CurrentState == windows.SERVICE_START_PENDING)
}

// SetAdminControl turns it on or off. Windows asks the person at the computer first; it returns once
// that is answered and done.
func SetAdminControl(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	what := "off"
	if on {
		what = "on"
	}
	code, err := runElevated(exe, "-admin-control "+what+" "+ownSID())
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("代码 %d", code)
	}
	if on { // the helper takes a moment
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end) && !adminInput.up(); {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return nil
}

var pShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// runElevated runs a program as administrator, which has Windows ask, and waits for its exit code.
func runElevated(exe, args string) (uint32, error) {
	type shellExecuteInfo struct {
		Size, Mask             uint32
		Hwnd                   uintptr
		Verb, File, Args, Dir  *uint16
		Show                   int32
		InstApp, IDList, Class uintptr
		ClassKey               uintptr
		HotKey                 uint32
		Icon                   uintptr
		Process                windows.Handle
	}
	const noCloseProcess, noConsole = 0x40, 0x8000
	in := shellExecuteInfo{Mask: noCloseProcess | noConsole, Verb: windows.StringToUTF16Ptr("runas"),
		File: windows.StringToUTF16Ptr(exe), Args: windows.StringToUTF16Ptr(args)}
	in.Size = uint32(unsafe.Sizeof(in))
	if ok, _, err := pShellExecuteExW.Call(uintptr(unsafe.Pointer(&in))); ok == 0 {
		if err == windows.ERROR_CANCELLED {
			return 0, ErrAdminDeclined
		}
		return 0, err
	}
	defer windows.CloseHandle(in.Process)
	if _, err := windows.WaitForSingleObject(in.Process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err := windows.GetExitCodeProcess(in.Process, &code)
	return code, err
}

func adminDir() (string, error) {
	pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	return filepath.Join(pf, "AnyRemote Admin"), err
}

// installAdmin puts the service in place for a user, over an older one.
func installAdmin(sid string) error {
	if _, err := windows.StringToSid(sid); err != nil {
		return adminStep{2, err}
	}
	exe, err := os.Executable()
	if err != nil {
		return adminStep{2, err}
	}
	dir, err := adminDir()
	if err != nil {
		return adminStep{3, err}
	}
	m, err := mgr.Connect()
	if err != nil {
		return adminStep{4, err}
	}
	defer m.Disconnect()
	s, err := m.OpenService(adminService)
	if err == nil {
		stopAdmin(s)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return adminStep{3, err}
	}
	to := filepath.Join(dir, adminExe)
	if err := copyFile(exe, to); err != nil {
		return adminStep{3, err}
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, adminKey+`\`+sid, registry.SET_VALUE)
	if err != nil {
		return adminStep{5, err}
	}
	err = errors.Join(k.SetStringValue("App", exe), k.SetDWordValue("Protocol", adminVersion))
	k.Close()
	if err != nil {
		return adminStep{5, err}
	}
	if s == nil {
		s, err = m.CreateService(adminService, to, mgr.Config{
			StartType:   mgr.StartAutomatic,
			DisplayName: "AnyRemote 管理员权限",
			Description: "让 AnyRemote 能操作以管理员身份运行的窗口、Windows 的确认框和锁屏。在 AnyRemote 的设置里关闭。",
		}, "-admin-service")
		if err != nil {
			return adminStep{6, err}
		}
	}
	defer s.Close()
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}}, 86400)
	if err := s.Start(); err != nil {
		return adminStep{7, err}
	}
	if err := openLAN(exe, false); err != nil { // the person has said yes to Windows once already
		log.Printf("firewall: %v", err)
	}
	return nil
}

// removeAdmin turns it off for a user, and takes the service away with the last one.
func removeAdmin(sid string) error {
	if err := registry.DeleteKey(registry.LOCAL_MACHINE, adminKey+`\`+sid); err != nil && err != registry.ErrNotExist {
		return adminStep{5, err}
	}
	if len(adminUsers()) > 0 {
		return nil
	}
	m, err := mgr.Connect()
	if err != nil {
		return adminStep{4, err}
	}
	defer m.Disconnect()
	if s, err := m.OpenService(adminService); err == nil {
		stopAdmin(s)
		err = s.Delete()
		s.Close()
		if err != nil && err != windows.ERROR_SERVICE_MARKED_FOR_DELETE {
			return adminStep{6, err}
		}
	}
	cleanAdmin()
	return nil
}

// cleanAdmin deletes what installAdmin made. A program that still runs, the service itself, goes at the
// next start: under another name, as by then it may be installed anew.
func cleanAdmin() {
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, adminKey)
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, `SOFTWARE\AnyRemote`)
	dir, err := adminDir()
	if err != nil {
		return
	}
	for _, p := range []string{filepath.Join(dir, adminExe), filepath.Join(dir, adminExe+".new"), dir} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			if old := fmt.Sprintf("%s.%d.old", p, time.Now().Unix()); p != dir && os.Rename(p, old) == nil {
				p = old
			}
			_ = windows.MoveFileEx(windows.StringToUTF16Ptr(p), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		}
	}
}

func stopAdmin(s *mgr.Service) {
	if _, err := s.Control(svc.Stop); err != nil {
		return
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if st, err := s.Query(); err != nil || st.State == svc.Stopped {
			break
		}
	}
	time.Sleep(200 * time.Millisecond) // its program's file is let go of
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to+".new", b, 0o755); err != nil {
		return err
	}
	for i := 0; ; i++ {
		if err = os.Rename(to+".new", to); err == nil || i == 20 {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// adminUsers are the users it is on for, by SID, with the app of each.
func adminUsers() map[string]string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, adminKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	sids, _ := k.ReadSubKeyNames(-1)
	users := map[string]string{}
	for _, sid := range sids {
		if u, err := registry.OpenKey(k, sid, registry.QUERY_VALUE); err == nil {
			if app, _, err := u.GetStringValue("App"); err == nil {
				users[sid] = app
			}
			u.Close()
		}
	}
	return users
}

// ---- the service ----

// adminKeeper keeps a helper running in every session of a user it is on for.
type adminKeeper struct {
	job          windows.Handle // the helpers end with the service
	helpers      map[uint32]adminChild
	rdp          map[uint32]string // last active transport by session and SID, before WTS clears it
	login        loginRoute
	loginProcess windows.Handle
	missing      map[string]time.Time // apps that aren't where they were, since when
}

type adminChild struct {
	sid     string
	process windows.Handle
}

func (k *adminKeeper) Execute(_ []string, asks <-chan svc.ChangeRequest, state chan<- svc.Status) (bool, uint32) {
	state <- svc.Status{State: svc.StartPending}
	k.helpers, k.missing = map[uint32]adminChild{}, map[string]time.Time{}
	if job, err := windows.CreateJobObject(nil, nil); err == nil {
		k.job = job
		in := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		in.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&in)), uint32(unsafe.Sizeof(in))); err != nil {
			windows.CloseHandle(job)
			k.job = 0
		}
	}
	state <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptSessionChange}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		if !k.keep() {
			k.end()
			if m, err := mgr.Connect(); err == nil {
				if s, err := m.OpenService(adminService); err == nil {
					_ = s.Delete()
					s.Close()
				}
				m.Disconnect()
			}
			cleanAdmin()
			return false, 0
		}
		select {
		case <-t.C:
		case r := <-asks:
			switch r.Cmd {
			case svc.Interrogate:
				state <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				state <- svc.Status{State: svc.StopPending}
				k.end()
				return false, 0
			}
		}
	}
}

func (k *adminKeeper) end() {
	k.stopLogin()
	for id := range k.helpers {
		k.stop(id)
	}
	if k.job != 0 {
		windows.CloseHandle(k.job)
	}
}

func (k *adminKeeper) stop(session uint32) {
	c := k.helpers[session]
	_ = windows.TerminateProcess(c.process, 0)
	_, _ = windows.WaitForSingleObject(c.process, 2000)
	windows.CloseHandle(c.process)
	delete(k.helpers, session)
}

// keep has the helpers match the sessions. It is false once nobody uses it any more: the app was
// uninstalled, which happens without the rights to take the service away too.
func (k *adminKeeper) keep() bool {
	users := adminUsers()
	for sid, app := range users {
		if _, err := os.Stat(app); err == nil || !os.IsNotExist(err) {
			delete(k.missing, sid)
			continue
		}
		since, known := k.missing[sid]
		if !known {
			k.missing[sid] = time.Now()
		} else if time.Since(since) > adminGone {
			_ = registry.DeleteKey(registry.LOCAL_MACHINE, adminKey+`\`+sid)
			delete(users, sid)
		}
	}
	want := map[uint32]string{}
	sessions := userSessions()
	for id, s := range sessions {
		if users[s.sid] != "" {
			want[id] = s.sid
		}
	}
	k.keepLogin(sessions, users)
	for id, c := range k.helpers {
		if ev, _ := windows.WaitForSingleObject(c.process, 0); want[id] != c.sid || ev == windows.WAIT_OBJECT_0 {
			k.stop(id)
		}
	}
	for id, sid := range want {
		if _, there := k.helpers[id]; there {
			continue
		}
		if p, err := startAdminHelper(id, sid, users[sid], 0); err == nil {
			if k.job != 0 {
				_ = windows.AssignProcessToJobObject(k.job, p)
			}
			k.helpers[id] = adminChild{sid, p}
		}
	}
	return len(users) > 0
}

// userSessions are the sessions somebody is signed in to, with who.
func userSessions() map[uint32]adminSession {
	var list *windows.WTS_SESSION_INFO
	var n uint32
	if windows.WTSEnumerateSessions(0, 0, 1, &list, &n) != nil {
		return nil
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(list)))
	out := map[uint32]adminSession{}
	for _, s := range unsafe.Slice(list, n) {
		if sid := sessionSID(s.SessionID); sid != "" {
			out[s.SessionID] = adminSession{sid, s.State}
		}
	}
	return out
}

// startAdminHelper starts the helper on a session's screen with the service's own rights.
func startAdminHelper(session uint32, sid, app string, source uint32) (windows.Handle, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	var own, tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &own); err != nil {
		return 0, err
	}
	defer own.Close()
	if err := windows.DuplicateTokenEx(own, windows.MAXIMUM_ALLOWED, nil, windows.SecurityIdentification, windows.TokenPrimary, &tok); err != nil {
		return 0, err
	}
	defer tok.Close()
	if err := windows.SetTokenInformation(tok, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		return 0, err
	}
	args, desktop := []string{exe, "-admin-helper", sid, app}, `winsta0\default`
	if source != 0 {
		args = []string{exe, "-admin-console", sid, app, strconv.FormatUint(uint64(source), 10)}
		desktop = `winsta0\Winlogon`
	}
	line := windows.ComposeCommandLine(args)
	si := windows.StartupInfo{Desktop: windows.StringToUTF16Ptr(desktop)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	const noWindow = 0x08000000
	if err := windows.CreateProcessAsUser(tok, windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(line), nil, nil, false,
		noWindow, nil, windows.StringToUTF16Ptr(filepath.Dir(exe)), &si, &pi); err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}
