//go:build darwin

package gui

import (
	"context"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// macOS: Wails v2's WindowSet*Theme are no-ops. Set the NSWindow appearance
// directly (NSAppearanceNameDarkAqua / NSAppearanceNameAqua, nil = follow the
// system). AppKit is main-thread-only, and a Wails binding can arrive on any
// thread, so the work is marshalled with dispatch_async_f onto the main
// queue — async, never sync, so calling from the main thread cannot deadlock.
// purego keeps this cgo-free (CI builds with CGO_ENABLED=0).

var (
	themeOnce sync.Once
	themeOK   bool

	dispatchAsyncF func(queue, ctx, fn uintptr)
	mainQueue      uintptr

	nsApplication, nsAppearance, nsString objc.Class
	selSharedApplication, selWindows, selCount, selObjectAtIndex,
	selStringWithUTF8String, selAppearanceNamed, selSetAppearance objc.SEL

	// appearanceCallback must stay reachable for the process lifetime:
	// libdispatch holds the raw pointer, not a Go reference.
	appearanceCallback uintptr
)

func initTheme() {
	themeOnce.Do(func() {
		// dispatch_get_main_queue() is a macro for &_dispatch_main_q.
		q, err := purego.Dlsym(purego.RTLD_DEFAULT, "_dispatch_main_q")
		if err != nil {
			return
		}
		mainQueue = q
		purego.RegisterLibFunc(&dispatchAsyncF, purego.RTLD_DEFAULT, "dispatch_async_f")
		nsApplication = objc.GetClass("NSApplication")
		nsAppearance = objc.GetClass("NSAppearance")
		nsString = objc.GetClass("NSString")
		selSharedApplication = objc.RegisterName("sharedApplication")
		selWindows = objc.RegisterName("windows")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selStringWithUTF8String = objc.RegisterName("stringWithUTF8String:")
		selAppearanceNamed = objc.RegisterName("appearanceNamed:")
		selSetAppearance = objc.RegisterName("setAppearance:")
		appearanceCallback = purego.NewCallback(func(mode uintptr) {
			setAppearanceOnMain(mode)
		})
		themeOK = true
	})
}

// setAppearanceOnMain runs on the main queue. mode: 0=system (nil appearance),
// 1=dark, 2=light.
func setAppearanceOnMain(mode uintptr) {
	app := objc.ID(nsApplication).Send(selSharedApplication)
	if app == 0 {
		return
	}
	windows := app.Send(selWindows)
	count := objc.Send[uint64](windows, selCount)
	var appearance objc.ID // 0 = nil = follow the system
	if mode != 0 {
		name := "NSAppearanceNameAqua"
		if mode == 1 {
			name = "NSAppearanceNameDarkAqua"
		}
		b := append([]byte(name), 0)
		str := objc.ID(nsString).Send(selStringWithUTF8String, uintptr(unsafe.Pointer(&b[0])))
		appearance = objc.ID(nsAppearance).Send(selAppearanceNamed, str)
		runtime.KeepAlive(b)
	}
	for i := uint64(0); i < count; i++ {
		win := objc.Send[uintptr](windows, selObjectAtIndex, i)
		objc.ID(win).Send(selSetAppearance, appearance)
	}
}

func applyWindowTheme(_ context.Context, mode string) {
	initTheme()
	if !themeOK {
		return
	}
	var code uintptr
	switch mode {
	case "dark":
		code = 1
	case "light":
		code = 2
	}
	dispatchAsyncF(mainQueue, code, appearanceCallback)
}
