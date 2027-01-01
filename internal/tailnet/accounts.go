package tailnet

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Account is one Tailscale (or Headscale) sign-in this device keeps. One is in use at a time; the
// others keep their keys, so going back to one needs no new sign-in.
type Account struct {
	ID         string `json:"id"`
	ControlURL string `json:"controlURL,omitempty"` // Headscale's address, "" for Tailscale's own
	// What the control server said of who signed in; empty until the sign-in is done.
	Login   string `json:"login,omitempty"`
	Name    string `json:"name,omitempty"`
	Picture string `json:"picture,omitempty"`
	Tailnet string `json:"tailnet,omitempty"`
}

// SignedIn reports whether the account's sign-in was ever finished.
func (a Account) SignedIn() bool { return a.Login != "" || a.Tailnet != "" }

// firstAccount is the ID of the account kept where the only one was, before there could be several.
const firstAccount = "1"

// Accounts are the sign-ins kept in a directory, and which one is in use.
type Accounts struct {
	root     string // the first account's node lives here, the others' beside it
	hostname string

	run sync.Mutex // one change of account at a time

	mu     sync.Mutex
	list   []Account
	active string
	back   string // the account in use before one was being added
}

type accountsFile struct {
	Active   string    `json:"active"`
	Accounts []Account `json:"accounts"`
}

// OpenAccounts reads the accounts kept by root, the directory the only node used to live in.
func OpenAccounts(root, hostname string) *Accounts {
	a := &Accounts{root: root, hostname: hostname}
	var f accountsFile
	if b, err := os.ReadFile(a.file()); err == nil && json.Unmarshal(b, &f) == nil {
		a.list, a.active = f.Accounts, f.Active
	}
	if len(a.list) > 0 && a.indexLocked(a.active) < 0 {
		a.active = a.list[0].ID
	}
	return a
}

func (a *Accounts) file() string { return a.root + "-accounts.json" }

func (a *Accounts) dir(id string) string {
	if id == firstAccount {
		return a.root
	}
	return a.root + "-" + filepath.Base(id)
}

func (a *Accounts) indexLocked(id string) int {
	return slices.IndexFunc(a.list, func(x Account) bool { return x.ID == id })
}

func (a *Accounts) saveLocked() {
	b, err := json.Marshal(accountsFile{Active: a.active, Accounts: a.list})
	if err != nil {
		return
	}
	tmp := a.file() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, a.file())
	}
}

// List is the accounts whose sign-in was finished, in the order they were added, and the one in use
// ("" while another is being added).
func (a *Accounts) List() (list []Account, active string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.list {
		if x.SignedIn() {
			list = append(list, x)
			if x.ID == a.active {
				active = x.ID
			}
		}
	}
	return list, active
}

// Start runs the node of the account in use. controlURL is for the first one, when there is none yet.
func (a *Accounts) Start(controlURL string) error {
	a.run.Lock()
	defer a.run.Unlock()
	a.mu.Lock()
	if len(a.list) == 0 {
		a.list, a.active = []Account{{ID: firstAccount, ControlURL: CleanControlURL(controlURL)}}, firstAccount
		a.saveLocked()
	}
	a.mu.Unlock()
	return a.start()
}

func (a *Accounts) start() error {
	a.mu.Lock()
	i := a.indexLocked(a.active)
	if i < 0 {
		a.mu.Unlock()
		return errors.New("tailnet: no account")
	}
	acc := a.list[i]
	a.mu.Unlock()
	return Start(Config{Dir: a.dir(acc.ID), Hostname: a.hostname, ControlURL: acc.ControlURL})
}

// SetHostname updates the active node in place. Other accounts pick up the
// new name the next time they start, each with its original state directory.
func (a *Accounts) SetHostname(hostname string) error {
	a.run.Lock()
	defer a.run.Unlock()
	a.hostname = hostname
	a.mu.Lock()
	dir := a.dir(a.active)
	a.mu.Unlock()
	return renameRunning(dir, hostname)
}

// Add starts signing in to another account, at Headscale's controlURL or Tailscale's own (""). The one
// in use is stopped meanwhile; Cancel goes back to it.
func (a *Accounts) Add(controlURL string) error {
	a.run.Lock()
	defer a.run.Unlock()
	controlURL = CleanControlURL(controlURL)
	a.mu.Lock()
	// A second click (or restoring a login after restart) must not delete the
	// machine key while the browser is still authorizing it.
	if i := a.indexLocked(a.active); i >= 0 && !a.list[i].SignedIn() && a.list[i].ControlURL == controlURL {
		a.mu.Unlock()
		return a.start()
	}
	if i := a.indexLocked(a.active); i >= 0 && a.list[i].SignedIn() {
		a.back = a.active
	}
	a.mu.Unlock()
	Stop()
	a.dropUnfinished()
	a.mu.Lock()
	id := firstAccount
	if len(a.list) > 0 {
		id = newAccountID()
	}
	a.list = append(a.list, Account{ID: id, ControlURL: controlURL})
	a.active = id
	a.saveLocked()
	a.mu.Unlock()
	return a.start()
}

// Cancel gives up adding an account and goes back to the one in use before.
func (a *Accounts) Cancel() error {
	a.run.Lock()
	defer a.run.Unlock()
	a.mu.Lock()
	i := a.indexLocked(a.active)
	adding, back := i >= 0 && !a.list[i].SignedIn(), a.back
	a.mu.Unlock()
	if !adding || back == "" {
		return nil
	}
	return a.use(back)
}

// Use switches to another account.
func (a *Accounts) Use(id string) error {
	a.run.Lock()
	defer a.run.Unlock()
	return a.use(id)
}

func (a *Accounts) use(id string) error {
	a.mu.Lock()
	if a.indexLocked(id) < 0 {
		a.mu.Unlock()
		return errors.New("tailnet: no such account")
	}
	changed := a.active != id
	a.active, a.back = id, ""
	a.saveLocked()
	a.mu.Unlock()
	if changed {
		Stop()
		a.dropUnfinished()
	}
	return a.start()
}

// Remove signs an account out and forgets it. One not in use has to run for a moment, to tell its
// server; without a network it is forgotten on this device only. Another account, if there is one,
// takes the place of the one that was in use.
func (a *Accounts) Remove(id string) error {
	a.run.Lock()
	defer a.run.Unlock()
	a.mu.Lock()
	i := a.indexLocked(id)
	was := a.active
	if i < 0 {
		a.mu.Unlock()
		return errors.New("tailnet: no such account")
	}
	acc := a.list[i]
	a.mu.Unlock()

	if id != was {
		if err := Start(Config{Dir: a.dir(id), Hostname: a.hostname, ControlURL: acc.ControlURL}); err == nil {
			waitUp(signOutWait)
		}
	}
	err := logoutDir(a.dir(id))

	a.mu.Lock()
	a.list = slices.DeleteFunc(a.list, func(x Account) bool { return x.ID == id })
	if id == was {
		a.active = ""
		for _, x := range a.list {
			if x.SignedIn() {
				a.active = x.ID
				break
			}
		}
	}
	if a.back == id {
		a.back = ""
	}
	if a.active == "" { // the last one: ready for a first sign-in again
		// Stay in the same slot and on the same control server. The next
		// sign-in should reuse the machine, never the previous authorization.
		a.list, a.active = []Account{{ID: id, ControlURL: acc.ControlURL}}, id
	} else {
		// A removed secondary slot will never be used again.
		err = errors.Join(err, os.RemoveAll(a.dir(id)))
	}
	a.saveLocked()
	a.mu.Unlock()
	if e := a.start(); err == nil {
		err = e
	}
	return err
}

// signOutWait is how long an account not in use gets to come up to be signed out.
const signOutWait = 10 * time.Second

func waitUp(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if s := Current().State; s == StateRunning || s == StateNeedsLogin || s == StateError {
			return
		}
	}
}

// Note keeps what the status says of who is signed in, and reports whether that was news.
func (a *Accounts) Note(st Status) bool {
	if st.Login == "" && st.Tailnet == "" { // known once signed in, before anything can be reached
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	i := a.indexLocked(a.active)
	// A status of the account used before may still come in after a switch.
	if i < 0 || st.dir != a.dir(a.active) {
		return false
	}
	x := a.list[i]
	x.Login, x.Name, x.Picture, x.Tailnet = st.Login, st.DisplayName, st.Picture, st.Tailnet
	if x == a.list[i] {
		return false
	}
	a.list[i] = x
	// Signed in to again as another account: one entry for it, with the keys made last.
	a.list = slices.DeleteFunc(a.list, func(o Account) bool {
		if o.ID == x.ID || o.ControlURL != x.ControlURL || o.Login != x.Login || o.Tailnet != x.Tailnet {
			return false
		}
		_ = os.RemoveAll(a.dir(o.ID))
		return true
	})
	a.back = ""
	a.saveLocked()
	return true
}

// dropUnfinished forgets the sign-ins that were started and never finished, but for the one in use.
func (a *Accounts) dropUnfinished() {
	a.mu.Lock()
	defer a.mu.Unlock()
	keep := a.active
	if i := a.indexLocked(keep); i >= 0 && !a.list[i].SignedIn() {
		keep = ""
	}
	a.list = slices.DeleteFunc(a.list, func(x Account) bool {
		if x.SignedIn() || x.ID == keep {
			return false
		}
		_ = os.RemoveAll(a.dir(x.ID))
		return true
	})
}

func newAccountID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// CleanControlURL is a control server's address as typed, with its scheme and without a slash at the end.
func CleanControlURL(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	return s
}
