package sdk

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"svc/internal/config"
)

// flutterFixtureJSON mirrors the real releases_{platform}.json structure:
// base_url + releases[] mixing channels, duplicating a version across x64 and
// arm64 (as the macOS file does), spanning several dates.
const flutterFixtureJSON = `{
  "base_url": "https://storage.googleapis.com/flutter_infra_release/releases",
  "releases": [
    {"channel":"beta","version":"3.48.0-0.2.pre","dart_sdk_arch":"x64","release_date":"2026-08-19T23:06:18.388479Z","archive":"beta/windows/flutter_windows_3.48.0-0.2.pre-beta.zip","sha256":"beta-sum"},
    {"channel":"stable","version":"3.47.1","dart_sdk_arch":"x64","release_date":"2026-08-19T22:09:02.684964Z","archive":"stable/windows/flutter_windows_3.47.1-stable.zip","sha256":"sum-3471-x64"},
    {"channel":"stable","version":"3.47.1","dart_sdk_arch":"arm64","release_date":"2026-08-19T22:01:23.784964Z","archive":"stable/macos/flutter_macos_arm64_3.47.1-stable.zip","sha256":"sum-3471-arm64"},
    {"channel":"stable","version":"3.44.8","dart_sdk_arch":"x64","release_date":"2026-07-23T23:18:37.123456Z","archive":"stable/windows/flutter_windows_3.44.8-stable.zip","sha256":"sum-3448-x64"}
  ]
}`

func flutterFetcher(t *testing.T, url string) *genericFetcher {
	t.Helper()
	def, ok := DefaultCatalog().Definition(Flutter)
	if !ok {
		t.Fatal("flutter missing from the registry")
	}
	spec := def.Backend
	spec.URL = url
	spec.ChecksumURL = url
	spec.Overrides = nil
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	return newGenericFetcher(cfg, nil, defWithBackend(def, spec))
}

// TestFlutterStableOnlyAndArchPreference pins channel filtering, per-version
// dedup preferring the host arch, base_url-relative URLs and the date part.
func TestFlutterStableOnlyAndArchPreference(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, flutterFixtureJSON)
	}))
	defer srv.Close()
	f := flutterFetcher(t, srv.URL)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if len(got) != 2 || got[0] != "3.47.1" || got[1] != "3.44.8" {
		t.Fatalf("versions = %v, want [3.47.1 3.44.8] (beta dropped, deduped, descending)", got)
	}
	v := versions[0]
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		if !strings.Contains(v.DownloadURL, "macos_arm64") || v.FileName != "flutter_macos_arm64_3.47.1-stable.zip" {
			t.Errorf("darwin/arm64 must prefer the arm64 archive: %q / %q", v.DownloadURL, v.FileName)
		}
	} else if !strings.Contains(v.DownloadURL, "flutter_windows_3.47.1") {
		t.Errorf("other hosts prefer the x64 archive: %q", v.DownloadURL)
	}
	if !strings.HasPrefix(v.DownloadURL, "https://storage.googleapis.com/flutter_infra_release/releases/") {
		t.Errorf("URL must come from base_url: %q", v.DownloadURL)
	}
	if v.ReleaseDate != "2026-08-19" {
		t.Errorf("date = %q, want the date part of release_date", v.ReleaseDate)
	}
	sum, err := f.FetchChecksum("3.47.1")
	want := "sum-3471-x64"
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		want = "sum-3471-arm64"
	}
	if err != nil || sum != want {
		t.Errorf("checksum = %q %v, want %q", sum, err, want)
	}
}

// TestFlutterGetDownloadURLFallsBackToThePattern pins the naming-pattern
// fallback when the metadata cannot be fetched (older releases are pruned).
func TestFlutterGetDownloadURLFallsBackToThePattern(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	f := flutterFetcher(t, srv.URL)
	url, fileName, err := f.GetDownloadURL("3.44.8")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	def, _ := DefaultCatalog().Definition(Flutter)
	a := def.Backend.Platforms[runtime.GOOS+"/"+runtime.GOARCH]
	if !strings.HasSuffix(url, "."+a.Ext) || !strings.Contains(url, a.OS) {
		t.Errorf("url = %q, want .%s and %s", url, a.Ext, a.OS)
	}
	if !strings.Contains(fileName, "3.44.8") || !strings.HasSuffix(fileName, "-stable."+a.Ext) {
		t.Errorf("fileName = %q", fileName)
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		if !strings.Contains(url, "_arm64") || !strings.Contains(fileName, "_arm64") {
			t.Errorf("darwin/arm64 must carry the _arm64 suffix: %q / %q", url, fileName)
		}
	}
}

// TestFlutterArchSuffixNowLivesInTheData pins the macOS arm64 archive suffix.
func TestFlutterArchSuffixNowLivesInTheData(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Flutter)
	for _, tt := range []struct{ goos, goarch, want string }{
		{"darwin", "amd64", "macos"},
		{"darwin", "arm64", "macos_arm64"},
		{"linux", "amd64", "linux"},
		{"windows", "arm64", "windows"},
	} {
		a, ok := def.Backend.Platforms[tt.goos+"/"+tt.goarch]
		if !ok || a.Platform != tt.want {
			t.Errorf("%s/%s platform = %q, want %q", tt.goos, tt.goarch, a.Platform, tt.want)
		}
	}
}

// TestFlutterReleasesJSONURLPerPlatform pins the per-GOOS metadata override.
func TestFlutterReleasesJSONURLPerPlatform(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Flutter)
	for goos, want := range map[string]string{
		"darwin":  "releases_macos.json",
		"linux":   "releases_linux.json",
		"windows": "releases_windows.json",
	} {
		ov, ok := def.Backend.Overrides[goos]
		if goos == "linux" {
			if !strings.HasSuffix(def.Backend.URL, want) {
				t.Errorf("base url = %q, want %s", def.Backend.URL, want)
			}
			continue
		}
		if !ok || !strings.HasSuffix(ov.URL, want) {
			t.Errorf("%s override url = %q, want %s", goos, ov.URL, want)
		}
	}
}
