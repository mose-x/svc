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

// TestJdkArchNowLivesInTheData pins the Adoptium architecture tokens.
func TestJdkArchNowLivesInTheData(t *testing.T) {
	def, _ := DefaultCatalog().Definition(JDK)
	for _, tt := range []struct{ goos, goarch, want string }{
		{"linux", "amd64", "x64"},
		{"linux", "arm64", "aarch64"},
		{"darwin", "arm64", "aarch64"},
		{"windows", "amd64", "x64"},
	} {
		a, ok := def.Backend.Platforms[tt.goos+"/"+tt.goarch]
		if !ok || a.Platform != tt.want {
			t.Errorf("%s/%s arch = %q, want %q", tt.goos, tt.goarch, a.Platform, tt.want)
		}
	}
	if a := def.Backend.Platforms["darwin/amd64"]; a.OS != "mac" {
		t.Errorf("darwin os token = %q, want mac", a.OS)
	}
}

// TestAdoptiumTwoLevelFetch pins the majors+LTS request followed by per-major
// asset requests, the semver/link/name fields and the LTS flag.
func TestAdoptiumTwoLevelFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "available_releases") {
			fmt.Fprint(w, `{"available_releases":[21,17],"available_lts_releases":[21,17]}`)
			return
		}
		if strings.Contains(r.URL.Path, "/21/") {
			fmt.Fprint(w, `[{"version":{"semver":"21.0.5+11","major":21},"binary":{"package":{"link":"https://x/jdk21.tar.gz","name":"jdk21.tar.gz","checksum":"sum21"}}}]`)
			return
		}
		fmt.Fprint(w, `[{"version":{"semver":"17.0.13+11","major":17},"binary":{"package":{"link":"https://x/jdk17.tar.gz","name":"jdk17.tar.gz","checksum":"sum17"}}}]`)
	}))
	defer srv.Close()
	def, _ := DefaultCatalog().Definition(JDK)
	spec := def.Backend
	spec.URL = srv.URL + "/available_releases"
	spec.MajorURLTemplate = srv.URL + "/assets/latest/{{major}}/hotspot?architecture={{arch}}&os={{os}}&image_type=jdk"
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	f := newGenericFetcher(cfg, nil, defWithBackend(def, spec))
	versions, err := f.FetchRemoteVersions()
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %+v %v", versions, err)
	}
	if versions[0].Version != "21.0.5+11" || !versions[0].IsLTS || versions[0].FileName != "jdk21.tar.gz" {
		t.Errorf("first = %+v", versions[0])
	}
	sum, err := f.FetchChecksum("21.0.5+11")
	if err != nil || sum != "sum21" {
		t.Errorf("checksum = %q %v", sum, err)
	}
	url, name, err := f.GetDownloadURL("17.0.13+11")
	if err != nil || url != "https://x/jdk17.tar.gz" || name != "jdk17.tar.gz" {
		t.Errorf("GetDownloadURL = %q %q %v", url, name, err)
	}
	_ = runtime.GOOS
}
