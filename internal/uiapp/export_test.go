package uiapp

// ConnectTo connects to a computer by its endpoint, for tests outside the package (the app has no
// address to type in: it connects to the account's computers from their rows).
func (a *App) ConnectTo(endpoint string) { a.connectToEndpoint(endpoint) }

func init() {
	tailnetAutoStart = false
	activityAutoReport = false
}
