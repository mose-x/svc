package gui

import (
	"runtime"
	"testing"
)

// TestBackgroundIsDark pins the pre-paint background decision: explicit modes
// win, "system" (and anything unknown, matching the settings default) follows
// the OS appearance instead of always painting dark.
func TestBackgroundIsDark(t *testing.T) {
	for _, tc := range []struct {
		theme      string
		systemDark bool
		want       bool
	}{
		{"light", true, false},
		{"light", false, false},
		{"dark", false, true},
		{"dark", true, true},
		{"system", true, true},
		{"system", false, false},
		{"", true, true},
		{"bogus", false, false},
	} {
		if got := backgroundIsDark(tc.theme, tc.systemDark); got != tc.want {
			t.Errorf("backgroundIsDark(%q, %v) = %v, want %v", tc.theme, tc.systemDark, got, tc.want)
		}
	}
}

// TestApplyWindowThemeIsSafeWithoutAWindow exercises the platform paths with
// no GUI running (the CI condition): macOS dispatches onto a main queue that
// never runs in a test binary, Linux's GTK lookup is a no-op without the
// libraries/display, and neither may panic. Windows delegates to Wails and
// needs a real runtime context, so it is excluded here.
func TestApplyWindowThemeIsSafeWithoutAWindow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows path calls the Wails runtime, which needs a live context")
	}
	a := &App{}
	for _, mode := range []string{"system", "dark", "light", "bogus"} {
		a.ApplyWindowTheme(mode)
	}
}
