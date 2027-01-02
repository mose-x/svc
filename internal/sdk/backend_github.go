package sdk

import (
	"fmt"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// githubRelease is the slice of the GitHub releases API shape the generic
// backend reads. The concrete fetchers each declared their own copy of this.
type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt string        `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// fetchGithubReleases implements the github-releases backend: pagination
// through the shared mirror/token chain, tag or asset-regex versioning, and
// per-platform asset selection by priority suffix.
func (f *genericFetcher) fetchGithubReleases(spec BackendSpec) ([]VersionInfo, error) {
	repo := spec.Repos["default"]
	if r, ok := spec.Repos[runtime.GOOS]; ok {
		repo = r
	}
	if repo == "" {
		return nil, fmt.Errorf("sdk %s: github backend has no repo for this platform", f.def.ID)
	}
	if specNeedsTarget(spec) && spec.Targets[runtime.GOOS+"/"+runtime.GOARCH] == "" {
		return nil, fmt.Errorf("%s prebuilt binaries are not available for %s/%s", f.def.DisplayName, runtime.GOOS, runtime.GOARCH)
	}
	pages, perPage := spec.Pages, spec.PerPage
	if pages <= 0 {
		pages = 3
	}
	if perPage <= 0 {
		perPage = 30
	}

	type pageResult struct {
		page     int
		releases []githubRelease
		err      error
	}
	results := make([]pageResult, pages)
	fetchPage := func(page int) pageResult {
		url := f.useEndpoint(fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=%d&page=%d", repo, perPage, page))
		var releases []githubRelease
		if err := fetchGithubReleasesPage(f.sm, f.httpClient, url, &releases); err != nil {
			return pageResult{page: page, err: err}
		}
		return pageResult{page: page, releases: releases}
	}
	if spec.ConcurrentPages {
		var wg sync.WaitGroup
		for p := 1; p <= pages; p++ {
			wg.Add(1)
			go func(page int) {
				defer wg.Done()
				results[page-1] = fetchPage(page)
			}(p)
		}
		wg.Wait()
	} else {
		for p := 1; p <= pages; p++ {
			r := fetchPage(p)
			results[p-1] = r
			if r.err != nil {
				return nil, fmt.Errorf("failed to fetch %s version list (page %d): %w", f.def.ID, p, r.err)
			}
			if len(r.releases) == 0 {
				break
			}
		}
	}

	var versions []VersionInfo
	seen := map[string]VersionInfo{}
	seenPage := map[string]int{}
	anyPageOK := false
	for _, r := range results {
		if r.err != nil {
			continue
		}
		anyPageOK = true
		for _, rel := range r.releases {
			if rel.Draft && !spec.IncludeDrafts {
				continue
			}
			if rel.Prerelease && !spec.IncludePrereleases {
				continue
			}
			date := ""
			if spec.DateFromPublished {
				if t, err := time.Parse(time.RFC3339, rel.PublishedAt); err == nil {
					date = t.Format("2006-01-02")
				}
			}
			if spec.AssetRegex != "" {
				versions = f.appendAssetRegexVersions(spec, rel, r.page, date, versions, seen, seenPage, runtime.GOOS, runtime.GOARCH)
				continue
			}
			ver, ok := versionFromGithubTag(spec, rel.TagName)
			if !ok {
				continue
			}
			var url, name string
			if len(spec.AssetSuffixes) == 0 && spec.URLTemplate != "" {
				// The archive naming is a pattern, not a release asset
				// (Rust's static.rust-lang.org tarballs).
				url, name = f.renderTemplates(ver, runtime.GOOS, runtime.GOARCH)
				if url == "" {
					continue
				}
			} else {
				var ok bool
				url, name, ok = f.pickGithubAsset(spec, ver, rel.Assets, runtime.GOOS, runtime.GOARCH)
				if !ok {
					continue
				}
			}
			versions = append(versions, VersionInfo{
				Version:     ver,
				Major:       majorOf(ver),
				ReleaseDate: date,
				DownloadURL: f.useEndpoint(url),
				FileName:    name,
			})
		}
	}
	if spec.DedupByVersion {
		versions = versions[:0]
		for _, v := range seen {
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 && !anyPageOK {
		return nil, fmt.Errorf("failed to fetch %s version list: every page failed", f.def.ID)
	}
	sort.Slice(versions, func(i, j int) bool {
		return CompareVersions(versions[i].Version, versions[j].Version) > 0
	})
	return versions, nil
}

// versionFromGithubTag turns a release tag into the version string this spec
// publishes, or ok=false when the tag is not a version this SDK accepts. The
// rules, in order: any TagExcludeContains fragment rejects the tag outright
// (the repo cuts releases for other modules, e.g. kustomize's kyaml/vX tags);
// each TagPrefixes entry is trimmed in order (kustomize/v then v, so both the
// current and the pre-split plain tags reduce to the bare number); TagCutAt
// keeps the part before a separator; what is left must be non-empty and have
// at least MinParts dot-separated components.
func versionFromGithubTag(spec BackendSpec, tag string) (string, bool) {
	ver := tag
	for _, frag := range spec.TagExcludeContains {
		if strings.Contains(ver, frag) {
			return "", false
		}
	}
	for _, prefix := range spec.TagPrefixes {
		ver = strings.TrimPrefix(ver, prefix)
	}
	if spec.TagCutAt != "" {
		if i := strings.Index(ver, spec.TagCutAt); i > 0 {
			ver = ver[:i]
		}
	}
	if ver == "" || strings.Count(ver, ".")+1 < spec.MinParts {
		return "", false
	}
	return ver, true
}

// appendAssetRegexVersions extracts versions from asset names (python-build-
// standalone), keeping the build from the newest page that carries a version.
func (f *genericFetcher) appendAssetRegexVersions(spec BackendSpec, rel githubRelease, page int, date string, versions []VersionInfo, seen map[string]VersionInfo, seenPage map[string]int, goos, goarch string) []VersionInfo {
	target := spec.Targets[goos+"/"+goarch]
	suffix := target + spec.AssetSuffix
	re, err := regexp.Compile(strings.ReplaceAll(spec.AssetRegex, "{{suffix}}", regexp.QuoteMeta(suffix)))
	if err != nil || target == "" {
		return versions
	}
	for _, a := range rel.Assets {
		m := re.FindStringSubmatch(a.Name)
		if m == nil {
			continue
		}
		ver := m[1]
		cand := VersionInfo{
			Version:     ver,
			Major:       majorOf(ver),
			ReleaseDate: date,
			DownloadURL: f.useEndpoint(a.BrowserDownloadURL),
			FileName:    a.Name,
		}
		if prev, exists := seenPage[ver]; !exists || page < prev {
			seen[ver] = cand
			seenPage[ver] = page
		}
	}
	return versions
}

// pickGithubAsset selects the archive for this platform: the first suffix in
// the priority list that matches an asset wins; with no match, the fallback
// templates construct one (RubyInstaller), else the release is skipped.
func (f *genericFetcher) pickGithubAsset(spec BackendSpec, ver string, assets []githubAsset, goos, goarch string) (string, string, bool) {
	target := spec.Targets[goos+"/"+goarch]
	suffixes := spec.AssetSuffixes["default"]
	if s, ok := spec.AssetSuffixes[goos]; ok {
		suffixes = s
	}
	for _, tmpl := range suffixes {
		want := strings.ReplaceAll(tmpl, "{{target}}", target)
		want = strings.ReplaceAll(want, "{{version}}", ver)
		for _, a := range assets {
			if strings.HasSuffix(a.Name, want) {
				return a.BrowserDownloadURL, a.Name, true
			}
		}
	}
	if spec.FallbackURLTemplate != "" {
		fbURL := strings.ReplaceAll(spec.FallbackURLTemplate, "{{version}}", ver)
		fbName := strings.ReplaceAll(spec.FallbackFileNameTemplate, "{{version}}", ver)
		return fbURL, fbName, true
	}
	return "", "", false
}

// specNeedsTarget reports whether this spec's asset selection looks up the
// per-platform token in spec.Targets (the {{target}} suffix table or the
// {{suffix}} of an asset-regex). A spec whose suffix list never mentions
// {{target}} (RubyInstaller's fixed "-x64.7z", built for every Windows host)
// needs none, so an empty lookup is not "platform unavailable" -- that check
// exists for platforms the feed genuinely does not build for.
//
// A spec that builds its URLs from {{platform}} (Rust's dist tarballs, Helm's
// get.helm.sh) reads spec.Platforms instead and never consults Targets; this
// function must say false for it. When it said true, fetchGithubReleases'
// availability gate fired for Rust on every host ("Rust prebuilt binaries are
// not available for darwin/arm64") even though renderTemplates resolves all
// six rows of its Platforms table.
func specNeedsTarget(spec BackendSpec) bool {
	for _, list := range spec.AssetSuffixes {
		for _, suffix := range list {
			if strings.Contains(suffix, "{{target}}") {
				return true
			}
		}
	}
	return strings.Contains(spec.AssetRegex, "{{suffix}}")
}
