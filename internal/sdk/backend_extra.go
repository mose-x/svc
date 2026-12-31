package sdk

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sort"
	"strings"
)

// The adoptium backend serves the JDK: one request lists the available major
// versions (and which are LTS), then one request per major lists that major's
// newest assets for this os/arch. The field paths are the Adoptium API's; the
// URLs and platform tokens stay in the data.
func (f *genericFetcher) fetchAdoptium(spec BackendSpec) ([]VersionInfo, error) {
	resp, err := f.httpClient.Get(f.useEndpoint(spec.URL))
	if err != nil {
		return nil, fmt.Errorf("failed to get available JDK versions: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch jdk versions: HTTP %d", resp.StatusCode)
	}
	var releases struct {
		AvailableReleases    []int `json:"available_releases"`
		AvailableLTSReleases []int `json:"available_lts_releases"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("failed to parse JDK version list: %w", err)
	}
	lts := map[int]bool{}
	for _, v := range releases.AvailableLTSReleases {
		lts[v] = true
	}
	osName, arch := f.platformTokens(spec)
	if osName == "" {
		return nil, fmt.Errorf("current operating system is not supported")
	}
	var versions []VersionInfo
	for _, major := range releases.AvailableReleases {
		assets, err := f.adoptiumAssets(spec, major, osName, arch)
		if err != nil {
			continue // a major with no build for this platform is skipped
		}
		for _, a := range assets {
			link, _ := lookupField(a, "binary.package.link").(string)
			if link == "" {
				continue
			}
			semver, _ := lookupField(a, "version.semver").(string)
			maj, _ := lookupField(a, "version.major").(float64)
			name, _ := lookupField(a, "binary.package.name").(string)
			versions = append(versions, VersionInfo{
				Version:     semver,
				Major:       int(maj),
				DownloadURL: f.useEndpoint(link),
				FileName:    name,
				IsLTS:       lts[int(maj)],
			})
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		return CompareVersions(versions[i].Version, versions[j].Version) > 0
	})
	return versions, nil
}

func (f *genericFetcher) adoptiumAssets(spec BackendSpec, major int, osName, arch string) ([]map[string]any, error) {
	url := strings.ReplaceAll(spec.MajorURLTemplate, "{{major}}", fmt.Sprintf("%d", major))
	url = strings.ReplaceAll(url, "{{os}}", osName)
	url = strings.ReplaceAll(url, "{{arch}}", arch)
	resp, err := f.httpClient.Get(f.useEndpoint(url))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var assets []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&assets); err != nil {
		return nil, err
	}
	return assets, nil
}

// adoptiumChecksum reads the package checksum off the matching asset.
func (f *genericFetcher) adoptiumChecksum(spec BackendSpec, version string) (string, error) {
	osName, arch := f.platformTokens(spec)
	major := majorOf(version)
	assets, err := f.adoptiumAssets(spec, major, osName, arch)
	if err != nil {
		return "", err
	}
	for _, a := range assets {
		if semver, _ := lookupField(a, "version.semver").(string); semver == version {
			sum, _ := lookupField(a, "binary.package.checksum").(string)
			return sum, nil
		}
	}
	return "", nil
}

// platformTokens resolves the feed's os/arch naming from the data's platform
// map (OS token + Platform token), falling back to GOOS/GOARCH.
func (f *genericFetcher) platformTokens(spec BackendSpec) (string, string) {
	if a, ok := spec.Platforms[runtime.GOOS+"/"+runtime.GOARCH]; ok {
		osName := a.OS
		if osName == "" {
			osName = runtime.GOOS
		}
		return osName, a.Platform
	}
	return runtime.GOOS, runtime.GOARCH
}

// androidRepository is the repository2-*.xml shape: remote packages with a
// revision and per-os/arch archives.
type androidRepository struct {
	XMLName  xml.Name         `xml:"sdk-repository"`
	Packages []androidPackage `xml:"remotePackage"`
}

type androidPackage struct {
	Path     string `xml:"path,attr"`
	Revision struct {
		Major int `xml:"major"`
		Minor int `xml:"minor"`
		Micro int `xml:"micro"`
	} `xml:"revision"`
	Archives struct {
		Archive []struct {
			OS       string `xml:"host-os"`
			HostArch string `xml:"host-arch"`
			URL      string `xml:"complete>url"`
		} `xml:"archive"`
	} `xml:"archives"`
}

// fetchAndroidRepository serves the Android cmdline-tools: stable packages
// only, one entry per revision, the archive matching this os and arch (with
// the legacy empty-arch fallback).
func (f *genericFetcher) fetchAndroidRepository(spec BackendSpec) ([]VersionInfo, error) {
	resp, err := f.httpClient.Get(f.useEndpoint(spec.URL))
	if err != nil {
		return nil, fmt.Errorf("android repository request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("android repository returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 100*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("failed to read android repository response: %w", err)
	}
	var repo androidRepository
	if err := xml.Unmarshal(body, &repo); err != nil {
		return nil, fmt.Errorf("failed to parse android repository XML: %w", err)
	}
	osName, arch := f.platformTokens(spec)
	seen := map[string]bool{}
	var versions []VersionInfo
	for _, pkg := range repo.Packages {
		if !strings.HasPrefix(pkg.Path, spec.PathPrefix) {
			continue
		}
		ver, ok := strings.CutPrefix(pkg.Path, spec.PathPrefix)
		if !ok || strings.Contains(ver, "-") {
			continue // pre-release builds carry a suffix
		}
		version := fmt.Sprintf("%d.%d.%d", pkg.Revision.Major, pkg.Revision.Minor, pkg.Revision.Micro)
		if seen[version] {
			continue
		}
		seen[version] = true
		url, name := "", ""
		legacyURL, legacyName := "", ""
		for _, a := range pkg.Archives.Archive {
			if a.OS != osName && a.OS != "" {
				continue
			}
			full := f.useEndpoint(spec.URLPrefix + a.URL)
			segs := strings.Split(a.URL, "/")
			fileName := segs[len(segs)-1]
			if a.HostArch == arch {
				url, name = full, fileName
				break
			}
			if a.HostArch == "" && legacyURL == "" {
				legacyURL, legacyName = full, fileName
			}
		}
		if url == "" {
			url, name = legacyURL, legacyName
		}
		if url == "" {
			continue
		}
		versions = append(versions, VersionInfo{
			Version:     version,
			Major:       pkg.Revision.Major,
			DownloadURL: url,
			FileName:    name,
		})
	}
	sort.Slice(versions, func(i, j int) bool {
		return CompareVersions(versions[i].Version, versions[j].Version) > 0
	})
	return versions, nil
}
