package sdk

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"testing"

	"svc/internal/config"
)

// pythonFetcher builds the generic fetcher over the registry's Python spec
// against a local feed, so the asset-regex versioning and cross-page dedup can
// be exercised without GitHub.
func pythonFetcher(t *testing.T, pages map[int]string) *genericFetcher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		fmt.Sscanf(r.URL.Query().Get("page"), "%d", &page)
		fmt.Fprint(w, pages[page])
	}))
	t.Cleanup(srv.Close)
	def, ok := DefaultCatalog().Definition(Python)
	if !ok {
		t.Fatal("python missing from the registry")
	}
	spec := def.Backend
	spec.Repos = map[string]string{"default": "local/test"}
	// Point the API host at the test server by way of a custom endpoint.
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	home := t.TempDir()
	sm := config.NewSettingsManager(home)
	cur := sm.Get()
	cur.Endpoints = map[string]string{"python": srv.URL}
	if err := sm.Update(cur); err != nil {
		t.Fatalf("settings: %v", err)
	}
	return newGenericFetcher(cfg, sm, defWithBackend(def, spec))
}

// TestPythonVersionsComeFromAssetNames pins that the version is extracted from
// the asset name (the tags are dates), only install_only builds are taken, and
// the same Python version built in two dated releases resolves to the newer
// release's build (lower page number wins).
func TestPythonVersionsComeFromAssetNames(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Python)
	target := def.Backend.Targets[runtime.GOOS+"/"+runtime.GOARCH]
	asset := func(ver, stamp string) string {
		return fmt.Sprintf("cpython-%s+%s-%s-install_only.tar.gz", ver, stamp, target)
	}
	pages := map[int]string{
		1: fmt.Sprintf(`[{"tag_name":"20240415","published_at":"2024-04-15T00:00:00Z","assets":[
			{"name":%q,"browser_download_url":"https://x/new"},
			{"name":"cpython-3.12.3+20240415-%s-debug.tar.gz","browser_download_url":"https://x/debug"}]}]`, asset("3.12.3", "20240415"), target),
		2: fmt.Sprintf(`[{"tag_name":"20240101","published_at":"2024-01-01T00:00:00Z","assets":[
			{"name":%q,"browser_download_url":"https://x/old"},
			{"name":%q,"browser_download_url":"https://x/311"}]}]`, asset("3.12.3", "20240101"), asset("3.11.8", "20240101")),
	}
	f := pythonFetcher(t, pages)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if want := []string{"3.12.3", "3.11.8"}; !slices.Equal(got, want) {
		t.Fatalf("versions = %v, want %v (deduped, descending)", got, want)
	}
	for _, v := range versions {
		if v.Version == "3.12.3" && v.DownloadURL != "https://x/new" {
			t.Errorf("3.12.3 must resolve to the newer release's build, got %q", v.DownloadURL)
		}
		if v.Version == "3.12.3" && v.ReleaseDate != "2024-04-15" {
			t.Errorf("date = %q, want the newer release's", v.ReleaseDate)
		}
	}
}
