package packaging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildMacosScriptQuotesSipsSizeArgs pins the R-补 shellcheck fix (SC2086):
// the sips resize dimensions must be double-quoted. They are integers so runtime
// behavior is unchanged, but unquoted expansions trip shellcheck and are fragile
// under word splitting/globbing.
func TestBuildMacosScriptQuotesSipsSizeArgs(t *testing.T) {
	root := findRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "scripts", "build-macos.sh"))
	if err != nil {
		t.Fatalf("failed to read scripts/build-macos.sh: %v", err)
	}
	content := string(data)

	for _, w := range []string{
		`sips -z "$sz" "$sz" "$SRC"`,
		`sips -z "$((sz*2))" "$((sz*2))" "$SRC"`,
	} {
		if !strings.Contains(content, w) {
			t.Errorf("scripts/build-macos.sh missing quoted sips form %q", w)
		}
	}

	// Regression guards: the unquoted forms must be gone.
	for _, bad := range []string{
		`sips -z $sz $sz `,
		`sips -z $((sz*2)) $((sz*2)) `,
	} {
		if strings.Contains(content, bad) {
			t.Errorf("scripts/build-macos.sh still has unquoted sips args: %q", bad)
		}
	}
}

// readScriptFile loads a file out of scripts/ for content verification.
func readScriptFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(findRepoRoot(t), "scripts", name))
	if err != nil {
		t.Fatalf("failed to read scripts/%s: %v", name, err)
	}
	return string(data)
}

// TestBuildMacosScriptSignsArm64Bundles pins the split signing policy. An
// unsigned arm64 Mach-O cannot be exec'd at all -- the kernel rejects it and
// launchd reports POSIX 163 -- so v3.0.0 through v3.0.3 shipped arm64 .bin and
// .dmg assets that never launched. amd64 keeps the strip, because an unsigned
// quarantined .app still offers the right-click -> Open bypass while an ad-hoc
// signed one is reported as "damaged" with no bypass.
func TestBuildMacosScriptSignsArm64Bundles(t *testing.T) {
	content := readScriptFile(t, "build-macos.sh")

	for _, want := range []string{
		// Ad-hoc by default, overridable for a real Developer ID build.
		`SIGN_ID="${SVC_CODESIGN_IDENTITY:--}"`,
		// arm64 always signs; amd64 signs only when an identity was supplied.
		`if [ "$ARCH" = "arm64" ] || [ -n "${SVC_CODESIGN_IDENTITY:-}" ]; then`,
		// The strip is reachable only in unsigned mode.
		`if [ "$SIGN_BUNDLE" = 0 ]; then
  codesign --remove-signature "$APP" 2>/dev/null || true
  codesign --remove-signature "$APP/Contents/MacOS/svc" 2>/dev/null || true
fi`,
		// Inner executable first, then the bundle that seals it.
		`if [ "$SIGN_BUNDLE" = 1 ]; then
  codesign --force --sign "$SIGN_ID" "$APP/Contents/MacOS/svc"
  codesign --force --sign "$SIGN_ID" "$APP"
fi`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("scripts/build-macos.sh missing %q", want)
		}
	}

	// Exactly one guarded strip pair and one guarded sign pair: a third
	// codesign anywhere would be unguarded and could re-break an arm64 build.
	if got := strings.Count(content, "codesign --remove-signature"); got != 2 {
		t.Errorf("codesign --remove-signature appears %d times, want 2 (both inside the SIGN_BUNDLE=0 guard)", got)
	}
	if got := strings.Count(content, `codesign --force --sign "$SIGN_ID"`); got != 2 {
		t.Errorf(`codesign --force --sign "$SIGN_ID" appears %d times, want 2`, got)
	}

	// The false claim that caused the bug, and the scratch note it cited, must
	// both stay gone: "stripping is safe on arm64" is what produced four
	// releases of artifacts that could not launch.
	for _, gone := range []string{"stripping it is safe", "note/t.md"} {
		if strings.Contains(content, gone) {
			t.Errorf("scripts/build-macos.sh must not contain %q", gone)
		}
	}
}

// TestBuildMacosScriptSignsAfterEveryBundleMutation pins the ordering, which is
// the whole point of the fix: both the icon replacement and the DMG/binary
// extraction happen around the signing step, so signing early or late produces
// an artifact whose seal is broken (Gatekeeper's "damaged") or an unsigned .bin.
func TestBuildMacosScriptSignsAfterEveryBundleMutation(t *testing.T) {
	content := readScriptFile(t, "build-macos.sh")

	const signBlock = `if [ "$SIGN_BUNDLE" = 1 ]; then`
	before := []struct{ label, needle string }{
		{"the icon replacement", `cp "$ICNS" "$APP/Contents/Resources/iconfile.icns"`},
		{"the Wails build", `wails build $WAILS_FLAGS`},
	}
	after := []struct{ label, needle string }{
		{"the DMG creation", "create-dmg \\\n"},
		{"the bare-binary extraction", `cp "$APP/Contents/MacOS/svc" "build/bin/${BIN_NAME}"`},
	}

	sign := strings.Index(content, signBlock)
	if sign < 0 {
		t.Fatalf("scripts/build-macos.sh has no %q block", signBlock)
	}
	for _, step := range before {
		idx := strings.Index(content, step.needle)
		if idx < 0 {
			t.Fatalf("scripts/build-macos.sh no longer contains %s (%q)", step.label, step.needle)
		}
		if idx > sign {
			t.Errorf("%s must run before the bundle is signed", step.label)
		}
	}
	for _, step := range after {
		idx := strings.Index(content, step.needle)
		if idx < 0 {
			t.Fatalf("scripts/build-macos.sh no longer contains %s (%q)", step.label, step.needle)
		}
		if idx < sign {
			t.Errorf("%s must run after the bundle is signed", step.label)
		}
	}
}

// TestBuildMacosScriptQuarantinesOnlyUnsignedDmgs pins the other half of the
// arm64 fix. Quarantine plus a signature is exactly the combination Gatekeeper
// reports as "damaged" with no bypass, so a signed (arm64) DMG must not be
// stamped; an unsigned (amd64) one must be, or it takes the provenance path
// that SIGKILLs under MDM.
func TestBuildMacosScriptQuarantinesOnlyUnsignedDmgs(t *testing.T) {
	content := readScriptFile(t, "build-macos.sh")

	want := `if [ "$SIGN_BUNDLE" = 0 ]; then
  xattr -w com.apple.quarantine`
	if !strings.Contains(content, want) {
		t.Errorf("scripts/build-macos.sh must stamp the DMG quarantine only inside a SIGN_BUNDLE=0 guard, got no %q", want)
	}
	if got := strings.Count(content, "xattr -w com.apple.quarantine"); got != 1 {
		t.Errorf("xattr -w com.apple.quarantine appears %d times, want 1", got)
	}
}

// TestBuildMacosScriptDmgHintIsArchAware pins the red security hint drawn onto
// the DMG background. amd64 ships unsigned and gets the Finder bypass; arm64
// ships ad-hoc signed, and a signed quarantined app has no Finder bypass at all,
// so its hint has to be the quarantine-clearing command instead. Telling arm64
// users to right-click would send them into the "damaged" dialog.
func TestBuildMacosScriptDmgHintIsArchAware(t *testing.T) {
	content := readScriptFile(t, "build-macos.sh")

	for _, want := range []string{
		`export BG_PATH VERSION ARCH`,
		`if os.environ.get("ARCH") == "arm64":`,
		`action = "Run:  xattr -dr com.apple.quarantine /Applications/svc.app"`,
		`action = 'Right-click the app  ->  Open  ->  "Open"'`,
		// The arm64-only third line is the way out that needs no attribute
		// cleared: quarantine comes from the downloader, so a curl download of
		// this very DMG arrives clean.
		`extra = "Or download this DMG with curl instead of a browser: no quarantine, no command."`,
		`if extra:`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("scripts/build-macos.sh missing %q", want)
		}
	}
}
