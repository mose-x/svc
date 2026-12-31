package packaging

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// The committed version sources are dev sentinels, not release numbers. The
// packaging scripts stamp the tag's version into about.json / wails.json /
// winres and restore them on exit, so anything built without them (a bare
// `go build`, a `wails build` dev bundle, a CI test binary) must self-identify
// as a dev build. A stale committed release number is the bug this guards:
// source builds used to report "svc 2.0.0", which tripped the agent skill's
// "below 3.0.0 -> stop" rule on a binary that was in fact current main.
func TestCommittedVersionSourcesAreDevSentinels(t *testing.T) {
	t.Run("about.json", func(t *testing.T) {
		var doc struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal([]byte(readRoot(t, "about.json")), &doc); err != nil {
			t.Fatalf("parse about.json: %v", err)
		}
		if doc.Version != "0.0.0-dev" {
			t.Errorf("about.json version = %q, want the dev sentinel 0.0.0-dev; a committed release number goes stale the moment the next tag ships", doc.Version)
		}
	})
	t.Run("wails.json", func(t *testing.T) {
		var doc struct {
			Info struct {
				ProductVersion string `json:"productVersion"`
			} `json:"info"`
		}
		if err := json.Unmarshal([]byte(readRoot(t, "wails.json")), &doc); err != nil {
			t.Fatalf("parse wails.json: %v", err)
		}
		if doc.Info.ProductVersion != "0.0.0" {
			t.Errorf("wails.json productVersion = %q, want the dev sentinel 0.0.0", doc.Info.ProductVersion)
		}
	})
	t.Run("winres", func(t *testing.T) {
		raw := readRoot(t, filepath.Join("winres", "winres.json"))
		var doc struct {
			RTVersion map[string]map[string]struct {
				Fixed struct {
					FileVersion string `json:"file_version"`
				} `json:"fixed"`
			} `json:"RT_VERSION"`
		}
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("parse winres.json: %v", err)
		}
		got := doc.RTVersion["#1"]["0000"].Fixed.FileVersion
		if got != "0.0.0.0" {
			t.Errorf("winres fixed file_version = %q, want 0.0.0.0", got)
		}
	})
}

// TestViteConfigSplitsVendorChunks keeps the bundle split in place: the guard
// is on the config text because running vite inside `go test` would put a
// Node build on every Go developer's critical path. Hiding the warning with
// chunkSizeWarningLimit instead of splitting is called out explicitly.
func TestViteConfigSplitsVendorChunks(t *testing.T) {
	cfg := readRoot(t, filepath.Join("frontend", "vite.config.ts"))
	if !strings.Contains(cfg, "manualChunks") {
		t.Error("frontend/vite.config.ts lost manualChunks; the bundle collapses back into one >500 kB chunk")
	}
	if strings.Contains(cfg, "chunkSizeWarningLimit") {
		t.Error("chunkSizeWarningLimit hides the size warning instead of fixing the split")
	}
}
