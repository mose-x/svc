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

func dotnetDef(t *testing.T) Definition {
	t.Helper()
	def, ok := DefaultCatalog().Definition(DotNet)
	if !ok {
		t.Fatal("dotnet missing from the registry")
	}
	return def
}

// TestDotnetRIDNowLivesInTheData pins the six runtime IDs.
func TestDotnetRIDNowLivesInTheData(t *testing.T) {
	def := dotnetDef(t)
	for _, tt := range []struct{ goos, goarch, want string }{
		{"windows", "amd64", "win-x64"},
		{"windows", "arm64", "win-arm64"},
		{"linux", "amd64", "linux-x64"},
		{"linux", "arm64", "linux-arm64"},
		{"darwin", "amd64", "osx-x64"},
		{"darwin", "arm64", "osx-arm64"},
	} {
		a, ok := def.Backend.Platforms[tt.goos+"/"+tt.goarch]
		if !ok || a.Platform != tt.want {
			t.Errorf("%s/%s RID = %q, want %q", tt.goos, tt.goarch, a.Platform, tt.want)
		}
	}
}

// TestDotnetURLAndFileNamePattern pins the SDK blob naming on this host.
func TestDotnetURLAndFileNamePattern(t *testing.T) {
	def := dotnetDef(t)
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	f := newGenericFetcher(cfg, nil, def)
	a := def.Backend.Platforms[runtime.GOOS+"/"+runtime.GOARCH]
	url, name := f.renderTemplates("10.0.400", runtime.GOOS, runtime.GOARCH)
	wantName := "dotnet-sdk-10.0.400-" + a.Platform + "." + a.Ext
	if name != wantName || !strings.HasSuffix(url, "/Sdk/10.0.400/"+wantName) {
		t.Errorf("url/name = %q / %q, want %q", url, name, wantName)
	}
}

const dotnetIndexFixture = `{"releases-index":[
  {"channel-version":"10.0","latest-sdk":"10.0.400"},
  {"channel-version":"9.0","latest-sdk":"9.0.300"},
  {"channel-version":"11.0","latest-sdk":"11.0.100-preview.7.26381.103"},
  {"channel-version":"8.0","latest-sdk":""}
]}`

func dotnetFetcher(t *testing.T, body string) *genericFetcher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	def := dotnetDef(t)
	spec := def.Backend
	spec.URL = srv.URL
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	return newGenericFetcher(cfg, nil, defWithBackend(def, spec))
}

// TestDotnetLatestSDKPerChannel pins that the version is latest-sdk (not the
// runtime latest-release), preview SDKs and empty channels drop, and LTS is
// the even-major rule.
func TestDotnetLatestSDKPerChannel(t *testing.T) {
	f := dotnetFetcher(t, dotnetIndexFixture)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if len(got) != 2 || got[0] != "10.0.400" || got[1] != "9.0.300" {
		t.Fatalf("versions = %v, want [10.0.400 9.0.300]", got)
	}
	if !versions[0].IsLTS || versions[1].IsLTS {
		t.Errorf("LTS flags = %v %v, want even-major true / odd false", versions[0].IsLTS, versions[1].IsLTS)
	}
	if versions[0].Major != 10 {
		t.Errorf("major = %d, want the channel major 10", versions[0].Major)
	}
}

func TestDotnetAllChannelsSkippedIsAnError(t *testing.T) {
	f := dotnetFetcher(t, `{"releases-index":[{"channel-version":"11.0","latest-sdk":"11.0.100-preview.1"}]}`)
	if _, err := f.FetchRemoteVersions(); err == nil {
		t.Fatal("an index with no installable SDK must error, not return empty")
	}
}
