//go:build !windows

package update

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestWriteTempScript_UnpredictableNameAndExecutable pins the /tmp hardening:
// update/rollback scripts must be created via os.CreateTemp (O_CREATE|O_EXCL,
// random suffix, never follows pre-planted symlinks) instead of the old fixed
// world-guessable names svc_updater.sh / svc_rollback.sh, and must end up
// executable (0700) so /bin/sh can run them.
func TestWriteTempScript_UnpredictableNameAndExecutable(t *testing.T) {
	const content = "#!/bin/sh\necho hello\n"

	p1, err := writeTempScript("svc_updater_*.sh", content)
	if err != nil {
		t.Fatalf("writeTempScript first call: %v", err)
	}
	defer os.Remove(p1)
	p2, err := writeTempScript("svc_updater_*.sh", content)
	if err != nil {
		t.Fatalf("writeTempScript second call: %v", err)
	}
	defer os.Remove(p2)

	if p1 == p2 {
		t.Fatalf("writeTempScript returned the same path twice (%s): names must be unpredictable", p1)
	}
	for _, p := range []string{p1, p2} {
		base := filepath.Base(p)
		if !strings.HasPrefix(base, "svc_updater_") || !strings.HasSuffix(base, ".sh") {
			t.Errorf("script path %q does not match the svc_updater_*.sh pattern", p)
		}
		// The random suffix between prefix and ".sh" must be non-empty.
		if base == "svc_updater_.sh" {
			t.Errorf("script path %q has no random suffix", p)
		}
		// Must NOT be one of the old fixed guessable names.
		if base == "svc_updater.sh" || base == "svc_rollback.sh" {
			t.Errorf("script path %q is the old fixed name", p)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %q: %v", p, err)
		}
		if info.Mode().Perm() != 0700 {
			t.Errorf("script %q perm = %v; want 0700 (owner-executable)", p, info.Mode().Perm())
		}
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %q: %v", p, err)
		}
		if string(got) != content {
			t.Errorf("script %q content = %q; want %q", p, got, content)
		}
	}
}

// TestWriteTempScript_RejectsSymlinkOccupiedName verifies the O_EXCL guarantee
// indirectly: CreateTemp never reuses an existing path, so even if an attacker
// pre-creates a file at a guessed name, the script lands elsewhere.
func TestWriteTempScript_NeverCollidesWithExistingFile(t *testing.T) {
	// Occupy many candidate names is impractical; instead assert the returned
	// path never equals a pre-existing file we control.
	pre := filepath.Join(os.TempDir(), "svc_updater_preexisting.sh")
	if err := os.WriteFile(pre, []byte("attacker"), 0644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(pre)

	p, err := writeTempScript("svc_updater_*.sh", "#!/bin/sh\n")
	if err != nil {
		t.Fatalf("writeTempScript: %v", err)
	}
	defer os.Remove(p)
	if p == pre {
		t.Fatalf("writeTempScript reused the pre-existing path %s", pre)
	}
	got, err := os.ReadFile(pre)
	if err != nil || string(got) != "attacker" {
		t.Fatalf("pre-existing file was clobbered: content=%q err=%v", got, err)
	}
}

// TestBuildUnixUpdateScript pins the shell logic ApplyUpdate relies on: wait
// for the app to exit by exact PID, back up via mv, replace via mv, verify
// the post-copy SHA256 against the embedded pre-copy hash, and restore the
// backup on mismatch.
func TestBuildUnixUpdateScript(t *testing.T) {
	const hash = "deadbeefcafef00dba5eba11cafebabedeadbeefcafef00dba5eba11cafebabe"
	const pid = 4242
	const currentExe = "/opt/svc/svc"
	const bak = "/opt/svc/svc.bak"
	const newExe = "/tmp/svc_update_payload_123456"
	script := buildUnixUpdateScript(pid, currentExe, bak, newExe, hash, true, runtime.GOARCH)

	checks := []struct {
		name string
		want string
	}{
		{"embeds expected hash", "expected_hash='" + hash + "'"},
		{"waits on exact PID", "while kill -0 4242 2>/dev/null; do"},
		{"has wait timeout", `if [ "$timeout" -le 0 ]; then`},
		{"cleans stale backups before backup", `echo "Cleaning stale backups..."`},
		{"skips the current bak when cleaning", `[ "$oldbak" = '/opt/svc/svc.bak' ] && continue`},
		{"removes old-named bak files", `rm -f "$oldbak"`},
		{"backs up via mv", "mv -f '/opt/svc/svc' '/opt/svc/svc.bak'"},
		{"replaces via mv of payload", "mv -f '/tmp/svc_update_payload_123456' '/opt/svc/svc'"},
		{"makes result executable", "chmod +x '/opt/svc/svc'"},
		{"verifies sha256 post-copy", "sha256sum '/opt/svc/svc'"},
		{"compares hashes", `if [ "$actual_hash" != "$expected_hash" ]; then`},
		{"restores backup on mismatch", "mv -f '/opt/svc/svc.bak' '/opt/svc/svc'"},
		{"relaunches new binary", "nohup '/opt/svc/svc' > /dev/null 2>&1 &"},
		{"self-deletes", `rm -f "$0"`},
	}
	for _, c := range checks {
		if !strings.Contains(script, c.want) {
			t.Errorf("buildUnixUpdateScript missing %q\n--- script ---\n%s", c.name, script)
		}
	}
}

// TestBuildUnixUpdateScript_QuotesHostilePaths ensures paths with spaces and
// shell metacharacters are single-quoted so the script cannot be broken or
// injected via the install path.
func TestBuildUnixUpdateScript_QuotesHostilePaths(t *testing.T) {
	exe := `/opt/svc dir/with"space$/svc`
	script := buildUnixUpdateScript(1, exe, exe+".bak", "/tmp/payload", "abc", true, runtime.GOARCH)
	want := shellQuote(exe)
	if !strings.Contains(script, want) {
		t.Errorf("buildUnixUpdateScript does not shell-quote hostile path; want substring %q\n--- script ---\n%s", want, script)
	}
}

// TestBuildUnixRollbackScript pins the rollback shell logic: wait by exact
// PID, restore .bak over the current binary, chmod +x, relaunch.
func TestBuildUnixRollbackScript(t *testing.T) {
	const pid = 4242
	const currentExe = "/opt/svc/svc"
	const bak = "/opt/svc/svc.bak"
	script := buildUnixRollbackScript(pid, bak, currentExe, true, runtime.GOARCH)

	checks := []struct {
		name string
		want string
	}{
		{"waits on exact PID", "while kill -0 4242 2>/dev/null; do"},
		{"restores bak via mv", "mv -f '/opt/svc/svc.bak' '/opt/svc/svc'"},
		{"makes result executable", "chmod +x '/opt/svc/svc'"},
		{"relaunches restored binary", "nohup '/opt/svc/svc' > /dev/null 2>&1 &"},
		{"self-deletes", `rm -f "$0"`},
	}
	for _, c := range checks {
		if !strings.Contains(script, c.want) {
			t.Errorf("buildUnixRollbackScript missing %q\n--- script ---\n%s", c.name, script)
		}
	}
}

// TestSecureUpdatePayload verifies the downloaded payload is moved off the
// fixed guessable name to an unpredictable CreateTemp-based path with its
// content intact.
func TestSecureUpdatePayload(t *testing.T) {
	fixed := filepath.Join(t.TempDir(), "svc_update_new")
	payload := []byte("update-payload-bytes")
	if err := os.WriteFile(fixed, payload, 0644); err != nil {
		t.Fatal(err)
	}

	secure, err := secureUpdatePayload(fixed)
	if err != nil {
		t.Fatalf("secureUpdatePayload: %v", err)
	}
	defer os.Remove(secure)

	base := filepath.Base(secure)
	if !strings.HasPrefix(base, "svc_update_payload_") {
		t.Errorf("secure payload path %q does not use the svc_update_payload_* pattern", secure)
	}
	if base == "svc_update_payload_" {
		t.Errorf("secure payload path %q has no random suffix", secure)
	}
	if secure == fixed {
		t.Fatalf("payload still at the fixed guessable path %s", fixed)
	}
	if _, err := os.Stat(fixed); !os.IsNotExist(err) {
		t.Errorf("fixed payload path still exists after securing (stat err = %v)", err)
	}
	got, err := os.ReadFile(secure)
	if err != nil {
		t.Fatalf("read secured payload: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("secured payload content = %q; want %q", got, payload)
	}
}

// TestSecureUpdatePayload_MissingFile covers the error path: securing a
// payload that was never downloaded must fail cleanly.
func TestSecureUpdatePayload_MissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does_not_exist")
	secure, err := secureUpdatePayload(missing)
	if err == nil {
		os.Remove(secure)
		t.Fatal("secureUpdatePayload should fail when the payload does not exist")
	}
}

// --- macOS bundle Info.plist sync ---

// writeFakeSvcBinary writes an executable that answers `version` with
// "svc <ver>", standing in for the real binary so the tests need no build.
func writeFakeSvcBinary(t *testing.T, path, ver string) {
	t.Helper()
	body := "#!/bin/sh\nif [ \"$1\" = version ]; then echo 'svc " + ver + "'; fi\n"
	if err := os.WriteFile(path, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
}

func runSh(t *testing.T, snippet string) {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-c", snippet).CombinedOutput()
	if err != nil {
		t.Fatalf("sh -c failed: %v\n--- output ---\n%s", err, out)
	}
}

func plistValue(t *testing.T, plist, key string) string {
	t.Helper()
	out, err := exec.Command("/usr/libexec/PlistBuddy", "-c", "Print :"+key, plist).Output()
	if err != nil {
		t.Fatalf("PlistBuddy Print :%s: %v", key, err)
	}
	return strings.TrimSpace(string(out))
}

// fakeAppBundle builds <dir>/svc.app/Contents/{MacOS/svc,Info.plist} with both
// version keys still at the version the "dmg" shipped, the pre-rename
// CFBundleName and no CFBundleDisplayName at all, and returns the paths of the
// binary and the plist. That is exactly the shape a bundle installed before the
// display-name change has, which is the one a self-update has to repair.
func fakeAppBundle(t *testing.T, staleVersion string) (exe, plist string) {
	t.Helper()
	macOS := filepath.Join(t.TempDir(), "svc.app", "Contents", "MacOS")
	if err := os.MkdirAll(macOS, 0755); err != nil {
		t.Fatal(err)
	}
	exe = filepath.Join(macOS, "svc")
	writeFakeSvcBinary(t, exe, "9.9.9")
	plist = filepath.Join(macOS, "..", "Info.plist")
	body := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>
    <string>svc</string>
    <key>CFBundleShortVersionString</key>
    <string>` + staleVersion + `</string>
    <key>CFBundleVersion</key>
    <string>` + staleVersion + `</string>
</dict>
</plist>
`
	if err := os.WriteFile(plist, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return exe, plist
}

// TestBuildBundleInfoSync pins the shape of the snippet: the version is read
// back from the binary that just landed (never interpolated from Go), all four
// bundle keys are stamped, and the version is charset-checked before it reaches
// PlistBuddy. The plist and PlistBuddy guards are what make it a no-op on
// Linux, where the installed binary has no bundle around it.
func TestBuildBundleInfoSync(t *testing.T) {
	snippet := buildBundleInfoSync(shellQuote("/Applications/svc.app/Contents/MacOS/svc"))
	for _, want := range []string{
		`plist="$(dirname '/Applications/svc.app/Contents/MacOS/svc')/../Info.plist"`,
		`[ -f "$plist" ]`,
		`[ -x /usr/libexec/PlistBuddy ]`,
		`'/Applications/svc.app/Contents/MacOS/svc' version`,
		"CFBundleName",
		"CFBundleDisplayName",
		"CFBundleShortVersionString",
		"CFBundleVersion",
		`*[!A-Za-z0-9._+-]*) new_ver=""`,
		// The name is a Go constant, so it is interpolated literally -- but
		// through shellQuote, never bare into the PlistBuddy command line.
		"new_name=" + shellQuote(bundleDisplayName),
		// The plist stamp must be followed by a LaunchServices
		// re-registration, or Launchpad keeps the pre-update name cached.
		`"$lsreg" -f "$(dirname "$plist")/.."`,
		"LaunchServices.framework/Support/lsregister",
	} {
		if !strings.Contains(snippet, want) {
			t.Errorf("buildBundleInfoSync missing %q\n--- snippet ---\n%s", want, snippet)
		}
	}
	// The name keys must be stamped inside the same guard as the version keys:
	// an unusable `version` has to leave the plist wholly alone, not half-renamed.
	if strings.Index(snippet, "CFBundleName") < strings.Index(snippet, `if [ -n "$new_ver" ]`) {
		t.Errorf("the display name is stamped before the version guard\n--- snippet ---\n%s", snippet)
	}
}

// TestBundleInfoSync_DisplayNameSurvivesTheShell reads the rendered assignment
// back through /bin/sh. A rename that introduces a space or a quote has to fail
// here rather than at swap time, when the running binary is already named .bak.
func TestBundleInfoSync_DisplayNameSurvivesTheShell(t *testing.T) {
	script := "new_name=" + shellQuote(bundleDisplayName) + "\nprintf %s \"$new_name\""
	out, err := exec.Command("/bin/sh", "-c", script).Output()
	if err != nil {
		t.Fatalf("/bin/sh rejected the rendered assignment: %v\n--- script ---\n%s", err, script)
	}
	if string(out) != bundleDisplayName {
		t.Errorf("the shell round-trip turned %q into %q", bundleDisplayName, out)
	}
}

// TestBuildBundleInfoSync_QuotesHostilePaths: the exe path is interpolated
// only through the caller's shellQuote, so a path with spaces and quotes stays
// a single argument.
func TestBuildBundleInfoSync_QuotesHostilePaths(t *testing.T) {
	hostile := `/tmp/o'halloran/svc app/Contents/MacOS/svc`
	snippet := buildBundleInfoSync(shellQuote(hostile))
	want := shellQuote(hostile) + " version"
	if !strings.Contains(snippet, want) {
		t.Errorf("snippet does not quote the hostile path; want substring %q\n--- snippet ---\n%s", want, snippet)
	}
}

// TestBundleInfoSync_NoOpOutsideAppBundle runs on every Unix CI host: with
// no Info.plist next to the binary's parent the snippet must exit 0 and touch
// nothing, which is what keeps the shared Linux update path unaffected.
func TestBundleInfoSync_NoOpOutsideAppBundle(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "svc")
	writeFakeSvcBinary(t, exe, "9.9.9")

	runSh(t, "set -e\n"+buildBundleInfoSync(shellQuote(exe)))

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("snippet created files next to a bare binary: %v; want only the binary", names)
	}
}

// TestBundleInfoSync_StampsInfoPlist is the end-to-end half on the only
// platform that has both a bundle and PlistBuddy.
func TestBundleInfoSync_StampsInfoPlist(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Info.plist stamping is macOS-only")
	}
	if _, err := os.Stat("/usr/libexec/PlistBuddy"); err != nil {
		t.Skip("PlistBuddy unavailable")
	}
	exe, plist := fakeAppBundle(t, "2.0.2-rc1")

	runSh(t, buildBundleInfoSync(shellQuote(exe)))

	for _, key := range []string{"CFBundleShortVersionString", "CFBundleVersion"} {
		if got := plistValue(t, plist, key); got != "9.9.9" {
			t.Errorf("%s = %q; want the version the binary reports (9.9.9)", key, got)
		}
	}
	// CFBundleName exercises the Set path and CFBundleDisplayName the Add path:
	// a pre-rename bundle has the first key and not the second, so an
	// unconditional Set would silently leave the name Launchpad and Spotlight
	// prefer missing.
	for _, key := range []string{"CFBundleName", "CFBundleDisplayName"} {
		if got := plistValue(t, plist, key); got != bundleDisplayName {
			t.Errorf("%s = %q; want the display name the binary was built with (%q)", key, got, bundleDisplayName)
		}
	}
}

// TestBundleInfoSync_RejectsHostileVersionOutput proves the charset filter: a
// binary whose `version` output carries shell metacharacters must leave the
// plist alone instead of injecting into the PlistBuddy command line. "Alone"
// means all four keys, including the display name, which is a constant and so
// would be perfectly writable -- a bundle half-synced by a run whose binary
// proved unusable is worse than one not synced at all.
func TestBundleInfoSync_RejectsHostileVersionOutput(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Info.plist stamping is macOS-only")
	}
	if _, err := os.Stat("/usr/libexec/PlistBuddy"); err != nil {
		t.Skip("PlistBuddy unavailable")
	}
	dir := t.TempDir()
	macOS := filepath.Join(dir, "svc.app", "Contents", "MacOS")
	if err := os.MkdirAll(macOS, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "injected")
	exe := filepath.Join(macOS, "svc")
	hostile := "#!/bin/sh\necho 'svc 1.0;touch " + marker + "'\n"
	if err := os.WriteFile(exe, []byte(hostile), 0755); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(macOS, "..", "Info.plist")
	stale := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleShortVersionString</key>
    <string>2.0.2-rc1</string>
    <key>CFBundleVersion</key>
    <string>2.0.2-rc1</string>
</dict>
</plist>
`
	if err := os.WriteFile(plist, []byte(stale), 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(plist)
	if err != nil {
		t.Fatal(err)
	}

	runSh(t, buildBundleInfoSync(shellQuote(exe)))

	if _, err := os.Stat(marker); err == nil {
		t.Error("hostile `version` output reached the shell; the charset filter must blank it")
	}
	if got := plistValue(t, plist, "CFBundleShortVersionString"); got != "2.0.2-rc1" {
		t.Errorf("CFBundleShortVersionString = %q; want it left alone for an unusable version", got)
	}
	after, err := os.ReadFile(plist)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("an unusable version still changed the plist\n--- before ---\n%s\n--- after ---\n%s", before, after)
	}
}

// --- macOS bundle re-sign (arm64) ---

// TestBuildBundleResign_Arm64RendersTheReseal pins the shape of the arm64
// snippet: the codesign probe, the three dirname hops from the executable up to
// the .app, and the inner binary signed before the bundle that seals it.
func TestBuildBundleResign_Arm64RendersTheReseal(t *testing.T) {
	snippet := buildBundleResign(shellQuote("/Applications/svc.app/Contents/MacOS/svc"), "arm64")
	for _, want := range []string{
		`command -v codesign`,
		`bundle="$(dirname "$(dirname "$(dirname '/Applications/svc.app/Contents/MacOS/svc')")")"`,
		`[ -f "$bundle/Contents/Info.plist" ]`,
		// ad-hoc is the only identity available: a Developer ID re-sign needs the
		// private key, which no user's machine has.
		`codesign --force --sign - '/Applications/svc.app/Contents/MacOS/svc'`,
		`codesign --force --sign - "$bundle"`,
	} {
		if !strings.Contains(snippet, want) {
			t.Errorf("buildBundleResign(arm64) missing %q\n--- snippet ---\n%s", want, snippet)
		}
	}
	inner := strings.Index(snippet, "codesign --force --sign - '/Applications")
	bundle := strings.Index(snippet, `codesign --force --sign - "$bundle"`)
	if !(inner >= 0 && bundle > inner) {
		t.Errorf("the executable must be signed before the bundle that seals it (inner=%d bundle=%d)\n--- snippet ---\n%s",
			inner, bundle, snippet)
	}
	// A failed re-sign must not abort the swap: the binary is already in place
	// and the .bak already made, so bailing here would leave neither runnable.
	if got := strings.Count(snippet, "2>/dev/null || true"); got != 2 {
		t.Errorf("found %d non-fatal codesign calls, want 2", got)
	}
}

// TestBuildBundleResign_OtherArchsRenderNothing is the other half, and the half
// that protects Intel: an amd64 bundle must stay unsigned, because an unsigned
// quarantined .app still offers the right-click -> Open bypass while an ad-hoc
// signed one is reported as "damaged" with no bypass at all.
func TestBuildBundleResign_OtherArchsRenderNothing(t *testing.T) {
	for _, goarch := range []string{"amd64", "386", "arm", ""} {
		if got := buildBundleResign(shellQuote("/Applications/svc.app/Contents/MacOS/svc"), goarch); got != "" {
			t.Errorf("buildBundleResign(%q) rendered %d bytes, want none:\n%s", goarch, len(got), got)
		}
	}
}

// TestBundleResign_NoOpOutsideAppBundle runs on every Unix CI host: with no
// Info.plist two levels up, the snippet must exit 0 and touch nothing, which is
// what keeps the shared Linux update path unaffected even when the test forces
// the arm64 branch.
func TestBundleResign_NoOpOutsideAppBundle(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "svc")
	writeFakeSvcBinary(t, exe, "9.9.9")

	runSh(t, "set -e\n"+buildBundleResign(shellQuote(exe), "arm64"))

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the arm64 re-sign created files next to a bare binary: %v; want only the binary", names)
	}
}

// TestBundleResign_SealsABundle is the end-to-end half, and it runs on any
// darwin host regardless of its own architecture: codesign ad-hoc signs a
// foreign-arch Mach-O happily, and the block is rendered with an explicit
// "arm64" rather than the host's. The bundle starts valid, has its seal broken
// the way the real swap breaks it (new binary + rewritten Info.plist), and must
// come back verifiable.
func TestBundleResign_SealsABundle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("codesign is macOS-only")
	}
	if _, err := exec.LookPath("codesign"); err != nil {
		t.Skip("codesign unavailable")
	}
	// A real Mach-O, not a shell script: signing a script proves nothing about
	// the LC_CODE_SIGNATURE the arm64 kernel insists on. /bin/echo is copied
	// rather than executed, so no Gatekeeper assessment is triggered.
	macOS := filepath.Join(t.TempDir(), "svc.app", "Contents", "MacOS")
	if err := os.MkdirAll(macOS, 0755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(macOS, "svc")
	if out, err := exec.Command("cp", "/bin/echo", exe).CombinedOutput(); err != nil {
		t.Fatalf("cp /bin/echo: %v\n%s", err, out)
	}
	bundle := filepath.Join(macOS, "..", "..")
	plist := filepath.Join(macOS, "..", "Info.plist")
	body := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>
    <string>svc</string>
    <key>CFBundleShortVersionString</key>
    <string>1.0.0</string>
</dict>
</plist>
`
	if err := os.WriteFile(plist, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}

	runSh(t, buildBundleResign(shellQuote(exe), "arm64"))
	if out, err := exec.Command("codesign", "--verify", "--strict", bundle).CombinedOutput(); err != nil {
		t.Fatalf("a freshly signed bundle does not verify: %v\n%s", err, out)
	}

	// Break it exactly the way the update script does: rewrite a sealed plist
	// key. Without the re-sign this is the "damaged" state Gatekeeper reports.
	if out, err := exec.Command("/usr/libexec/PlistBuddy",
		"-c", "Set :CFBundleShortVersionString 2.0.0", plist).CombinedOutput(); err != nil {
		t.Fatalf("PlistBuddy: %v\n%s", err, out)
	}
	if out, err := exec.Command("codesign", "--verify", "--strict", bundle).CombinedOutput(); err == nil {
		t.Fatalf("rewriting Info.plist left the seal valid; the test no longer proves anything\n%s", out)
	}

	runSh(t, buildBundleResign(shellQuote(exe), "arm64"))
	if out, err := exec.Command("codesign", "--verify", "--strict", bundle).CombinedOutput(); err != nil {
		t.Errorf("the bundle does not verify after the re-sign: %v\n%s", err, out)
	}
	if got := plistValue(t, plist, "CFBundleShortVersionString"); got != "2.0.0" {
		t.Errorf("the re-sign rewrote CFBundleShortVersionString to %q; want the stamped 2.0.0 preserved", got)
	}
}

// TestBuildUnixScripts_ResignBetweenStampAndRelaunch pins the placement in both
// scripts: the re-sign has to run after the Info.plist stamp (otherwise it
// seals a plist that is about to change and the seal breaks immediately) and
// before the relaunch (otherwise the app is launched from a bundle that does
// not verify). On amd64 the marker must be absent entirely.
func TestBuildUnixScripts_ResignBetweenStampAndRelaunch(t *testing.T) {
	exe := "/Applications/svc.app/Contents/MacOS/svc"
	cases := []struct {
		what     string
		script   string
		relaunch string
	}{
		{"update", buildUnixUpdateScript(1, exe, exe+".bak", "/tmp/payload", "abc", true, "arm64"), "Starting new version"},
		{"rollback", buildUnixRollbackScript(1, exe+".bak", exe, true, "arm64"), "Starting restored version"},
	}
	for _, c := range cases {
		stamp := strings.Index(c.script, "Info.plist")
		resign := strings.Index(c.script, "Re-signing bundle")
		relaunch := strings.Index(c.script, c.relaunch)
		if stamp < 0 || resign < 0 || relaunch < 0 {
			t.Fatalf("%s script is missing a stage (stamp=%d resign=%d relaunch=%d)\n--- script ---\n%s",
				c.what, stamp, resign, relaunch, c.script)
		}
		if !(stamp < resign && resign < relaunch) {
			t.Errorf("%s: the re-sign must sit between the plist stamp and the relaunch (stamp=%d resign=%d relaunch=%d)\n--- script ---\n%s",
				c.what, stamp, resign, relaunch, c.script)
		}
	}
	for _, c := range []struct {
		what   string
		script string
	}{
		{"update", buildUnixUpdateScript(1, exe, exe+".bak", "/tmp/payload", "abc", true, "amd64")},
		{"rollback", buildUnixRollbackScript(1, exe+".bak", exe, true, "amd64")},
	} {
		if strings.Contains(c.script, "codesign") {
			t.Errorf("%s script renders a codesign call on amd64, which would break the Intel right-click -> Open bypass\n--- script ---\n%s",
				c.what, c.script)
		}
	}
}

// TestBuildUnixUpdateScript_SyncsBundleInfo pins the placement: the stamp must
// run after the checksum verify (never on a payload that failed it) and before
// the relaunch, so LaunchServices sees the new name and version at launch.
func TestBuildUnixUpdateScript_SyncsBundleInfo(t *testing.T) {
	exe := "/Applications/svc.app/Contents/MacOS/svc"
	script := buildUnixUpdateScript(1, exe, exe+".bak", "/tmp/payload", "abc", true, runtime.GOARCH)

	verify := strings.Index(script, "Verifying integrity")
	stamp := strings.Index(script, "Info.plist")
	relaunch := strings.Index(script, "Starting new version")
	if verify < 0 || stamp < 0 || relaunch < 0 {
		t.Fatalf("update script is missing a stage (verify=%d plist=%d relaunch=%d)\n--- script ---\n%s",
			verify, stamp, relaunch, script)
	}
	if !(verify < stamp && stamp < relaunch) {
		t.Errorf("Info.plist sync must sit between the checksum verify and the relaunch (verify=%d plist=%d relaunch=%d)\n--- script ---\n%s",
			verify, stamp, relaunch, script)
	}
}

// TestBuildUnixRollbackScript_SyncsBundleInfo: a rollback restores the .bak
// binary, so the bundle must go back to the version that binary reports too.
func TestBuildUnixRollbackScript_SyncsBundleInfo(t *testing.T) {
	exe := "/Applications/svc.app/Contents/MacOS/svc"
	script := buildUnixRollbackScript(1, exe+".bak", exe, true, runtime.GOARCH)

	restore := strings.Index(script, "Restoring previous version")
	stamp := strings.Index(script, "Info.plist")
	relaunch := strings.Index(script, "Starting restored version")
	if restore < 0 || stamp < 0 || relaunch < 0 {
		t.Fatalf("rollback script is missing a stage (restore=%d plist=%d relaunch=%d)\n--- script ---\n%s",
			restore, stamp, relaunch, script)
	}
	if !(restore < stamp && stamp < relaunch) {
		t.Errorf("Info.plist sync must sit between the restore and the relaunch (restore=%d plist=%d relaunch=%d)\n--- script ---\n%s",
			restore, stamp, relaunch, script)
	}
}

// trivialCommand is a child that starts and exits 0 on this platform, for the
// tests that really launch one.
func trivialCommand() (string, []string) {
	return "/bin/sh", []string{"-c", "exit 0"}
}

// shSyntaxCheck runs the parser /bin/sh itself uses over a rendered script.
// The builders concatenate a conditional launch block into a heredoc-shaped
// template, so a mistake in that block is a syntax error at swap time -- the
// worst possible moment to discover one, because the running binary has
// already been renamed to .bak.
func shSyntaxCheck(t *testing.T, script string) {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-n", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("/bin/sh -n rejected the rendered script: %v\n--- output ---\n%s\n--- script ---\n%s", err, out, script)
	}
}

// TestBuildRelaunchBlock pins the two shapes of the script tail. The
// relaunching one is the line the GUI has always run, byte for byte; the other
// is nothing at all, which is what keeps `svc self update` from opening a
// window when the swap finishes.
func TestBuildRelaunchBlock(t *testing.T) {
	got := buildRelaunchBlock(true, "Starting new version...", shellQuote("/opt/svc/svc"))
	want := "echo \"Starting new version...\"\nnohup '/opt/svc/svc' > /dev/null 2>&1 &\n"
	if got != want {
		t.Errorf("buildRelaunchBlock(true) = %q, want %q", got, want)
	}
	if off := buildRelaunchBlock(false, "Starting new version...", shellQuote("/opt/svc/svc")); off != "" {
		t.Errorf("buildRelaunchBlock(false) = %q, want nothing at all", off)
	}
}

// TestBuildUnixUpdateScript_NoRelaunch covers the CLI's half of ApplyOptions:
// the same script over the same bytes, minus the launch. Everything that makes
// the swap safe -- the PID wait, the backup, the checksum verify, the bundle
// stamp, the self-delete -- has to survive, because a CLI update that skipped
// any of them would be a different and worse update than the GUI's.
func TestBuildUnixUpdateScript_NoRelaunch(t *testing.T) {
	const exe = "/opt/svc/svc"
	script := buildUnixUpdateScript(4242, exe, exe+".bak", "/tmp/payload", "abc", false, runtime.GOARCH)

	for _, absent := range []string{
		"nohup",
		"Starting new version",
	} {
		if strings.Contains(script, absent) {
			t.Errorf("the no-relaunch update script still carries %q\n--- script ---\n%s", absent, script)
		}
	}
	for _, present := range []string{
		"while kill -0 4242 2>/dev/null; do",
		"mv -f '/opt/svc/svc' '/opt/svc/svc.bak'",
		"mv -f '/tmp/payload' '/opt/svc/svc'",
		`if [ "$actual_hash" != "$expected_hash" ]; then`,
		"Info.plist",
		`rm -f "$0"`,
	} {
		if !strings.Contains(script, present) {
			t.Errorf("the no-relaunch update script lost %q\n--- script ---\n%s", present, script)
		}
	}
	shSyntaxCheck(t, script)
}

// TestBuildUnixRollbackScript_NoRelaunch is the same assertion for the restore
// path, which the CLI reaches through `svc self rollback`.
func TestBuildUnixRollbackScript_NoRelaunch(t *testing.T) {
	const exe = "/opt/svc/svc"
	script := buildUnixRollbackScript(4242, exe+".bak", exe, false, runtime.GOARCH)

	for _, absent := range []string{"nohup", "Starting restored version"} {
		if strings.Contains(script, absent) {
			t.Errorf("the no-relaunch rollback script still carries %q\n--- script ---\n%s", absent, script)
		}
	}
	for _, present := range []string{
		"while kill -0 4242 2>/dev/null; do",
		"mv -f '/opt/svc/svc.bak' '/opt/svc/svc'",
		"Info.plist",
		`rm -f "$0"`,
	} {
		if !strings.Contains(script, present) {
			t.Errorf("the no-relaunch rollback script lost %q\n--- script ---\n%s", present, script)
		}
	}
	shSyntaxCheck(t, script)
}

// TestBuildUnixScripts_RelaunchStillParses keeps the syntax check honest for
// the GUI's shape too: the conditional block is the only difference between
// the two, and a template that broke with the launch present would break the
// window's updater rather than the terminal's.
func TestBuildUnixScripts_RelaunchStillParses(t *testing.T) {
	const exe = "/opt/svc/svc"
	shSyntaxCheck(t, buildUnixUpdateScript(4242, exe, exe+".bak", "/tmp/payload", "abc", true, runtime.GOARCH))
	shSyntaxCheck(t, buildUnixUpdateScript(4242, exe, exe+".bak", "/tmp/payload", "abc", true, "arm64"))
	shSyntaxCheck(t, buildUnixRollbackScript(4242, exe+".bak", exe, true, runtime.GOARCH))
	shSyntaxCheck(t, buildUnixRollbackScript(4242, exe+".bak", exe, true, "arm64"))
}
