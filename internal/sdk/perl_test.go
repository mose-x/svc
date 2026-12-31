package sdk

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"svc/internal/config"
)

// perlWindowsFetcher builds the generic fetcher over the registry's Windows
// override for Perl (the Strawberry Perl JSON index).
func perlWindowsFetcher(t *testing.T, feed string) *genericFetcher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, feed)
	}))
	t.Cleanup(srv.Close)
	def, ok := DefaultCatalog().Definition(Perl)
	if !ok {
		t.Fatal("perl missing from the registry")
	}
	spec := def.Backend.Overrides["windows"]
	spec.URL = srv.URL
	spec.ChecksumURL = srv.URL
	cfg := &config.Config{}
	cfg.SetSvcDir(t.TempDir())
	return newGenericFetcher(cfg, config.NewSettingsManager(t.TempDir()), defWithBackend(def, spec))
}

func defWithBackend(def Definition, spec BackendSpec) Definition {
	def.Backend = spec
	return def
}

// The payload shapes strawberryperl.com/releases.json actually serves: a
// normal portable zip, an MSI mislabelled as portable, an edition with no
// portable URL, and a PDL portable zip.
const perlFeed = `[
	{"version":"5.40.5.1","date":"2026-09-03","edition":{"portable":{"url":"https://github.com/StrawberryPerl/Perl-Dist-Strawberry/releases/download/SP_54051_64bit/strawberry-perl-5.40.5.1-64bit.msi","sha256":"aaa","size":1}}},
	{"version":"5.42.3.1","date":"2026-08-17","edition":{"portable":{"url":"https://github.com/StrawberryPerl/Perl-Dist-Strawberry/releases/download/SP_54231_64bit/strawberry-perl-5.42.3.1-64bit-portable.zip","sha256":"bbb","size":2}}},
	{"version":"5.42.2.1","date":"2026-04-07","edition":{"portable":{"url":"","sha256":"","size":0}}},
	{"version":"5.40.4.1","date":"2026-04-07","edition":{"portable":{"url":"https://github.com/StrawberryPerl/Perl-Dist-Strawberry/releases/download/SP_54041_64bit/strawberry-perl-5.40.4.1-64bit-PDL.zip","sha256":"ccc","size":3}}},
	{"version":"5.42.0.1","date":"2025-08-01","edition":{"portable":{"url":"https://github.com/StrawberryPerl/Perl-Dist-Strawberry/releases/download/SP_54201_64bit/strawberry-perl-5.42.0.1-64bit-portable.zip","sha256":"ddd","size":4}}}
]`

func TestPerlWindowsSkipsNonPortableEditions(t *testing.T) {
	f := perlWindowsFetcher(t, perlFeed)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if want := []string{"5.42.3.1", "5.42.0.1", "5.40.4.1"}; !slices.Equal(got, want) {
		t.Fatalf("versions = %v, want %v (MSI and empty-URL editions dropped, newest first)", got, want)
	}
	for _, v := range versions {
		if !strings.HasSuffix(strings.ToLower(v.DownloadURL), ".zip") {
			t.Errorf("version %s: DownloadURL is not a zip archive: %s", v.Version, v.DownloadURL)
		}
		wantFile := v.DownloadURL[strings.LastIndex(v.DownloadURL, "/")+1:]
		if v.FileName != wantFile {
			t.Errorf("version %s: FileName = %q, want %q", v.Version, v.FileName, wantFile)
		}
	}
	if versions[0].Major != 5 || versions[0].ReleaseDate != "2026-08-17" {
		t.Errorf("major/date = %d / %q", versions[0].Major, versions[0].ReleaseDate)
	}
}

func TestPerlWindowsEmptyFeed(t *testing.T) {
	f := perlWindowsFetcher(t, `[]`)
	versions, err := f.FetchRemoteVersions()
	if err != nil || len(versions) != 0 {
		t.Errorf("empty feed = %+v %v, want no versions", versions, err)
	}
}

// TestPerlChecksumFromTheFeed pins the checksumField mode: the sha256 lives in
// the same JSON record, under edition.portable.sha256.
func TestPerlChecksumFromTheFeed(t *testing.T) {
	f := perlWindowsFetcher(t, perlFeed)
	sum, err := f.FetchChecksum("5.42.3.1")
	if err != nil || sum != "bbb" {
		t.Errorf("FetchChecksum = %q %v, want bbb", sum, err)
	}
	if sum, err := f.FetchChecksum("9.9.9"); err != nil || sum != "" {
		t.Errorf("unknown version = %q %v, want empty", sum, err)
	}
}

// TestPerlPortableSuffixRule pins the case-insensitive .zip rule the deleted
// isPerlPortableArchive helper enforced, now expressed as downloadURLSuffix.
func TestPerlPortableSuffixRule(t *testing.T) {
	feed := `[
		{"version":"5.42.3.1","edition":{"portable":{"url":"https://example.com/a-portable.ZIP"}}},
		{"version":"5.40.4.1","edition":{"portable":{"url":"https://example.com/a-PDL.zip"}}},
		{"version":"5.40.5.1","edition":{"portable":{"url":"https://example.com/a.msi"}}},
		{"version":"5.38.0.1","edition":{"portable":{"url":"https://example.com/a.exe"}}},
		{"version":"5.36.0.1","edition":{"portable":{"url":"https://example.com/a.tar.gz"}}}
	]`
	f := perlWindowsFetcher(t, feed)
	versions, err := f.FetchRemoteVersions()
	if err != nil {
		t.Fatalf("FetchRemoteVersions: %v", err)
	}
	var got []string
	for _, v := range versions {
		got = append(got, v.Version)
	}
	if want := []string{"5.42.3.1", "5.40.4.1"}; !slices.Equal(got, want) {
		t.Errorf("versions = %v, want %v (only zip archives, case-insensitive)", got, want)
	}
}
