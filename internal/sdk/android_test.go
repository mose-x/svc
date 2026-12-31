package sdk

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"svc/internal/config"
)

func androidFetcher(t *testing.T, body string, status int) *genericFetcher {
	t.Helper()
	def, ok := DefaultCatalog().Definition(Android)
	if !ok {
		t.Fatal("android missing from the registry")
	}
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	f := newGenericFetcher(cfg, nil, def)
	f.SetHTTPClient(&http.Client{Transport: &stubXMLRoundTripper{body: body, status: status}})
	return f
}

type stubXMLRoundTripper struct {
	body   string
	status int
}

func (s *stubXMLRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	st := s.status
	if st == 0 {
		st = http.StatusOK
	}
	return &http.Response{
		StatusCode: st,
		Header:     http.Header{"Content-Type": []string{"application/xml"}},
		Body:       io.NopCloser(strings.NewReader(s.body)),
	}, nil
}

func TestAndroidXMLHostOSParsing(t *testing.T) {
	xmlData := []byte(`<?xml version="1.0"?>
<sdk-repository>
  <remotePackage path="cmdline-tools;22.0">
    <revision><major>22</major><minor>0</minor><micro>0</micro></revision>
    <archives>
      <archive><complete><url>commandlinetools-linux-15859902_latest.zip</url><size>155000000</size></complete><host-os>linux</host-os></archive>
      <archive><complete><url>commandlinetools-win-15859902_latest.zip</url><size>155000000</size></complete><host-os>windows</host-os></archive>
    </archives>
  </remotePackage>
</sdk-repository>`)
	var repo androidRepository
	if err := xml.Unmarshal(xmlData, &repo); err != nil {
		t.Fatalf("failed to parse XML: %v", err)
	}
	if len(repo.Packages) != 1 || repo.Packages[0].Path != "cmdline-tools;22.0" || repo.Packages[0].Revision.Major != 22 {
		t.Fatalf("package = %+v", repo.Packages)
	}
	a := repo.Packages[0].Archives.Archive
	if len(a) != 2 || a[0].OS != "linux" || a[1].OS != "windows" {
		t.Errorf("host-os must parse as a child element: %+v", a)
	}
}

func TestAndroidXMLHostArchParsing(t *testing.T) {
	xmlData := []byte(`<?xml version="1.0"?>
<sdk-repository>
  <remotePackage path="cmdline-tools;22.0">
    <revision><major>22</major><minor>0</minor><micro>0</micro></revision>
    <archives>
      <archive><complete><url>a.zip</url></complete><host-os>linux</host-os><host-arch>aarch64</host-arch></archive>
      <archive><complete><url>b.zip</url></complete><host-os>linux</host-os><host-arch>x64</host-arch></archive>
      <archive><complete><url>c.zip</url></complete><host-os>windows</host-os></archive>
    </archives>
  </remotePackage>
</sdk-repository>`)
	var repo androidRepository
	if err := xml.Unmarshal(xmlData, &repo); err != nil {
		t.Fatalf("parse: %v", err)
	}
	a := repo.Packages[0].Archives.Archive
	if a[0].HostArch != "aarch64" || a[1].HostArch != "x64" || a[2].HostArch != "" {
		t.Errorf("host-arch = %q %q %q", a[0].HostArch, a[1].HostArch, a[2].HostArch)
	}
}

// TestAndroidHostArchNowLivesInTheData pins the goarch -> host-arch tokens.
func TestAndroidHostArchNowLivesInTheData(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Android)
	for _, tt := range []struct{ goos, goarch, want string }{
		{"linux", "amd64", "x64"},
		{"linux", "arm64", "aarch64"},
		{"darwin", "arm64", "aarch64"},
		{"windows", "amd64", "x64"},
	} {
		a, ok := def.Backend.Platforms[tt.goos+"/"+tt.goarch]
		if !ok || a.Platform != tt.want {
			t.Errorf("%s/%s token = %q, want %q", tt.goos, tt.goarch, a.Platform, tt.want)
		}
	}
}

func TestAndroidPrefersArchMatchingArchive(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Android)
	osKey := def.Backend.Platforms[runtime.GOOS+"/"+runtime.GOARCH].OS
	body := fmt.Sprintf(`<?xml version="1.0"?>
<sdk-repository>
  <remotePackage path="cmdline-tools;22.0">
    <revision><major>22</major><minor>0</minor><micro>0</micro></revision>
    <archives>
      <archive><complete><url>cmdline-aarch64.zip</url></complete><host-os>%s</host-os><host-arch>aarch64</host-arch></archive>
      <archive><complete><url>cmdline-x64.zip</url></complete><host-os>%s</host-os><host-arch>x64</host-arch></archive>
    </archives>
  </remotePackage>
</sdk-repository>`, osKey, osKey)
	f := androidFetcher(t, body, 0)
	versions, err := f.FetchRemoteVersions()
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions = %+v %v", versions, err)
	}
	want := def.Backend.Platforms[runtime.GOOS+"/"+runtime.GOARCH].Platform
	if want != "" && versions[0].FileName != "cmdline-"+want+".zip" {
		t.Errorf("selected %q on %s; want the %s archive", versions[0].FileName, runtime.GOARCH, want)
	}
}

func TestAndroidSkipsPrereleaseCmdlineTools(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Android)
	osKey := def.Backend.Platforms[runtime.GOOS+"/"+runtime.GOARCH].OS
	body := fmt.Sprintf(`<?xml version="1.0"?>
<sdk-repository>
  <remotePackage path="cmdline-tools;14.0-alpha01">
    <revision><major>14</major><minor>0</minor><micro>0</micro></revision>
    <archives><archive><complete><url>pre.zip</url></complete><host-os>%s</host-os></archive></archives>
  </remotePackage>
  <remotePackage path="cmdline-tools;13.0">
    <revision><major>13</major><minor>0</minor><micro>0</micro></revision>
    <archives><archive><complete><url>stable.zip</url></complete><host-os>%s</host-os></archive></archives>
  </remotePackage>
  <remotePackage path="platform-tools;35.0.0">
    <revision><major>35</major><minor>0</minor><micro>0</micro></revision>
    <archives><archive><complete><url>pt.zip</url></complete><host-os>%s</host-os></archive></archives>
  </remotePackage>
</sdk-repository>`, osKey, osKey, osKey)
	f := androidFetcher(t, body, 0)
	versions, err := f.FetchRemoteVersions()
	if err != nil || len(versions) != 1 || versions[0].Version != "13.0.0" {
		t.Fatalf("versions = %+v %v; want only the stable cmdline-tools 13.0.0", versions, err)
	}
}

func TestAndroidGetDownloadURLNoFallback(t *testing.T) {
	f := androidFetcher(t, "", http.StatusInternalServerError)
	if _, _, err := f.GetDownloadURL("14.0"); err == nil {
		t.Fatal("a failed fetch must surface, not fall back silently")
	}
}

func TestAndroidBinDirsCoverPostSdkManagerInstalls(t *testing.T) {
	dirs := DefaultCatalog().BinDirs(Android, runtime.GOOS)
	for _, want := range []string{"cmdline-tools/bin", "platform-tools", "emulator"} {
		found := false
		for _, d := range dirs {
			if d == want {
				found = true
			}
		}
		if !found {
			t.Errorf("bin dirs %v missing %q", dirs, want)
		}
	}
}
