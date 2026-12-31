package sdk

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"svc/internal/config"
)

// phpWindowsFetcher builds the generic fetcher over the registry's Windows
// override for PHP (the windows.php.net regex listing).
func phpWindowsFetcher(t *testing.T, body string) *genericFetcher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	def, ok := DefaultCatalog().Definition(PHP)
	if !ok {
		t.Fatal("php missing from the registry")
	}
	spec := def.Backend.Overrides["windows"]
	spec.URL = srv.URL
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	return newGenericFetcher(cfg, config.NewSettingsManager(t.TempDir()), defWithBackend(def, spec))
}

// TestPHPWindowsRegexCapturesVsTag pins that the vs tag comes from the actual
// listing (PHP 8.3 uses vs16, 8.4+ vs17), never hardcoded, or newer versions 404.
func TestPHPWindowsRegexCapturesVsTag(t *testing.T) {
	body := `<a href="php-8.3.33-nts-Win32-vs16-x64.zip">x</a>
<a href="php-8.4.24-nts-Win32-vs17-x64.zip">y</a>
<a href="php-8.5.0-nts-Win32-vs17-x64.zip">z</a>`
	f := phpWindowsFetcher(t, body)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	want := map[string]string{"8.3.33": "vs16", "8.4.24": "vs17", "8.5.0": "vs17"}
	if len(versions) != len(want) {
		t.Fatalf("got %d versions, want %d", len(versions), len(want))
	}
	for _, v := range versions {
		vs := want[v.Version]
		if vs == "" {
			t.Errorf("unexpected version %q", v.Version)
			continue
		}
		if !strings.Contains(v.FileName, vs) || !strings.Contains(v.DownloadURL, vs) {
			t.Errorf("PHP %s: fileName/URL must carry %s, got %q / %q", v.Version, vs, v.FileName, v.DownloadURL)
		}
		if vs != "vs16" && strings.Contains(v.DownloadURL, "vs16") {
			t.Errorf("PHP %s must not use vs16: %q", v.Version, v.DownloadURL)
		}
	}
}

// TestPHPWindowsDedupsVersions keeps the first (newest-listed) build per
// version when the directory lists several archives for it.
func TestPHPWindowsDedupsVersions(t *testing.T) {
	body := `<a href="php-8.4.24-nts-Win32-vs17-x64.zip">a</a>
<a href="php-8.4.24-nts-Win32-vs17-x64.zip">dup</a>
<a href="php-8.3.33-nts-Win32-vs16-x64.zip">b</a>`
	f := phpWindowsFetcher(t, body)
	versions, err := f.FetchRemoteVersions()
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %+v %v, want 2 deduped", versions, err)
	}
}

// TestPHPWindowsGetDownloadURLResolvesTheCaptureGroup is the regression the VM
// run found: `svc url php 8.6.1` on Windows returned the raw template with
// {{g2}} in it, because GetDownloadURL took the plain-template path instead of
// reading the feed — only the listing carries the vs tag.
func TestPHPWindowsGetDownloadURLResolvesTheCaptureGroup(t *testing.T) {
	body := `<a href="php-8.4.24-nts-Win32-vs17-x64.zip">a</a>
<a href="php-8.3.33-nts-Win32-vs16-x64.zip">b</a>`
	f := phpWindowsFetcher(t, body)
	url, name, err := f.GetDownloadURL("8.4.24")
	if err != nil {
		t.Fatalf("GetDownloadURL: %v", err)
	}
	if strings.Contains(url, "{{") || strings.Contains(name, "{{") {
		t.Errorf("the template placeholder leaked: url=%q name=%q", url, name)
	}
	if !strings.Contains(url, "vs17") || name != "php-8.4.24-nts-Win32-vs17-x64.zip" {
		t.Errorf("url=%q name=%q, want the vs17 archive", url, name)
	}
}
