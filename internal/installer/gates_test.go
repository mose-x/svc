package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"svc/internal/sdk"
)

// traitFetcher is fakeVersionFetcher with the three trait answers a test sets:
// the supported-platform list, the prerequisite list and whether the download
// is a raw binary.
type traitFetcher struct {
	*fakeVersionFetcher
	platforms []string
	prereqs   []sdk.SdkType
	raw       bool
}

func (f *traitFetcher) SupportedPlatforms() []string { return f.platforms }
func (f *traitFetcher) Prerequisites() []sdk.SdkType { return f.prereqs }
func (f *traitFetcher) RawBinary() bool              { return f.raw }

// notThisHost returns a goos/goarch combo other than the one the test runs on,
// so a platform gate built from it refuses on every CI operating system.
func notThisHost() string {
	if runtime.GOOS == "windows" && runtime.GOARCH == "arm64" {
		return "linux/amd64"
	}
	return "windows/arm64"
}

// TestPlatformGateRefusesAnUnsupportedHost pins the marker the shell shows
// when an SDK does not ship for this host (Protocol Buffers has no
// windows/arm64 build): the code and both params have to survive, because the
// CLI turns the code into exit 2 and the GUI interpolates the params into a
// translated sentence.
func TestPlatformGateRefusesAnUnsupportedHost(t *testing.T) {
	host := runtime.GOOS + "/" + runtime.GOARCH
	f := &traitFetcher{fakeVersionFetcher: &fakeVersionFetcher{kind: sdk.Protoc}, platforms: []string{notThisHost()}}

	err := platformGate(f)
	if err == nil {
		t.Fatal("platformGate = nil for a host outside the list, want a refusal")
	}
	for _, fragment := range []string{
		"[svc:platform-unsupported]",
		`"sdk":"Protocol Buffers"`,
		`"platform":"` + host + `"`,
	} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("the refusal %q does not carry %q", err, fragment)
		}
	}

	// The host's own combo passes.
	f.platforms = []string{host}
	if err := platformGate(f); err != nil {
		t.Errorf("platformGate = %v for the host's own combo, want nil", err)
	}
	// No list at all means every platform, which is every SDK but protoc.
	f.platforms = nil
	if err := platformGate(f); err != nil {
		t.Errorf("platformGate = %v for an unrestricted SDK, want nil", err)
	}
}

// TestVersionEntryPointsRefuseAnUnsupportedPlatformBeforeAnyFetch pins where
// the gate sits: every version entry point refuses before the fetcher runs, so
// the user reads one translated sentence instead of a transport error -- and
// no network request is made for a platform the SDK does not build for.
func TestVersionEntryPointsRefuseAnUnsupportedPlatform(t *testing.T) {
	svc := newScanTestService(t, nil)
	fake := &fakeVersionFetcher{kind: sdk.Protoc, versions: []sdk.VersionInfo{{Version: "37.1"}}}
	svc.registry.Register(&traitFetcher{fakeVersionFetcher: fake, platforms: []string{notThisHost()}})

	for name, call := range map[string]func() error{
		"GetRemoteVersions":     func() error { _, err := svc.GetRemoteVersions(string(sdk.Protoc)); return err },
		"RefreshRemoteVersions": func() error { _, err := svc.RefreshRemoteVersions(string(sdk.Protoc)); return err },
		"GetSdkDownloadURL":     func() error { _, err := svc.GetSdkDownloadURL(string(sdk.Protoc), "37.1"); return err },
		"InstallSdk":            func() error { return svc.InstallSdk(string(sdk.Protoc), "37.1") },
	} {
		err := call()
		if err == nil {
			t.Errorf("%s = nil on an unsupported platform, want platform-unsupported", name)
			continue
		}
		if !strings.Contains(err.Error(), "[svc:platform-unsupported]") {
			t.Errorf("%s = %v, want the platform-unsupported marker", name, err)
		}
	}
	if n := fake.fetchCount(); n != 0 {
		t.Errorf("the fetcher ran %d time(s) for an unsupported platform, want 0", n)
	}
}

// TestPrerequisiteGateRefusesWithoutTheRequiredSdk pins the need-sdk marker
// for a prerequisite that is neither active in svc nor runnable on PATH. The
// prerequisite here is a type with no verify command at all ("fakesdk"), which
// makes the answer deterministic on every host regardless of what JDK the
// machine happens to have.
func TestPrerequisiteGateRefusesWithoutTheRequiredSdk(t *testing.T) {
	svc := newScanTestService(t, nil)
	f := &traitFetcher{
		fakeVersionFetcher: &fakeVersionFetcher{kind: sdk.Kotlin},
		prereqs:            []sdk.SdkType{"fakesdk"},
	}

	err := svc.prerequisiteGate(f)
	if err == nil {
		t.Fatal("prerequisiteGate = nil without the prerequisite, want a refusal")
	}
	for _, fragment := range []string{
		"[svc:need-sdk]",
		`"name":"Kotlin"`,
		`"sdk":"fakesdk"`,
	} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("the refusal %q does not carry %q", err, fragment)
		}
	}

	// Once the prerequisite has an active version in svc the gate opens.
	if err := svc.cfg.SetActiveVersion("fakesdk", "1.0.0"); err != nil {
		t.Fatalf("SetActiveVersion: %v", err)
	}
	if err := svc.prerequisiteGate(f); err != nil {
		t.Errorf("prerequisiteGate = %v with the prerequisite active, want nil", err)
	}

	// An SDK with no prerequisites always passes.
	if err := svc.prerequisiteGate(&traitFetcher{fakeVersionFetcher: &fakeVersionFetcher{kind: sdk.Protoc}}); err != nil {
		t.Errorf("prerequisiteGate = %v for an SDK with no prerequisites, want nil", err)
	}
}

// TestInstallSdkRefusesWithoutThePrerequisiteBeforeDownloading pins the
// placement of the check inside InstallSdk: a direct binding call must not get
// as far as the download either.
func TestInstallSdkRefusesWithoutThePrerequisiteBeforeDownloading(t *testing.T) {
	svc := newScanTestService(t, nil)
	fake := &fakeVersionFetcher{kind: sdk.Kotlin}
	svc.registry.Register(&traitFetcher{fakeVersionFetcher: fake, prereqs: []sdk.SdkType{"fakesdk"}})

	err := svc.InstallSdk(string(sdk.Kotlin), "2.5.0")
	if err == nil {
		t.Fatal("InstallSdk = nil without the prerequisite, want a refusal")
	}
	if !strings.Contains(err.Error(), "[svc:need-sdk]") {
		t.Errorf("InstallSdk = %v, want the need-sdk refusal", err)
	}
	if n := fake.fetchCount(); n != 0 {
		t.Errorf("the fetcher ran %d time(s) before the prerequisite check, want 0", n)
	}
}

// TestPlaceRawBinaryInstallsTheExecutable pins the kubectl path: the download
// IS the program, so it lands in the version directory under its own name,
// executable, and the temp file is gone.
func TestPlaceRawBinaryInstallsTheExecutable(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "kubectl")
	const body = "#!/bin/sh\necho kubectl\n"
	if err := os.WriteFile(src, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "1.38.0", "kubectl")
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		t.Fatal(err)
	}
	if err := placeRawBinary(src, dst); err != nil {
		t.Fatalf("placeRawBinary: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat %s: %v", dst, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		t.Errorf("installed binary is not executable: %v", info.Mode())
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != body {
		t.Errorf("installed content = %q (%v), want the downloaded bytes", got, err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("the temp download %s survived the move (err=%v)", src, err)
	}
}
