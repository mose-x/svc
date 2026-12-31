package packaging

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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

// TestPrettierIsPinnedAtTheRepoRoot keeps the hook's formatter deterministic.
// The hooks run `npx prettier` from the repository root; without a local pin
// that resolves to whatever prettier is newest on the machine, and a newer
// formatter disagreeing with committed files turns an unrelated commit red.
// The pin is an exact version in package.json, mirrored by the lockfile, and
// node_modules stays out of git.
func TestPrettierIsPinnedAtTheRepoRoot(t *testing.T) {
	exact := regexp.MustCompile(`^\d+\.\d+\.\d+$`)

	var pkg struct {
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal([]byte(readRoot(t, "package.json")), &pkg); err != nil {
		t.Fatalf("parse package.json: %v", err)
	}
	pin := pkg.DevDependencies["prettier"]
	if !exact.MatchString(pin) {
		t.Errorf("package.json pins prettier as %q, want an exact version (no ^ or ~)", pin)
	}

	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(readRoot(t, "package-lock.json")), &lock); err != nil {
		t.Fatalf("parse package-lock.json: %v", err)
	}
	if got := lock.Packages["node_modules/prettier"].Version; got != pin {
		t.Errorf("the lockfile resolves prettier %q, want the pinned %q", got, pin)
	}

	ignore := readRoot(t, ".gitignore")
	if !strings.Contains(ignore, "node_modules/") {
		t.Error(".gitignore no longer covers node_modules/; the pin's install tree would leak into git")
	}
}

// TestWindowsIconsAreThePinnedTiles keeps the exe/installer icon on the same
// artwork every other platform ships: winres.json must reference the committed
// tiles under winres/, not the wails-generated transparent chip under
// build/windows/ (which is what made the Windows taskbar logo disagree with
// the macOS Dock).
func TestWindowsIconsAreThePinnedTiles(t *testing.T) {
	var doc struct {
		GroupIcon map[string]map[string]string `json:"RT_GROUP_ICON"`
	}
	if err := json.Unmarshal([]byte(readRoot(t, filepath.Join("winres", "winres.json"))), &doc); err != nil {
		t.Fatalf("parse winres.json: %v", err)
	}
	seen := 0
	for _, group := range doc.GroupIcon {
		for _, path := range group {
			seen++
			if !strings.HasPrefix(path, "icon") || strings.Contains(path, "..") {
				t.Errorf("winres.json icon %q must be a file committed next to it, not a wails-generated path", path)
			}
			if _, err := os.Stat(filepath.Join(findRepoRoot(t), "winres", path)); err != nil {
				t.Errorf("winres.json references %q which is not committed: %v", path, err)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("winres.json carries %d icon groups, want the two the exe embeds", seen)
	}
}

// TestLinuxDesktopIconMatchesThePackagedTile keeps the two embedded copies of
// the tile honest: the window/desktop-entry icon in internal/shimmanager and
// the artwork the macOS and Linux packaging scripts resize. If they drift, the
// dock and the bundle disagree about the logo again.
func TestLinuxDesktopIconMatchesThePackagedTile(t *testing.T) {
	a := readRoot(t, filepath.Join("internal", "shimmanager", "desktop-icon.png"))
	b := readRoot(t, filepath.Join("build", "desktop-icons", "icon-white-bg.png"))
	if a != b {
		t.Error("internal/shimmanager/desktop-icon.png differs from build/desktop-icons/icon-white-bg.png; the dock icon and the packaged icon would disagree")
	}
}
