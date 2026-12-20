//go:build windows

package gui

import (
	"context"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// applyWindowTheme uses the real Wails implementation on Windows, where
// WindowSetLightTheme/DarkTheme/SystemDefaultTheme are fully supported.
func applyWindowTheme(ctx context.Context, mode string) {
	switch mode {
	case "dark":
		wailsRuntime.WindowSetDarkTheme(ctx)
	case "light":
		wailsRuntime.WindowSetLightTheme(ctx)
	default:
		wailsRuntime.WindowSetSystemDefaultTheme(ctx)
	}
}
