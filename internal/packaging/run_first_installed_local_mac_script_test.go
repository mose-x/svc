package packaging

import (
	"strings"
	"testing"
)

// commandLines returns the branch's shell commands in order, with blank lines,
// comments and the bilingual `echo` progress narration dropped, so the
// assertions below track what the script does rather than what it prints.
func commandLines(branch string) []string {
	var out []string
	for _, line := range strings.Split(branch, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "echo ") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// assertCommandOrder fails unless every want appears in got, in order.
func assertCommandOrder(t *testing.T, where string, got, want []string) {
	t.Helper()
	next := 0
	for _, line := range got {
		if next < len(want) && line == want[next] {
			next++
		}
	}
	if next != len(want) {
		t.Errorf("%s is missing %q (matched %d of %d, in order)\ngot:\n  %s",
			where, want[next], next, len(want), strings.Join(got, "\n  "))
	}
}

// TestRunFirstInstalledScriptBranchesOnArchitecture pins the arch split in the
// post-install fixer. The two architectures need opposite treatment: Intel
// strips the ad-hoc signature and re-stamps a clean quarantine so the app takes
// Gatekeeper's right-click -> Open bypass, while arm64 must keep a signature
// (the kernel refuses to exec an unsigned arm64 Mach-O, POSIX 163) and must
// carry no quarantine at all (signed *and* quarantined is the un-bypassable
// "damaged" case).
func TestRunFirstInstalledScriptBranchesOnArchitecture(t *testing.T) {
	content := readScriptFile(t, "run-first-installed-local-mac.sh")

	// The script is run by hand on the machine that has the problem, so it has
	// to probe the host rather than trust a build-time constant.
	if !strings.Contains(content, `ARCH="$(uname -m)"`) {
		t.Error(`scripts/run-first-installed-local-mac.sh must resolve ARCH from "uname -m"`)
	}

	const head = `if [ "$ARCH" = "arm64" ]; then`
	start := strings.Index(content, head)
	if start < 0 {
		t.Fatalf("scripts/run-first-installed-local-mac.sh has no %q branch", head)
	}
	rest := content[start+len(head):]
	elseAt := strings.Index(rest, "\nelse\n")
	if elseAt < 0 {
		t.Fatal("the arm64 branch has no else clause")
	}
	armBranch := rest[:elseAt]
	intelRest := rest[elseAt+len("\nelse\n"):]
	fiAt := strings.Index(intelRest, "\nfi\n")
	if fiAt < 0 {
		t.Fatal("the arch branch is never closed")
	}
	intelBranch := intelRest[:fiAt]

	arm := commandLines(armBranch)
	assertCommandOrder(t, "the arm64 branch", arm, []string{
		`xattr -cr "$APP"`,
		`codesign --force --sign - "$APP/Contents/MacOS/svc"`,
		`codesign --force --sign - "$APP"`,
	})
	for _, forbidden := range []string{"--remove-signature", "xattr -w com.apple.quarantine"} {
		if strings.Contains(armBranch, forbidden) {
			t.Errorf("the arm64 branch must not contain %q", forbidden)
		}
	}

	intel := commandLines(intelBranch)
	assertCommandOrder(t, "the Intel branch", intel, []string{
		`codesign --remove-signature "$APP" 2>/dev/null || true`,
		`codesign --remove-signature "$APP/Contents/MacOS/svc" 2>/dev/null || true`,
		`xattr -cr "$APP"`,
		`xattr -w com.apple.quarantine "0083;00000000;SVC;|com.mose-x.sdkversioncontrol" "$APP"`,
	})
	if strings.Contains(intelBranch, "codesign --force --sign") {
		t.Error("the Intel branch must not sign: an ad-hoc signed quarantined .app loses the right-click -> Open bypass")
	}
}
