package uiapp

import (
	"errors"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Windows installs a native launcher. Other platforms and headless tests use
// the toolkit's browser and completion handler.
var launchSignInBrowser func(string) error

func validSignInURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") &&
		u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "\\\" \t\r\n")
}

func (a *App) openSignInURL(c *ui.Context, raw string, done func(error)) {
	if launchSignInBrowser == nil || a.win == nil {
		c.OpenURLThen(raw, done)
		return
	}
	if !validSignInURL(raw) {
		done(errors.New("invalid sign-in link"))
		return
	}
	go func() {
		err := launchSignInBrowser(raw)
		a.runUI(func() { done(err) })
	}()
}
