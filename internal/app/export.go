package app

// EnableBuiltinAPIDefaultOn starts the built-in API on first run when there is
// no saved configuration yet.
func (a *App) EnableBuiltinAPIDefaultOn() {
	a.builtinAPIDefaultOn = true
}

// InitLocalBackend opens the single-user database and loads settings.
func (a *App) InitLocalBackend() error {
	return a.initLocalBackend()
}

// CloseLocalBackend closes the local database.
func (a *App) CloseLocalBackend() error {
	return a.closeLocalBackend()
}

// StopBuiltinAPIServer stops the built-in HTTP API service.
func (a *App) StopBuiltinAPIServer() {
	a.stopBuiltinAPIServer()
}

// StopAllProcesses kills every browser process launched by this desktop app.
func (a *App) StopAllProcesses() {
	a.stopAllProcesses()
}

// View builds the root UI view.
func (a *App) View() {
	a.view()
}

// InitLocale wires the host locale setter and applies the chosen locale.
func (a *App) InitLocale(setter func(string), chosen string) {
	a.localeSetter = setter
	a.languageChoice.Set(chosen)
}

// OnLocaleChanged refreshes locale-dependent transient UI state.
func (a *App) OnLocaleChanged() {
	a.onLocaleChanged()
}
