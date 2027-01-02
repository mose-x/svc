package sdk

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"

	"svc/internal/config"
)

// backendDoc builds a one-SDK catalog document whose SDK is served entirely by
// a backend spec. It is the fixture for "adding an SDK is a data edit".
func backendDoc(id string, spec BackendSpec) map[string]any {
	return map[string]any{
		"categories": []any{map[string]any{"key": "runtime", "sdks": []any{id}}},
		"sdks": map[string]any{
			id: map[string]any{
				"displayName": strings.ToUpper(id),
				"color":       "#123456",
				"endpoint":    "https://example.invalid",
				"layout": map[string]any{
					"binDirs":     map[string]any{"default": []any{"bin"}},
					"env":         map[string]any{},
					"verify":      map[string]any{"default": map[string]any{"command": id, "args": []any{"--version"}}},
					"stripTopDir": map[string]any{"default": true},
				},
				"backend": spec,
			},
		},
	}
}

func backendCatalog(t *testing.T, id string, spec BackendSpec) *Catalog {
	t.Helper()
	raw, err := json.Marshal(backendDoc(id, spec))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	c, err := LoadCatalog(raw)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	return c
}

func backendFetcher(t *testing.T, id string, spec BackendSpec) *genericFetcher {
	t.Helper()
	c := backendCatalog(t, id, spec)
	def, _ := c.Definition(SdkType(id))
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	return newGenericFetcher(cfg, config.NewSettingsManager(t.TempDir()), def)
}

// TestJSONIndexBackendMatchesTheGradleShape pins the generic json-index parser
// against the exact feed shape Gradle's concrete fetcher used to parse: keep
// released non-snapshots, take the URL from the record, name the archive from
// the template, sort descending.
func TestJSONIndexBackendMatchesTheGradleShape(t *testing.T) {
	feed := `[
	  {"version":"8.5","downloadUrl":"https://services.gradle.org/distributions/gradle-8.5-bin.zip","released":true,"snapshot":false},
	  {"version":"8.6-rc-1","downloadUrl":"https://services.gradle.org/distributions/gradle-8.6-rc-1-bin.zip","released":false,"snapshot":false},
	  {"version":"8.7","downloadUrl":"https://services.gradle.org/distributions/gradle-8.7-bin.zip","released":true,"snapshot":true},
	  {"version":"7.6.4","downloadUrl":"https://services.gradle.org/distributions/gradle-7.6.4-bin.zip","released":true,"snapshot":false}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, feed)
	}))
	defer srv.Close()

	spec := BackendSpec{
		Kind: "json-index", URL: srv.URL, MirrorHost: "services.gradle.org",
		VersionField: "version", Require: map[string]any{"released": true},
		Exclude: map[string]any{"snapshot": true}, DownloadURLField: "downloadUrl",
		FileNameTemplate: "gradle-{{version}}-bin.zip",
	}
	f := backendFetcher(t, "gradle", spec)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
		if v.FileName != "gradle-"+v.Version+"-bin.zip" {
			t.Errorf("fileName = %q", v.FileName)
		}
		if !strings.Contains(v.DownloadURL, "gradle-"+v.Version+"-bin.zip") {
			t.Errorf("downloadUrl = %q", v.DownloadURL)
		}
	}
	if want := []string{"8.5", "7.6.4"}; !slices.Equal(got, want) {
		t.Errorf("versions = %v, want %v (rc and snapshot filtered, descending)", got, want)
	}

	url, name, err := f.GetDownloadURL("8.5")
	if err != nil || !strings.HasSuffix(url, "gradle-8.5-bin.zip") || name != "gradle-8.5-bin.zip" {
		t.Errorf("GetDownloadURL = %q %q %v", url, name, err)
	}
	if _, _, err := f.GetDownloadURL("9.9"); err == nil {
		t.Error("an unknown version must not resolve")
	}
}

// TestHTMLListingBackendMatchesTheMavenShape pins the Apache-directory parser:
// link texts are versions, ".."/"source"/prereleases drop, minMajor applies,
// and both templates render.
func TestHTMLListingBackendMatchesTheMavenShape(t *testing.T) {
	page := `<html><body><pre>
<a href="../">../</a>
<a href="3.8.8/">3.8.8/</a>
<a href="3.9.6/">3.9.6/</a>
<a href="4.0.0-alpha-1/">4.0.0-alpha-1/</a>
<a href="4.0.0-rc-2/">4.0.0-rc-2/</a>
<a href="2.2.1/">2.2.1/</a>
<a href="source/">source/</a>
</pre></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, page)
	}))
	defer srv.Close()

	spec := BackendSpec{
		Kind: "html-listing", URL: srv.URL, MirrorHost: "archive.apache.org",
		Selector: "pre a", TrimSuffix: "/",
		ExcludeNames: []string{"", "..", "source"}, ExcludeContains: []string{"alpha", "beta", "rc", "RC"},
		MinMajor:         3,
		URLTemplate:      "https://archive.apache.org/dist/maven/maven-3/{{version}}/binaries/apache-maven-{{version}}-bin.zip",
		FileNameTemplate: "apache-maven-{{version}}-bin.zip",
	}
	f := backendFetcher(t, "maven", spec)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
		wantURL := "https://archive.apache.org/dist/maven/maven-3/" + v.Version + "/binaries/apache-maven-" + v.Version + "-bin.zip"
		if v.DownloadURL != wantURL || v.FileName != "apache-maven-"+v.Version+"-bin.zip" {
			t.Errorf("url/name = %q / %q", v.DownloadURL, v.FileName)
		}
	}
	if want := []string{"3.9.6", "3.8.8"}; !slices.Equal(got, want) {
		t.Errorf("versions = %v, want %v", got, want)
	}
	// Maven's URL is built, not read: GetDownloadURL must not need the feed.
	url, name, err := f.GetDownloadURL("3.9.6")
	if err != nil || !strings.Contains(url, "3.9.6/binaries") || name != "apache-maven-3.9.6-bin.zip" {
		t.Errorf("GetDownloadURL = %q %q %v", url, name, err)
	}
}

// TestPlatformTemplatesAcrossAllSixCombos exercises the per-platform archive
// naming on any host, the same discipline the concrete fetchers' pure platform
// functions follow.
func TestPlatformTemplatesAcrossAllSixCombos(t *testing.T) {
	spec := BackendSpec{
		Kind: "json-index", URL: "https://example.invalid", VersionField: "version",
		URLTemplate:      "https://nodejs.org/dist/v{{version}}/node-v{{version}}-{{platform}}.{{ext}}",
		FileNameTemplate: "node-v{{version}}-{{platform}}.{{ext}}",
		Platforms: map[string]PlatformAsset{
			"windows/amd64": {Platform: "win-x64", Ext: "zip"},
			"windows/arm64": {Platform: "win-arm64", Ext: "zip"},
			"linux/amd64":   {Platform: "linux-x64", Ext: "tar.xz"},
			"linux/arm64":   {Platform: "linux-arm64", Ext: "tar.xz"},
			"darwin/amd64":  {Platform: "darwin-x64", Ext: "tar.gz"},
			"darwin/arm64":  {Platform: "darwin-arm64", Ext: "tar.gz"},
		},
	}
	f := backendFetcher(t, "nodejs", spec)
	for _, c := range []struct{ goos, goarch, suffix, ext string }{
		{"windows", "amd64", "win-x64", "zip"},
		{"windows", "arm64", "win-arm64", "zip"},
		{"linux", "amd64", "linux-x64", "tar.xz"},
		{"linux", "arm64", "linux-arm64", "tar.xz"},
		{"darwin", "amd64", "darwin-x64", "tar.gz"},
		{"darwin", "arm64", "darwin-arm64", "tar.gz"},
	} {
		url, name := f.renderTemplates("22.11.0", c.goos, c.goarch)
		want := "node-v22.11.0-" + c.suffix + "." + c.ext
		if name != want || !strings.HasSuffix(url, want) {
			t.Errorf("%s/%s: url=%q name=%q, want suffix %q", c.goos, c.goarch, url, name, want)
		}
	}
	if url, _ := f.renderTemplates("22.11.0", "plan9", "amd64"); url != "" {
		t.Errorf("an unmapped platform must render no URL, got %q", url)
	}
}

// TestDataOnlySdkNeedsNoGoFetcher is the promise of the whole registry: a
// catalog entry with a backend is registered and fetches without any Go
// constructor existing for it.
func TestDataOnlySdkNeedsNoGoFetcher(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"version":"1.2.3","released":true},{"version":"1.10.0","released":true}]`)
	}))
	defer srv.Close()

	spec := BackendSpec{
		Kind: "json-index", URL: srv.URL, VersionField: "version",
		Require:     map[string]any{"released": true},
		URLTemplate: "https://example.invalid/zig-{{version}}.tar.xz", FileNameTemplate: "zig-{{version}}.tar.xz",
	}
	c := backendCatalog(t, "zig", spec)
	if _, exists := concreteFetchers[SdkType("zig")]; exists {
		t.Fatal("the fixture must be an SDK with no Go fetcher")
	}
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	r := newRegistryFromCatalog(cfg, config.NewSettingsManager(t.TempDir()), c)
	f := r.Get(SdkType("zig"))
	if f == nil {
		t.Fatal("a data-only SDK was not registered")
	}
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	if len(versions) != 2 || versions[0].Version != "1.10.0" {
		t.Errorf("versions = %+v, want 1.10.0 first (semantic descending)", versions)
	}
	if versions[0].DownloadURL != "https://example.invalid/zig-1.10.0.tar.xz" {
		t.Errorf("url = %q", versions[0].DownloadURL)
	}
}

func TestBackendMirrorsTheCustomEndpoint(t *testing.T) {
	var listPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		listPath = r.URL.Path
		fmt.Fprint(w, `[{"version":"8.5","downloadUrl":"https://services.gradle.org/distributions/gradle-8.5-bin.zip","released":true}]`)
	}))
	defer srv.Close()

	spec := BackendSpec{
		Kind: "json-index", URL: srv.URL + "/versions/all", MirrorHost: "services.gradle.org",
		VersionField: "version", Require: map[string]any{"released": true},
		DownloadURLField: "downloadUrl", FileNameTemplate: "gradle-{{version}}-bin.zip",
	}
	c := backendCatalog(t, "gradle", spec)
	def, _ := c.Definition("gradle")
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	home := t.TempDir()
	sm := config.NewSettingsManager(home)
	cur := sm.Get()
	cur.Endpoints = map[string]string{"gradle": srv.URL}
	if err := sm.Update(cur); err != nil {
		t.Fatalf("settings: %v", err)
	}
	f := newGenericFetcher(cfg, sm, def)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	if listPath != "/versions/all" {
		t.Errorf("the list request went to %q, want the mirrored path", listPath)
	}
	if len(versions) != 1 || !strings.HasPrefix(versions[0].DownloadURL, srv.URL) {
		t.Errorf("the download URL was not mirrored: %+v", versions)
	}
}

func TestBackendErrorPaths(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "boom") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, `not json`)
	}))
	defer srv.Close()

	t.Run("http failure", func(t *testing.T) {
		f := backendFetcher(t, "x", BackendSpec{Kind: "json-index", URL: srv.URL + "/boom", VersionField: "version", URLTemplate: "u"})
		if _, err := f.FetchRemoteVersions(); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Errorf("err = %v, want an HTTP 500 failure", err)
		}
	})
	t.Run("bad json", func(t *testing.T) {
		f := backendFetcher(t, "x", BackendSpec{Kind: "json-index", URL: srv.URL, VersionField: "version", URLTemplate: "u"})
		if _, err := f.FetchRemoteVersions(); err == nil || !strings.Contains(err.Error(), "parse") {
			t.Errorf("err = %v, want a parse failure", err)
		}
	})
	t.Run("unknown kind is rejected by validation", func(t *testing.T) {
		raw, _ := json.Marshal(backendDoc("x", BackendSpec{Kind: "telepathy", URL: srv.URL, URLTemplate: "u"}))
		if _, err := LoadCatalog(raw); err == nil || !strings.Contains(err.Error(), "unknown backend kind") {
			t.Errorf("err = %v, want validation to reject the kind", err)
		}
	})
	t.Run("unknown kind at fetch time", func(t *testing.T) {
		// A hand-built definition bypasses catalog validation, so the fetch
		// path's own default branch is exercised too.
		cfg := &config.Config{}
		cfg.SetSvcDir(t.TempDir())
		f := newGenericFetcher(cfg, nil, Definition{ID: "x", Backend: BackendSpec{Kind: "telepathy", URL: srv.URL}})
		if _, err := f.FetchRemoteVersions(); err == nil || !strings.Contains(err.Error(), "unknown backend kind") {
			t.Errorf("err = %v, want an unknown-kind failure", err)
		}
	})
}

func TestValidateBackendRejectsIncompleteSpecs(t *testing.T) {
	for _, c := range []struct {
		name string
		spec BackendSpec
		want string
	}{
		{"unknown kind", BackendSpec{Kind: "nope", URL: "https://x", URLTemplate: "u"}, "unknown backend kind"},
		{"no url", BackendSpec{Kind: "json-index", URLTemplate: "u"}, "no url"},
		{"no url source", BackendSpec{Kind: "json-index", URL: "https://x", VersionField: "v"}, "urlTemplate or downloadUrlField"},
		{"json without versionField", BackendSpec{Kind: "json-index", URL: "https://x", URLTemplate: "u"}, "no versionField"},
		{"html without selector", BackendSpec{Kind: "html-listing", URL: "https://x", URLTemplate: "u"}, "no selector"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateBackend("x", c.spec)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
	if err := validateBackend("x", BackendSpec{}); err != nil {
		t.Errorf("an absent backend is fine (Go fetcher), got %v", err)
	}
}

// TestJSONIndexBackendMatchesTheNodeShape pins the Node migration: the "v"
// prefix stripped, majors below 16 dropped, LTS read from a polymorphic field,
// the date carried, and the archive named per platform from the data's map.
func TestJSONIndexBackendMatchesTheNodeShape(t *testing.T) {
	feed := `[
	  {"version":"v22.11.0","date":"2024-10-29","lts":"Jod"},
	  {"version":"v23.1.0","date":"2024-10-24","lts":false},
	  {"version":"v15.14.0","date":"2021-04-06","lts":false},
	  {"version":"v18.20.4","date":"2024-07-08","lts":"Hydrogen"}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, feed)
	}))
	defer srv.Close()

	def, _ := DefaultCatalog().Definition(NodeJS)
	spec := def.Backend
	spec.URL = srv.URL
	f := backendFetcher(t, "nodejs", spec)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if want := []string{"23.1.0", "22.11.0", "18.20.4"}; !slices.Equal(got, want) {
		t.Fatalf("versions = %v, want %v (v15 dropped, descending)", got, want)
	}
	byVer := map[string]VersionInfo{}
	for _, v := range versions {
		byVer[v.Version] = v
	}
	if !byVer["22.11.0"].IsLTS || byVer["23.1.0"].IsLTS {
		t.Errorf("LTS flags wrong: %+v", byVer)
	}
	if byVer["22.11.0"].ReleaseDate != "2024-10-29" {
		t.Errorf("date = %q", byVer["22.11.0"].ReleaseDate)
	}
	// The archive name must carry this host's platform token from the data.
	asset := spec.Platforms[runtime.GOOS+"/"+runtime.GOARCH]
	wantName := "node-v22.11.0-" + asset.Platform + "." + asset.Ext
	if byVer["22.11.0"].FileName != wantName {
		t.Errorf("fileName = %q, want %q", byVer["22.11.0"].FileName, wantName)
	}
}

// TestNodeChecksumFromShasums pins the ChecksumFetcher the generic backend
// gained for Node: fetch SHASUMS256.txt and match the archive's file name.
func TestNodeChecksumFromShasums(t *testing.T) {
	def, _ := DefaultCatalog().Definition(NodeJS)
	asset := def.Backend.Platforms[runtime.GOOS+"/"+runtime.GOARCH]
	archive := "node-v22.11.0-" + asset.Platform + "." + asset.Ext
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "aaaa1111  %s\nbbbb2222  node-v22.11.0-other.tar.gz\n", archive)
	}))
	defer srv.Close()

	spec := def.Backend
	spec.ChecksumURLTemplate = srv.URL + "/v{{version}}/SHASUMS256.txt"
	f := backendFetcher(t, "nodejs", spec)
	sum, err := f.FetchChecksum("22.11.0")
	if err != nil || sum != "aaaa1111" {
		t.Errorf("FetchChecksum = %q %v, want aaaa1111", sum, err)
	}
	// A version with no matching line yields no checksum, not an error.
	if sum, err := f.FetchChecksum("99.0.0"); err != nil || sum != "" {
		t.Errorf("unknown version checksum = %q %v, want empty", sum, err)
	}
}

// TestJSONIndexNestedAssetsMatchesTheGoShape pins the go.dev migration: only
// stable releases, the archive whose os/arch match this host, the file name
// and URL taken from the selected file, and the sha256 read off it.
func TestJSONIndexNestedAssetsMatchesTheGoShape(t *testing.T) {
	feed := `[
	  {"version":"go1.23.4","stable":true,"files":[
	    {"filename":"go1.23.4.src.tar.gz","os":"","arch":"","kind":"source","sha256":"src"},
	    {"filename":"go1.23.4.linux-amd64.tar.gz","os":"linux","arch":"amd64","kind":"archive","sha256":"lin64"},
	    {"filename":"go1.23.4.darwin-arm64.tar.gz","os":"darwin","arch":"arm64","kind":"archive","sha256":"macarm"}]},
	  {"version":"go1.24rc1","stable":false,"files":[
	    {"filename":"go1.24rc1.linux-amd64.tar.gz","os":"linux","arch":"amd64","kind":"archive","sha256":"rc"}]},
	  {"version":"go1.22.10","stable":true,"files":[
	    {"filename":"go1.22.10.windows-amd64.zip","os":"windows","arch":"amd64","kind":"archive","sha256":"win"}]}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, feed)
	}))
	defer srv.Close()

	def, _ := DefaultCatalog().Definition(Golang)
	spec := def.Backend
	spec.URL = srv.URL
	f := backendFetcher(t, "go", spec)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	// On a host with no matching archive the version is skipped, exactly as
	// the concrete fetcher did; on linux/darwin/windows amd64/arm64 it is kept.
	for _, v := range versions {
		if v.Version == "1.24rc1" {
			t.Error("a non-stable release must be filtered")
		}
		if !strings.Contains(v.FileName, v.Version) {
			t.Errorf("fileName %q does not carry the version", v.FileName)
		}
		if v.DownloadURL != "https://go.dev/dl/"+v.FileName {
			t.Errorf("url = %q, want the go.dev/dl prefix + file name", v.DownloadURL)
		}
	}
	// The checksum comes off the selected file for this host.
	sum, err := f.FetchChecksum("1.23.4")
	if err != nil {
		t.Fatalf("FetchChecksum: %v", err)
	}
	wantByHost := map[string]string{"linux/amd64": "lin64", "darwin/arm64": "macarm"}
	if want, ok := wantByHost[runtime.GOOS+"/"+runtime.GOARCH]; ok && sum != want {
		t.Errorf("checksum = %q, want %q", sum, want)
	}
}

// TestRubyWindowsOverrideNeedsNoTarget is the regression the Windows VM found:
// `svc versions ruby` failed with "Ruby prebuilt binaries are not available for
// windows/arm64". The Windows override selects RubyInstaller's fixed
// "-x64.7z" assets (no {{target}} in the suffix), so the missing target entry
// in the Unix targets table is not "platform unavailable".
func TestRubyWindowsOverrideNeedsNoTarget(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Ruby)
	f := &genericFetcher{def: def}

	if !specNeedsTarget(def.Backend) {
		t.Error("the Unix Ruby spec selects its asset by {{target}}; it must need a target")
	}
	win := f.specFor("windows")
	if specNeedsTarget(win) {
		t.Error("the Windows override picks a fixed -x64.7z suffix and must not need a target")
	}
	if len(win.AssetSuffixes["default"]) == 0 || !strings.HasSuffix(win.AssetSuffixes["default"][0], "-x64.7z") {
		t.Errorf("windows suffixes = %v, want the RubyInstaller -x64.7z rule", win.AssetSuffixes["default"])
	}
	if win.Repos["default"] != "oneclick/rubyinstaller2" {
		t.Errorf("windows repo = %q, want oneclick/rubyinstaller2", win.Repos["default"])
	}
	// The merged override still carries the Unix targets table (no
	// windows/arm64 entry), which is exactly what the old unconditional check
	// tripped over.
	if _, ok := win.Targets["windows/arm64"]; ok || len(win.Targets) == 0 {
		t.Fatalf("fixture assumption broken: the Windows override should keep the Unix targets table (%v)", win.Targets)
	}

	// Rust names its archive from {{platform}} (the Platforms table), not from
	// the Targets token table: it must NOT be gated on a target entry. When it
	// was, `svc versions rust` failed on every host with "Rust prebuilt
	// binaries are not available for <goos>/<goarch>".
	if d, _ := DefaultCatalog().Definition(Rust); specNeedsTarget(d.Backend) {
		t.Error("the Rust spec builds its URL from {{platform}}; it must not be gated on the Targets table")
	}
}

// TestURLTemplateBackendIsNotGatedOnTargets is the `svc versions rust`
// regression: a github-releases spec that builds its download URL from
// {{platform}} + Platforms (empty Targets) must not trip the availability
// gate, and must still resolve a URL for all six platforms.
func TestURLTemplateBackendIsNotGatedOnTargets(t *testing.T) {
	def, ok := DefaultCatalog().Definition(Rust)
	if !ok {
		t.Fatal("no Rust definition in the catalog")
	}
	if got := len(def.Backend.Targets); got != 0 {
		t.Fatalf("fixture assumption broken: Rust now has %d Targets entries", got)
	}
	if specNeedsTarget(def.Backend) {
		t.Fatal("specNeedsTarget says Rust needs a Targets entry; the gate would reject it")
	}
	g := newGenericFetcher(nil, nil, def)
	for _, plat := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64"} {
		goos, goarch, _ := strings.Cut(plat, "/")
		url, name := g.renderTemplates("1.2.3", goos, goarch)
		if url == "" || name == "" {
			t.Errorf("renderTemplates(%s) = (%q, %q), want a URL and a file name", plat, url, name)
		}
	}
}
