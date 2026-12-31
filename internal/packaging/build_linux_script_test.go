package packaging

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestBuildLinuxScriptSortsPrereleaseBelowStable pins the fix for rc package
// ordering: apt/dnf sort "2.0.2-rc2" ABOVE the final "2.0.2" (an absent
// debian revision sorts before any present one; rpmvercmp behaves the same),
// which strands rc users with no upgrade path to the stable release. The
// script must convert the first hyphen to a tilde ("2.0.2~rc2") before
// feeding fpm, because the tilde sorts below everything in both dpkg and
// rpmvercmp. Asset file names and about.json/wails.json keep the full
// version; only the deb/rpm metadata uses the tilde form.
func TestBuildLinuxScriptSortsPrereleaseBelowStable(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "scripts", "build-linux.sh"))
	if err != nil {
		t.Fatalf("failed to read scripts/build-linux.sh: %v", err)
	}
	content := string(data)

	checks := []struct {
		name string
		want string
	}{
		{
			name: "hyphen converted to tilde into PKG_VER via sed",
			want: `PKG_VER="$(printf '%s' "$VERSION" | sed 's/-/~/')"`,
		},
		{
			name: "deb fpm uses the tilde version",
			want: `-n svc -v "${PKG_VER}" -a "${DEB_ARCH}"`,
		},
		{
			name: "rpm fpm uses the tilde version",
			want: `-n svc -v "${PKG_VER}" -a "${RPM_ARCH}"`,
		},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(content, c.want) {
				t.Errorf("scripts/build-linux.sh missing %q", c.want)
			}
		})
	}

	// Execute the conversion the way the script does and assert the actual
	// output: the earlier ${VERSION/-/~} form tilde-expanded the replacement
	// at runtime (yielding $HOME paths) and broke the release build.
	bashPath, err := exec.LookPath("bash")
	if err == nil {
		for in, want := range map[string]string{
			"2.0.2-rc3": "2.0.2~rc3",
			"2.0.2":     "2.0.2",
		} {
			out, err := exec.Command(bashPath, "-c",
				`VERSION="`+in+`"; printf '%s' "$VERSION" | sed 's/-/~/'`).Output()
			if err != nil {
				t.Fatalf("conversion run failed for %s: %v", in, err)
			}
			if got := strings.TrimSpace(string(out)); got != want {
				t.Fatalf("conversion(%q) = %q; want %q", in, got, want)
			}
		}
	}

	// Regression guard: the raw version (with hyphen) must not feed fpm.
	if strings.Contains(content, `-n svc -v "${VERSION}"`) {
		t.Error("scripts/build-linux.sh feeds the raw hyphenated version into fpm")
	}
}

// TestBuildScriptsBashSyntax runs `bash -n` over every shell script in
// scripts/ (agents.md: shell changes require at least a syntax check).
// Skipped where bash is unavailable.
func TestBuildScriptsBashSyntax(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("bash not available: %v", err)
	}
	root := findRepoRoot(t)
	entries, err := os.ReadDir(filepath.Join(root, "scripts"))
	if err != nil {
		t.Fatalf("read scripts dir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sh") {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			script := filepath.Join(root, "scripts", e.Name())
			out, err := exec.Command(bashPath, "-n", script).CombinedOutput()
			if err != nil {
				t.Fatalf("bash -n %s failed: %v\n%s", e.Name(), err, out)
			}
		})
	}
}

// TestBuildLinuxScriptIconResizeAvoidsShellInterpolation pins the R-补 fix: the
// hicolor icon resize must not interpolate shell variables into the Python
// source. The old form embedded '$SRC_ICON'/($sz,$sz)/'$d/...' directly inside a
// double-quoted `python3 -c "..."`, which breaks (or worse, allows injection) if
// any path contains a quote. The program is now single-quoted (the shell leaves
// it literal) and takes the path/size/destination as separate argv arguments,
// matching the safe pattern in scripts/build-macos.sh.
func TestBuildLinuxScriptIconResizeAvoidsShellInterpolation(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "scripts", "build-linux.sh"))
	if err != nil {
		t.Fatalf("failed to read scripts/build-linux.sh: %v", err)
	}
	content := string(data)

	want := []string{
		// Program is single-quoted and reads its inputs from argv.
		`python3 -c 'import sys`,
		`sys.argv[1]`,
		`sys.argv[3]`,
		// Path/size/destination passed as separate, quoted argv arguments.
		`"$SRC_ICON" "$sz" "$d/sdkversioncontrol.png"`,
		// LANCZOS resampling fallback chain retained across Pillow versions.
		`getattr(getattr(Image, "Resampling", Image), "LANCZOS", 1)`,
	}
	for _, w := range want {
		if !strings.Contains(content, w) {
			t.Errorf("scripts/build-linux.sh missing %q", w)
		}
	}

	// Regression guards: the interpolated anti-patterns must be gone.
	for _, bad := range []string{
		`Image.open('$SRC_ICON')`,
		`img.resize(($sz,$sz)`,
		`.save('$d/sdkversioncontrol.png')`,
	} {
		if strings.Contains(content, bad) {
			t.Errorf("scripts/build-linux.sh still interpolates shell vars into Python: %q", bad)
		}
	}
}

// TestBuildLinuxScriptSupportsBothWebkitABIs pins the 22/24 split: Wails v2.12
// links webkit2gtk-4.1 via -tags webkit2_41 (the old "4.1 is v3 only" comment
// was wrong), and noble's runtime package is libwebkit2gtk-4.1-0. A regression
// here is what made the deb uninstallable on Ubuntu 24.04. The rpm follows the
// same split (40/41): Fedora 42+ ships only webkit2gtk4.1, so a single 4.0 rpm
// installed fine there and then could not start.
func TestBuildLinuxScriptSupportsBothWebkitABIs(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "scripts", "build-linux.sh"))
	if err != nil {
		t.Fatalf("read build-linux.sh: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		`WEBKIT="${3:-4.0}"`,
		`4.0) ABI_SUFFIX="22"; WAILS_TAGS="";           DEB_WEBKIT_DEP="libwebkit2gtk-4.0-37" ;;`,
		`4.1) ABI_SUFFIX="24"; WAILS_TAGS="-tags webkit2_41"; DEB_WEBKIT_DEP="libwebkit2gtk-4.1-0" ;;`,
		`pkg-config --exists "webkit2gtk-$WEBKIT"`,
		`"libwebkit2gtk-$WEBKIT-dev"`,
		`wails build -platform "linux/$ARCH" -o svc $WAILS_TAGS`,
		`ASSET_NAME="svc-${VERSION}-linux-${ASSET_ARCH}-${ABI_SUFFIX}"`,
		`DEB_NAME="svc-${VERSION}-linux-${ASSET_ARCH}-${ABI_SUFFIX}.deb"`,
		`--depends "$DEB_WEBKIT_DEP"`,
		`--url "https://github.com/mose-x/svc"`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("build-linux.sh missing %q", want)
		}
	}
	// The rpm carries the same ABI split as the deb, with the matching
	// runtime dependency name per variant.
	for _, want := range []string{
		`RPM_ABI_SUFFIX="4${WEBKIT#4.}"`,
		`RPM_NAME="svc-${VERSION}-linux-${ASSET_ARCH}-${RPM_ABI_SUFFIX}.rpm"`,
		`--depends "$RPM_WEBKIT_DEP"`,
		`RPM_WEBKIT_DEP="webkit2gtk4.1"`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("build-linux.sh missing %q", want)
		}
	}
	if strings.Contains(content, `if [ "$WEBKIT" = "4.0" ]; then
  fpm -s dir -t rpm`) {
		t.Error("the rpm is gated to the 4.0 variant again; Fedora 42+ needs the 4.1 one")
	}
	// The suffix is derived from WEBKIT, so it must be computed AFTER the case
	// block assigns it: under `set -u` a forward reference aborts the whole
	// packaging run (it did, on all four linux jobs of the first v4.0.2 tag).
	if strings.Index(content, `RPM_ABI_SUFFIX=`) < strings.Index(content, `WEBKIT="${3:-4.0}"`) {
		t.Error("RPM_ABI_SUFFIX is derived before WEBKIT is assigned; set -u aborts the script")
	}
}

// TestBuildYmlShipsFourLinuxVariants pins the CI matrix: one job per
// (arch, ABI) with the runner matching the ABI, and artifact names that do
// not collide between the two jobs of the same arch.
func TestBuildYmlShipsFourLinuxVariants(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "build.yml"))
	if err != nil {
		t.Fatalf("read build.yml: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		"runner: ubuntu-22.04\n",
		"runner: ubuntu-22.04-arm",
		"runner: ubuntu-24.04\n",
		"runner: ubuntu-24.04-arm",
		"webkit: '4.0'",
		"webkit: '4.1'",
		`bash scripts/build-linux.sh "$VERSION" "${{ matrix.arch }}" "${{ matrix.webkit }}"`,
		"name: linux-${{ matrix.arch }}-${{ matrix.suffix }}-assets",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("build.yml missing %q", want)
		}
	}
	// The release upload glob must stay alphabetical: pre-split updaters pick
	// the first linux bare match, so -22 has to sort before -24.
	if !strings.Contains(content, "staging/svc-*") {
		t.Error("release upload no longer uses the sorted staging/svc-* glob; old updaters could pick the -24 binary on a 4.0 system")
	}
}

// TestDesktopEntryMatchesTheRunningWindow pins the taskbar identity: the
// .desktop StartupWMClass must equal options.Linux.ProgramName in main.go
// ("SVC"), or GNOME/KDE cannot match the running window to the entry and the
// taskbar shows a generic icon and the lowercase argv[0] name.
func TestDesktopEntryMatchesTheRunningWindow(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "scripts", "build-linux.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "StartupWMClass=SVC") {
		t.Error(".desktop entry has no StartupWMClass=SVC; the taskbar cannot match the running window")
	}
	mainGo, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`ProgramName:\s*"SVC"`).Match(mainGo) {
		t.Error("main.go no longer sets Linux ProgramName to SVC; it must agree with StartupWMClass")
	}
}

// TestLinuxBinaryIsWorldExecutable pins the packaging mode fix: wails writes
// its output 0700 and fpm preserves source modes, so the script must chmod
// the asset 0755 or /usr/bin/svc ends up root-only and the CLI (and desktop
// entry) is dead for every ordinary user.
func TestLinuxBinaryIsWorldExecutable(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "scripts", "build-linux.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `chmod 0755 "build/bin/${ASSET_NAME}"`) {
		t.Error("build-linux.sh does not chmod the asset 0755; fpm would package a root-only /usr/bin/svc")
	}
	mac, err := os.ReadFile(filepath.Join(root, "scripts", "build-macos.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mac), `chmod 0755 "$APP/Contents/MacOS/svc"`) {
		t.Error("build-macos.sh does not chmod the bundle binary 0755")
	}
}
