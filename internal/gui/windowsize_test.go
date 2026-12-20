package gui

import "testing"

func TestWindowSizeFor(t *testing.T) {
	for _, tc := range []struct {
		name          string
		screenW, scrH int
		wantW, wantH  int
	}{
		{"big screen keeps the default", 2560, 1440, 1000, 700},
		{"1080p keeps the default", 1920, 1080, 1000, 700},
		{"small laptop clamps to 80%", 1100, 800, 900, 640},
		{"tiny screen floors at the minimums", 640, 480, 900, 600},
		{"unknown screen yields the default", 0, 0, 1000, 700},
		{"negative screen yields the default", -1, -1, 1000, 700},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h := windowSizeFor(tc.screenW, tc.scrH)
			if w != tc.wantW || h != tc.wantH {
				t.Errorf("windowSizeFor(%d,%d) = (%d,%d), want (%d,%d)", tc.screenW, tc.scrH, w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestClampToScreen(t *testing.T) {
	for _, tc := range []struct {
		name             string
		w, h, scrW, scrH int
		wantW, wantH     int
		wantChanged      bool
	}{
		{"fits untouched", 1000, 700, 1920, 1080, 1000, 700, false},
		{"shrunken desktop pulls it in", 1200, 800, 1024, 768, 1024, 768, true},
		{"never below the minimums", 1200, 800, 400, 300, 900, 600, true},
		{"unknown screen leaves it", 1200, 800, 0, 0, 1200, 800, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, changed := clampToScreen(tc.w, tc.h, tc.scrW, tc.scrH)
			if w != tc.wantW || h != tc.wantH || changed != tc.wantChanged {
				t.Errorf("clampToScreen(%d,%d,%d,%d) = (%d,%d,%v), want (%d,%d,%v)",
					tc.w, tc.h, tc.scrW, tc.scrH, w, h, changed, tc.wantW, tc.wantH, tc.wantChanged)
			}
		})
	}
}
