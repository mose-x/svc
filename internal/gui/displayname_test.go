package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The app's display name is spelled in twelve places that no build step derives
// from one another: the Wails window title, wails.json (which feeds both the
// macOS Info.plist templates and the NSIS installer), two Windows version-info
// resources, the DMG volume name, the Linux .desktop entry, the deb and rpm
// descriptions, the HTML <title>, both i18n catalogs and the constant a macOS
// self-update stamps back into an installed bundle's Info.plist. A rename that
// misses one of them ships an app whose window says SVC while the taskbar still
// says svc, and nothing at runtime ever complains. That is not hypothetical: the
// frontend <title> still read "SDK Version Control" two renames later, and the
// self-update stamp only ever rewrote the version keys, so an updated bundle
// kept the menu-bar name it was installed with.
//
// wails.json is the source of truth here because it is the only one of them a
// build consumes ({{.Info.ProductName}}); every other surface is compared to it.
//
// TestFileNamesStayLowercase pins the other half of the decision. Display name
// and file name are deliberately allowed to differ: Debian rejects uppercase
// package names and RPM expects lowercase, `svc` on a command line is what a
// user types, and com.wails.svc is what the Homebrew cask's `uninstall quit:`
// and every saved preference are keyed on.

func readRepoFile(t *testing.T, path string) string {
	t.Helper()
	// Paths in this guard are repo-root relative; the test runs from internal/gui.
	raw, err := os.ReadFile(filepath.Join("..", "..", path))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func decodedJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(readRepoFile(t, path)), &doc); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return doc
}

// jsonStringAt walks a dotted path through a decoded document and returns the
// string it ends on.
func jsonStringAt(t *testing.T, doc map[string]any, path string) string {
	t.Helper()
	var node any = doc
	for _, part := range strings.Split(path, ".") {
		obj, ok := node.(map[string]any)
		if !ok {
			t.Fatalf("%s: %q does not live in an object", path, part)
		}
		if node, ok = obj[part]; !ok {
			t.Fatalf("%s: no key %q", path, part)
		}
	}
	str, ok := node.(string)
	if !ok {
		t.Fatalf("%s is not a string: %v", path, node)
	}
	return str
}

// onlyCapture returns the single capture group of pattern in path. Matching
// exactly once is part of the assertion: a pattern that quietly matched two
// places would only ever guard the first of them.
func onlyCapture(t *testing.T, path, pattern string) string {
	t.Helper()
	matches := regexp.MustCompile(pattern).FindAllStringSubmatch(readRepoFile(t, path), -1)
	if len(matches) != 1 {
		t.Fatalf("%s: %q matched %d times, want exactly 1", path, pattern, len(matches))
	}
	return matches[0][1]
}

func TestDisplayNameIsSpelledTheSameEverywhere(t *testing.T) {
	const name = "SVC"
	if got := jsonStringAt(t, decodedJSON(t, "wails.json"), "info.productName"); got != name {
		t.Fatalf("wails.json info.productName is %q, want %q: every surface below is "+
			"compared against it, so a rename has to start there and move the pin with it", got, name)
	}

	surfaces := []struct {
		what string
		got  string
	}{
		{"the window title in main.go", onlyCapture(t, "main.go", `Title:\s+"([^"]+)"`)},
		{"FileDescription in winres/winres.json", onlyCapture(t, "winres/winres.json", `"FileDescription":\s*"([^"]+)"`)},
		{"ProductName in winres/winres.json", onlyCapture(t, "winres/winres.json", `"ProductName":\s*"([^"]+)"`)},
		{"FileDescription in build/windows/info.json", onlyCapture(t, "build/windows/info.json", `"FileDescription":\s*"([^"]+)"`)},
		{"ProductName in build/windows/info.json", onlyCapture(t, "build/windows/info.json", `"ProductName":\s*"([^"]+)"`)},
		{"the DMG volume name in scripts/build-macos.sh", onlyCapture(t, "scripts/build-macos.sh", `--volname "([^"]+)"`)},
		{"the DMG background title in scripts/build-macos.sh", onlyCapture(t, "scripts/build-macos.sh", `draw\.text\(\(cx, 40\), "([^"]+)"`)},
		{"the .desktop Name in scripts/build-linux.sh", onlyCapture(t, "scripts/build-linux.sh", `(?m)^Name=(.+)$`)},
		{"the HTML title in frontend/index.html", onlyCapture(t, "frontend/index.html", `<title>([^<]+)</title>`)},
		{"app.title in the English catalog", jsonStringAt(t, decodedJSON(t, "frontend/src/i18n/en.json"), "app.title")},
		{"app.title in the Chinese catalog", jsonStringAt(t, decodedJSON(t, "frontend/src/i18n/zh.json"), "app.title")},
		// A self-update replaces only Contents/MacOS/svc, so the name has to be
		// written back into the installed bundle's Info.plist by the script the
		// running binary renders. That script is built from this constant, not
		// from wails.json, which is what makes it a twelfth place to forget.
		{"the name self-update stamps into Info.plist", onlyCapture(t, "internal/update/update_unix.go", `bundleDisplayName = "([^"]+)"`)},
	}
	for _, surface := range surfaces {
		if surface.got != name {
			t.Errorf("%s is %q; wails.json info.productName is %q", surface.what, surface.got, name)
		}
	}

	// home.welcome is in neither language's row any more: the headline reads
	// "<name> (<expansion>)" now, so the name is a prefix rather than the whole
	// string. TestHomeWelcomeLeadsWithTheNameAndCarriesTheExpansion below pins
	// both languages, and asks more of them than this equality check ever did.

	// fpm runs twice, once per package format, and both descriptions are
	// user-visible (`apt show svc`, `rpm -qi svc`).
	if got := strings.Count(readRepoFile(t, "scripts/build-linux.sh"), `--description "`+name+`"`); got != 2 {
		t.Errorf("scripts/build-linux.sh has %d `--description %q` lines, want 2 (one for deb, one for rpm)", got, name)
	}

	// Both plist templates spell the name through the same wails.json field, so
	// they cannot drift from it. CFBundleDisplayName is what Launchpad and
	// Spotlight prefer; CFBundleName is what the menu bar falls back to.
	for _, plist := range []string{"build/darwin/Info.plist", "build/darwin/Info.dev.plist"} {
		for _, key := range []string{"CFBundleName", "CFBundleDisplayName"} {
			pattern := `<key>` + key + `</key>\s*<string>\{\{\.Info\.ProductName\}\}</string>`
			if !regexp.MustCompile(pattern).MatchString(readRepoFile(t, plist)) {
				t.Errorf("%s must set %s from {{.Info.ProductName}}", plist, key)
			}
		}
	}
}

func TestFileNamesStayLowercase(t *testing.T) {
	wails := decodedJSON(t, "wails.json")
	// "name" becomes the bundle identifier (com.wails.{{.Name}}) and the NSIS
	// PRODUCT_EXECUTABLE; "outputfilename" is the binary's own name on every
	// platform. Both name things that exist on disk, not the product.
	for _, path := range []string{"name", "outputfilename"} {
		if got := jsonStringAt(t, wails, path); got != "svc" {
			t.Errorf("wails.json %s is %q, want svc: it names the binary and the bundle identifier", path, got)
		}
	}
	if got := onlyCapture(t, "winres/winres.json", `"OriginalFilename":\s*"([^"]+)"`); got != "svc.exe" {
		t.Errorf("winres OriginalFilename is %q, want svc.exe: it has to name the file that really ships", got)
	}

	linux := readRepoFile(t, "scripts/build-linux.sh")
	for _, want := range []string{
		`-n svc -v "${PKG_VER}" -a "${DEB_ARCH}"`,
		`-n svc -v "${PKG_VER}" -a "${RPM_ARCH}"`,
		"Exec=/usr/bin/svc",
		`"build/bin/${ASSET_NAME}=/usr/bin/svc"`,
	} {
		if !strings.Contains(linux, want) {
			t.Errorf("scripts/build-linux.sh must keep %q: package names and install paths are not display names", want)
		}
	}

	// The bundle name, the release asset names and the self-update payload stay
	// lowercase: the Homebrew cask's `app` and `binary` stanzas, the DMG layout
	// and internal/update's asset matching are all keyed on them.
	macos := readRepoFile(t, "scripts/build-macos.sh")
	for _, want := range []string{
		`APP="build/bin/svc.app"`,
		`DMG_NAME="svc-${VERSION}-macos-${ASSET_ARCH}.dmg"`,
		`BIN_NAME="svc-${VERSION}-macos-${ASSET_ARCH}.bin"`,
		`cp "$APP/Contents/MacOS/svc"`,
	} {
		if !strings.Contains(macos, want) {
			t.Errorf("scripts/build-macos.sh must keep %q: the bundle and asset names are not display names", want)
		}
	}
}

// TestHomeWelcomeLeadsWithTheNameAndCarriesTheExpansion pins the home page
// hero, the one surface where the product name and what the product actually is
// have to appear together. The two catalogs used to split that job between
// them: English showed only "SVC", Chinese only "SDK 版本管理器", so an English
// reader got a name with no meaning and a Chinese reader got a meaning with no
// name. Both now read "<name> (<expansion>)".
//
// The expansion is not free text either. It is `cli.root.root.short` in the
// same language -- the first line `svc -h` prints -- which is also what both
// README titles spell out (TestReadmeTitlesSpellOutTheAcronym in internal/cli),
// so the window, the terminal and the repository page cannot drift into three
// different names for the same three letters. The comparison is
// case-insensitive because cobra's Short is sentence case by convention while a
// headline is title case.
func TestHomeWelcomeLeadsWithTheNameAndCarriesTheExpansion(t *testing.T) {
	name := jsonStringAt(t, decodedJSON(t, "wails.json"), "info.productName")
	for _, lang := range []string{"en", "zh"} {
		catalog := decodedJSON(t, "frontend/src/i18n/"+lang+".json")
		welcome := jsonStringAt(t, catalog, "home.welcome")
		if !strings.HasPrefix(welcome, name) {
			t.Errorf("%s home.welcome is %q; it must lead with the product name %q", lang, welcome, name)
		}
		expansion := jsonStringAt(t, catalog, "cli.root.root.short")
		if !strings.Contains(strings.ToLower(welcome), strings.ToLower(expansion)) {
			t.Errorf("%s home.welcome is %q; it must carry this language's own expansion %q (cli.root.root.short)",
				lang, welcome, expansion)
		}
	}
}
