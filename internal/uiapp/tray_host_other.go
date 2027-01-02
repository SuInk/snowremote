//go:build !linux || android

package uiapp

func (a *App) startTray() { a.runUI(a.syncTray) }
