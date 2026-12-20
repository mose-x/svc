package update

import "testing"

// The 22/24 split ships two bare Linux binaries per arch. These tests pin
// the selection contract: follow the ABI the process actually loaded, keep
// pre-split releases updatable for 4.0 installs, and never hand a binary to
// an install whose webkit ABI it does not match.

func TestAbiFromMaps(t *testing.T) {
	for _, tc := range []struct {
		name string
		maps string
		want string
	}{
		{"webkit 4.0 loaded", "7f00-7f01 r-xp 00000000 08:01 123 /usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.0.so.37.68.9\n", "22"},
		{"webkit 4.1 loaded", "7f00-7f01 r-xp 00000000 08:01 123 /usr/lib/aarch64-linux-gnu/libwebkit2gtk-4.1.so.0.11.6\n", "24"},
		{"both listed prefers 4.1", "libwebkit2gtk-4.0.so.37\nlibwebkit2gtk-4.1.so.0\n", "24"},
		{"no webkit", "7f00-7f01 r-xp 00000000 08:01 123 /usr/lib/libgtk-3.so.0\n", ""},
		{"empty maps", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := abiFromMaps(tc.maps); got != tc.want {
				t.Errorf("abiFromMaps = %q, want %q", got, tc.want)
			}
		})
	}
}

func linuxAssets() []githubAsset {
	return []githubAsset{
		{Name: "svc-9.9.9-linux-x64-22.deb"},
		{Name: "svc-9.9.9-linux-x64-24.deb"},
		{Name: "svc-9.9.9-linux-x64.rpm"},
		{Name: "svc-9.9.9-linux-x64-22"},
		{Name: "svc-9.9.9-linux-x64-24"},
		{Name: "svc-9.9.9-linux-arm64-22"},
		{Name: "svc-9.9.9-linux-arm64-24"},
		{Name: "sha256sums.txt"},
	}
}

func TestPickLinuxBareAssetFollowsTheLoadedABI(t *testing.T) {
	for _, abi := range []string{"22", "24"} {
		got, ok := pickLinuxBareAsset(linuxAssets(), "linux", "x64", abi)
		if !ok || got.Name != "svc-9.9.9-linux-x64-"+abi {
			t.Errorf("abi %s: got (%q, %v), want the -%s bare binary", abi, got.Name, ok, abi)
		}
	}
	// arm64 tokens select the arm64 variant, not a substring of x64.
	got, ok := pickLinuxBareAsset(linuxAssets(), "linux", "arm64", "24")
	if !ok || got.Name != "svc-9.9.9-linux-arm64-24" {
		t.Errorf("arm64/24: got (%q, %v)", got.Name, ok)
	}
}

func TestPickLinuxBareAssetUndetectableABIFallsBackTo40(t *testing.T) {
	got, ok := pickLinuxBareAsset(linuxAssets(), "linux", "x64", "")
	if !ok || got.Name != "svc-9.9.9-linux-x64-22" {
		t.Errorf("empty abi: got (%q, %v), want the 4.0 (-22) baseline", got.Name, ok)
	}
}

func TestPickLinuxBareAssetPreSplitReleaseStaysUpdatable(t *testing.T) {
	legacy := []githubAsset{
		{Name: "svc-3.1.0-linux-x64"},
		{Name: "svc-3.1.0-linux-x64.deb"},
		{Name: "svc-3.1.0-linux-x64.rpm"},
		{Name: "sha256sums.txt"},
	}
	for _, abi := range []string{"22", ""} {
		got, ok := pickLinuxBareAsset(legacy, "linux", "x64", abi)
		if !ok || got.Name != "svc-3.1.0-linux-x64" {
			t.Errorf("abi %q on a pre-split release: got (%q, %v), want the unsuffixed 4.0 binary", abi, got.Name, ok)
		}
	}
	// A 4.1 process rolling back across the split must be refused, not fed
	// a 4.0 binary that would never start on noble.
	if got, ok := pickLinuxBareAsset(legacy, "linux", "x64", "24"); ok {
		t.Errorf("4.1 process on a pre-split release picked %q; want no asset", got.Name)
	}
}

func TestPickLinuxBareAssetRefusesTheWrongABI(t *testing.T) {
	only22 := []githubAsset{{Name: "svc-9.9.9-linux-x64-22"}, {Name: "svc-9.9.9-linux-x64-22.deb"}}
	if got, ok := pickLinuxBareAsset(only22, "linux", "x64", "24"); ok {
		t.Errorf("4.1 process with only -22 assets picked %q; want no asset", got.Name)
	}
	only24 := []githubAsset{{Name: "svc-9.9.9-linux-x64-24"}}
	if got, ok := pickLinuxBareAsset(only24, "linux", "x64", "22"); ok {
		t.Errorf("4.0 process with only -24 assets picked %q; want no asset", got.Name)
	}
}

func TestPickLinuxBareAssetSkipsPackagesAndForeignPlatforms(t *testing.T) {
	pkgs := []githubAsset{
		{Name: "svc-9.9.9-linux-x64-22.deb"},
		{Name: "svc-9.9.9-linux-x64-24.deb"},
		{Name: "svc-9.9.9-linux-x64.rpm"},
		{Name: "svc-9.9.9-windows-x64.exe"},
		{Name: "sha256sums.txt"},
	}
	if got, ok := pickLinuxBareAsset(pkgs, "linux", "x64", "22"); ok {
		t.Errorf("packages-only release picked %q; want no asset", got.Name)
	}
}

func TestPickLinuxBareAssetIsCaseInsensitive(t *testing.T) {
	upper := []githubAsset{{Name: "SVC-9.9.9-LINUX-X64-24"}}
	got, ok := pickLinuxBareAsset(upper, "linux", "x64", "24")
	if !ok || got.Name != "SVC-9.9.9-LINUX-X64-24" {
		t.Errorf("uppercase asset: got (%q, %v), want it selected", got.Name, ok)
	}
}
