//go:build linux

package gui

import "github.com/ebitengine/purego"

// SetLinuxProgramName sets g_set_prgname("SVC") BEFORE wails.Run initializes
// GTK. Wails v2 sets ProgramName from options.Linux only after the window
// exists, which is too late: GTK fixes WM_CLASS from the default prgname
// (argv[0], "svc" -> class "Svc") at window creation, so the desktop's
// StartupWMClass=SVC never matches and the taskbar shows a generic icon and
// the lowercase name. Setting it early makes WM_CLASS "SVC","SVC".
// No-op when glib is not loaded (headless CLI, CGO_ENABLED=0 test builds).
func SetLinuxProgramName() {
	glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_LAZY)
	if err != nil {
		return
	}
	var setPrgname func(name *byte)
	purego.RegisterLibFunc(&setPrgname, glib, "g_set_prgname")
	name := append([]byte("SVC"), 0)
	setPrgname(&name[0])
}
