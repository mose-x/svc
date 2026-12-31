package sdk

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"svc/internal/config"
)

func dartDef(t *testing.T) Definition {
	t.Helper()
	def, ok := DefaultCatalog().Definition(Dart)
	if !ok {
		t.Fatal("dart missing from the registry")
	}
	return def
}

// TestDartArchNowLivesInTheData pins the six platform tokens: Dart ships arm64
// for every OS, so the token depends only on goarch.
func TestDartArchNowLivesInTheData(t *testing.T) {
	def := dartDef(t)
	for _, tt := range []struct{ goos, goarch, want string }{
		{"windows", "amd64", "x64"},
		{"windows", "arm64", "arm64"},
		{"linux", "amd64", "x64"},
		{"linux", "arm64", "arm64"},
		{"darwin", "amd64", "x64"},
		{"darwin", "arm64", "arm64"},
	} {
		t.Run(tt.goos+"-"+tt.goarch, func(t *testing.T) {
			a, ok := def.Backend.Platforms[tt.goos+"/"+tt.goarch]
			if !ok || a.Platform != tt.want {
				t.Errorf("platform token = %q, want %q", a.Platform, tt.want)
			}
		})
	}
}

func TestDartOSNameNowLivesInTheData(t *testing.T) {
	def := dartDef(t)
	for _, tt := range []struct{ goos, want string }{
		{"windows", "windows"},
		{"linux", "linux"},
		{"darwin", "macos"},
	} {
		a, ok := def.Backend.Platforms[tt.goos+"/amd64"]
		if !ok || a.OS != tt.want {
			t.Errorf("os token for %s = %q, want %q", tt.goos, a.OS, tt.want)
		}
	}
}

// TestDartFileNameIncludesVersion pins the versioned archive name: the
// FileName is the temp file in TmpDir during install, and a version-less name
// made different versions collide.
func TestDartFileNameIncludesVersion(t *testing.T) {
	def := dartDef(t)
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	f := newGenericFetcher(cfg, nil, def)
	for _, tt := range []struct{ goos, goarch, version, want string }{
		{"windows", "amd64", "3.5.0", "dartsdk-windows-x64-3.5.0-release.zip"},
		{"linux", "arm64", "3.4.1", "dartsdk-linux-arm64-3.4.1-release.zip"},
		{"darwin", "amd64", "2.19.6", "dartsdk-macos-x64-2.19.6-release.zip"},
	} {
		t.Run(tt.want, func(t *testing.T) {
			_, name := f.renderTemplates(tt.version, tt.goos, tt.goarch)
			if name != tt.want {
				t.Errorf("name = %q, want %q", name, tt.want)
			}
		})
	}
}

func TestDartGetDownloadURLVersionedFileName(t *testing.T) {
	def := dartDef(t)
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	f := newGenericFetcher(cfg, nil, def)
	url, fileName, err := f.GetDownloadURL("3.5.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(fileName, "3.5.0") || !strings.HasSuffix(fileName, "-release.zip") {
		t.Errorf("fileName = %q", fileName)
	}
	if !strings.Contains(url, "/3.5.0/sdk/") {
		t.Errorf("url = %q", url)
	}
}

// TestDartGCSPagination pins the prefix listing: versions come from the fourth
// path segment, "latest" and prereleases drop, and a pageToken fetches more.
func TestDartGCSPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("pageToken") == "" {
			fmt.Fprint(w, `{"prefixes":["channels/stable/release/3.6.0/","channels/stable/release/latest/","channels/stable/release/3.7.0-1.2.beta/"],"nextPageToken":"t2"}`)
			return
		}
		fmt.Fprint(w, `{"prefixes":["channels/stable/release/3.5.4/"]}`)
	}))
	defer srv.Close()
	def := dartDef(t)
	spec := def.Backend
	spec.URL = srv.URL + "?prefix=x"
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	f := newGenericFetcher(cfg, nil, defWithBackend(def, spec))
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if len(got) != 2 || got[0] != "3.6.0" || got[1] != "3.5.4" {
		t.Errorf("versions = %v, want [3.6.0 3.5.4] (latest/beta dropped, both pages read)", got)
	}
}
