package gui

import (
	"context"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Window sizing. The window used to be a fixed 1200x800 with resizing
// disabled: on a desktop smaller than that (laptops, VMs, split screens) the
// window overflowed and could not be shrunk. The default is now smaller and
// clamped to the primary screen, resizing is allowed above a minimum, and a
// watcher pulls the window back inside the screen when the desktop shrinks
// (monitor unplug, resolution change, VM window resize).

const (
	defaultWidth  = 1000
	defaultHeight = 700
	minWidth      = 900
	minHeight     = 600
	// screenFraction caps the initial window at 80% of the usable screen so
	// it never opens edge-to-edge on a small display.
	screenFraction = 0.8
)

// windowSizeFor returns the initial window size for a screen of the given
// usable size. Pure so every clamp combination is table-testable. Zero or
// negative screen dimensions (query failed) yield the plain default.
func windowSizeFor(screenW, screenH int) (int, int) {
	w, h := defaultWidth, defaultHeight
	if screenW <= 0 || screenH <= 0 {
		return w, h
	}
	if maxW := int(float64(screenW) * screenFraction); maxW < w {
		w = maxW
	}
	if maxH := int(float64(screenH) * screenFraction); maxH < h {
		h = maxH
	}
	if w < minWidth {
		w = minWidth
	}
	if h < minHeight {
		h = minHeight
	}
	return w, h
}

// clampToScreen shrinks a window size that no longer fits the screen (after
// the desktop shrank) back inside it, never below the minimums. Returns
// changed=false when the size already fits.
func clampToScreen(w, h, screenW, screenH int) (int, int, bool) {
	nw, nh := w, h
	if screenW > 0 && nw > screenW {
		nw = screenW
	}
	if screenH > 0 && nh > screenH {
		nh = screenH
	}
	if nw < minWidth {
		nw = minWidth
	}
	if nh < minHeight {
		nh = minHeight
	}
	return nw, nh, nw != w || nh != h
}

// InitialWindowSize is the pre-screen-query default used in the wails options.
func InitialWindowSize() (int, int) { return windowSizeFor(0, 0) }

// MinWindowSize feeds the wails MinWidth/MinHeight options.
func MinWindowSize() (int, int) { return minWidth, minHeight }

// primaryScreenSize returns the logical size of the primary screen, or zeros
// when the query fails (headless, very early startup).
func primaryScreenSize(ctx context.Context) (int, int) {
	screens, err := wailsRuntime.ScreenGetAll(ctx)
	if err != nil || len(screens) == 0 {
		return 0, 0
	}
	for _, s := range screens {
		if s.IsPrimary {
			return s.Size.Width, s.Size.Height
		}
	}
	return screens[0].Size.Width, screens[0].Size.Height
}

// ApplyScreenFit sizes the window for the current primary screen once, right
// after startup: the options carry only the plain default (the screen is not
// queryable before wails.Run), so the real fit happens here.
func ApplyScreenFit(ctx context.Context) {
	sw, sh := primaryScreenSize(ctx)
	w, h := windowSizeFor(sw, sh)
	wailsRuntime.WindowSetSize(ctx, w, h)
}

// startScreenWatcher pulls the window back inside the screen when the desktop
// shrinks below it (monitor unplug, resolution change, VM window resize).
// Growing the desktop never enlarges a window the user sized themselves.
func startScreenWatcher(ctx context.Context) context.CancelFunc {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sw, sh := primaryScreenSize(ctx)
				if sw == 0 || sh == 0 {
					continue
				}
				cw, ch := wailsRuntime.WindowGetSize(ctx)
				if nw, nh, changed := clampToScreen(cw, ch, sw, sh); changed {
					wailsRuntime.WindowSetSize(ctx, nw, nh)
				}
			}
		}
	}()
	return cancel
}
