package sdk

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"runtime"
	"sort"
	"strings"

	"svc/internal/logger"
)

// fetchGCSPrefixes implements the gcs-prefix-list backend: the GCS JSON API
// listing of "directories" (Dart's channels/stable/release/<ver>/), paginated
// by pageToken, with the version taken from a path segment of each prefix.
func (f *genericFetcher) fetchGCSPrefixes(spec BackendSpec) ([]VersionInfo, error) {
	maxPages := spec.MaxPages
	if maxPages <= 0 {
		maxPages = 100
	}
	prefixesField := spec.PrefixesField
	if prefixesField == "" {
		prefixesField = "prefixes"
	}
	tokenField := spec.PageTokenField
	if tokenField == "" {
		tokenField = "nextPageToken"
	}
	var versions []VersionInfo
	pageToken := ""
	for page := 1; page <= maxPages; page++ {
		apiURL := f.useEndpoint(spec.URL)
		if pageToken != "" {
			apiURL += "&pageToken=" + url.QueryEscape(pageToken)
		}
		resp, err := f.httpClient.Get(apiURL)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch %s version list: %w", f.def.ID, err)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("failed to fetch %s versions: HTTP %d", f.def.ID, resp.StatusCode)
		}
		var result map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("failed to parse %s version data: %w", f.def.ID, err)
		}
		resp.Body.Close()

		prefixes, _ := result[prefixesField].([]any)
		for _, p := range prefixes {
			prefix, _ := p.(string)
			segs := strings.Split(strings.TrimSuffix(prefix, "/"), "/")
			if spec.VersionSegment >= len(segs) {
				continue
			}
			ver := segs[spec.VersionSegment]
			skip := false
			for _, s := range spec.PrefixSkip {
				if ver == s {
					skip = true
				}
			}
			if skip || strings.Contains(ver, "-") {
				continue
			}
			if strings.Count(ver, ".")+1 < spec.MinParts {
				continue
			}
			url, name := f.renderTemplates(ver, runtime.GOOS, runtime.GOARCH)
			versions = append(versions, VersionInfo{
				Version:     ver,
				Major:       majorOf(ver),
				DownloadURL: f.useEndpoint(url),
				FileName:    name,
			})
		}
		next, _ := result[tokenField].(string)
		if next == "" {
			break
		}
		pageToken = next
	}
	if len(versions) == 0 {
		logger.Warn("%s version fetch produced no versions", f.def.ID)
	}
	sort.Slice(versions, func(i, j int) bool {
		return CompareVersions(versions[i].Version, versions[j].Version) > 0
	})
	return versions, nil
}
