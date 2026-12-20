//go:build linux

package gui

import (
	"context"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Linux: Wails v2's WindowSet*Theme are no-ops. Toggle GTK's
// gtk-application-prefer-dark-theme on the default GtkSettings, marshalled
// onto the GTK main loop with g_idle_add (bindings arrive on other threads).
// Limitation (documented in the README): Wails v2 uses server-side
// decorations, so the WM draws the title bar from the SYSTEM theme; this
// setting themes the app interior and GTK dialogs. "system" and "light" both
// clear the preference (GTK3 has no force-light; the theme decides).
// purego keeps this cgo-free; when the GTK libraries are not loaded (CLI mode
// on a headless machine, CGO_ENABLED=0 test builds) this is a silent no-op.

var (
	themeOnce sync.Once
	themeOK   bool

	gtkSettingsGetDefault func() uintptr
	gObjectSet            func(obj, prop uintptr, val int32, terminator uintptr)
	gIdleAdd              func(fn, data uintptr) uint32

	idleCallback uintptr
)

func initTheme() {
	themeOnce.Do(func() {
		gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&gtkSettingsGetDefault, gtk, "gtk_settings_get_default")
		purego.RegisterLibFunc(&gObjectSet, gobj, "g_object_set")
		purego.RegisterLibFunc(&gIdleAdd, glib, "g_idle_add")
		idleCallback = purego.NewCallback(func(data uintptr) int32 {
			settings := gtkSettingsGetDefault()
			if settings != 0 {
				prop := append([]byte("gtk-application-prefer-dark-theme"), 0)
				gObjectSet(settings, uintptr(unsafe.Pointer(&prop[0])), int32(data), 0)
				runtime.KeepAlive(prop)
			}
			return 0 // G_SOURCE_REMOVE
		})
		themeOK = true
	})
}

func applyWindowTheme(_ context.Context, mode string) {
	initTheme()
	if !themeOK {
		return
	}
	var dark uintptr
	if mode == "dark" {
		dark = 1
	}
	gIdleAdd(idleCallback, dark)
}
