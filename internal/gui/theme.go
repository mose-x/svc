package gui

// ApplyWindowTheme syncs the native window chrome with the app theme mode
// ("system", "dark", "light"). Wails v2 implements WindowSet*Theme only on
// Windows; the macOS and Linux frontends are empty functions, so the platform
// files here talk to the toolkit directly via purego (no cgo — CI keeps
// CGO_ENABLED=0). "system" must UNPIN the chrome so the webview's
// prefers-color-scheme keeps following the OS; pinning an appearance in
// system mode would freeze the frontend's reactive system detection.
func (a *App) ApplyWindowTheme(mode string) {
	logCall("ApplyWindowTheme(" + mode + ")")
	applyWindowTheme(a.ctx, mode)
}

// backgroundIsDark decides the pre-paint window background. "system" follows
// the OS appearance instead of always painting dark (a light system used to
// get a dark flash before the WebView's first paint). Unknown values behave
// like "system", matching the settings default.
func backgroundIsDark(theme string, systemDark bool) bool {
	switch theme {
	case "light":
		return false
	case "dark":
		return true
	default:
		return systemDark
	}
}
