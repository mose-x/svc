package cli

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// manRunner builds the real command tree with a resolved catalog but no SVC
// home: rendering a page reads the tree and the catalogs, nothing else. The
// language is pinned per test because the assertions compare prose.
func manRunner(t *testing.T, lang string) *runner {
	t.Helper()
	r := newRunner(t, newStreams(), globalFlags{}, closedHome(t))
	r.in.Env = &Environment{EnvLang: lang}
	if err := r.resolveEarlyCatalog(); err != nil {
		t.Fatalf("resolveEarlyCatalog: %v", err)
	}
	r.root = r.newRootCommand()
	return r
}

func manPageNamed(t *testing.T, pages []manPage, file string) manPage {
	t.Helper()
	for _, page := range pages {
		if page.File == file {
			return page
		}
	}
	t.Fatalf("no page named %q among %d pages", file, len(pages))
	return manPage{}
}

// TestManPagesCoverTheCommandsHelpTeaches cross-checks the renderer against a
// second, independent walk of the tree: the one the README guard uses, which
// reads cobra's own "Available Commands" output. A page for every command help
// lists, and no page for a carrier help hides, is the property that keeps the
// manual from describing a command this build does not have.
func TestManPagesCoverTheCommandsHelpTeaches(t *testing.T) {
	r := manRunner(t, "en")
	pages := r.renderManPages(manMeta{Version: "9.9.9", Date: "2026-01-02"})

	paths := commandTree(t)
	if len(paths) < 40 {
		t.Fatalf("the help walk found %d commands, far fewer than this repo ships", len(paths))
	}
	if len(pages) != len(paths)+1 {
		t.Errorf("rendered %d pages for %d commands plus the root", len(pages), len(paths))
	}
	for _, path := range paths {
		file := strings.ReplaceAll("svc "+path, " ", "-") + ".1"
		if page := manPageNamed(t, pages, file); page.Body == "" {
			t.Errorf("page %s is empty", file)
		}
	}
	manPageNamed(t, pages, "svc.1")
	for _, absent := range []string{"svc-__refresh.1", "svc-__complete.1"} {
		for _, page := range pages {
			if page.File == absent {
				t.Errorf("a hidden carrier got a manual page: %s", absent)
			}
		}
	}
}

func TestRoffTextEscapesWhatTheFormatterWouldOtherwiseRead(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"a backslash becomes the escape glyph", `C:\Users`, `C:\eUsers`},
		{"a hyphen is not a hyphenation point", "--json", `\-\-json`},
		{"a leading dot is text, not a request", ".TH fake 1", `\&.TH fake 1`},
		{"a leading apostrophe is text too", "'quoted", `\&'quoted`},
		{"only the line start is protected", "see .TH below", `see .TH below`},
		{"every line is protected on its own", ".a\n.b", "\\&.a\n\\&.b"},
		{"the escapes it inserts are not escaped again", `a\b-c`, `a\eb\-c`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := roffText(c.in); got != c.want {
				t.Errorf("roffText(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestRoffArgQuotesAndEscapes(t *testing.T) {
	if got, want := roffArg(`a"b\c`), `"a\(dqb\ec"`; got != want {
		t.Errorf("roffArg = %q, want %q", got, want)
	}
}

// TestManRootPageCarriesTheSectionsManReads pins the page structure. The
// headings are the catalog's own labels, upper-cased the way roff headings are,
// so a page and --help name a section the same thing.
func TestManRootPageCarriesTheSectionsManReads(t *testing.T) {
	r := manRunner(t, "en")
	root := manPageNamed(t, r.renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"}), "svc.1")

	for _, want := range []string{
		`.TH "SVC" 1 "2026-01-02" "svc 4.0.1" "User Commands"`,
		".SH NAME", ".SH USAGE", ".SH DESCRIPTION", ".SH FLAGS",
		".SH AVAILABLE COMMANDS", ".SH EXIT STATUS", ".SH SEE ALSO",
	} {
		if !strings.Contains(root.Body, want) {
			t.Errorf("the root page has no %q:\n%s", want, root.Body)
		}
	}
	if !strings.Contains(root.Body, `svc \- `) {
		t.Errorf("the NAME line does not escape its dash:\n%s", root.Body)
	}
	// The front page is where a script's author looks for the exit codes.
	for _, code := range []string{"0", "1", "2", "3", "4", "5", "6", "7"} {
		if !strings.Contains(root.Body, ".TP\n\\fB"+code+"\\fR\n") {
			t.Errorf("the exit-status table has no entry for %s", code)
		}
	}
}

// TestManExitStatusCoversEveryMappedExitCode is the drift guard: a new exit code
// that the exit-code table maps to must also reach the manual, or the front
// page silently stops being the contract it claims to be.
func TestManExitStatusCoversEveryMappedExitCode(t *testing.T) {
	r := manRunner(t, "en")
	root := manPageNamed(t, r.renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"}), "svc.1")

	wanted := map[int]bool{ExitOK: true}
	for _, code := range codeExitCodes {
		wanted[code] = true
	}
	for code := range wanted {
		if !strings.Contains(root.Body, ".TP\n\\fB"+strconv.Itoa(code)+"\\fR\n") {
			t.Errorf("exit code %d is mapped by codeExitCodes but has no manual entry", code)
		}
	}
}

func TestManSubcommandPageOmitsTheRootOnlySections(t *testing.T) {
	r := manRunner(t, "en")
	pages := r.renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"})
	list := manPageNamed(t, pages, "svc-list.1")

	if strings.Contains(list.Body, ".SH EXIT STATUS") {
		t.Errorf("a subcommand page repeated the exit-status table:\n%s", list.Body)
	}
	if !strings.Contains(list.Body, `.SH SEE ALSO`) || !strings.Contains(list.Body, `\fBsvc\fR(1)`) {
		t.Errorf("a subcommand page does not point back at svc(1):\n%s", list.Body)
	}
	// The global flags are inherited, and a reader of one page must still see
	// them; the alias is the command's own.
	if !strings.Contains(list.Body, ".SH GLOBAL FLAGS") {
		t.Errorf("a subcommand page dropped the inherited flags:\n%s", list.Body)
	}
	if !strings.Contains(list.Body, ".SH ALIASES") || !strings.Contains(list.Body, "ls") {
		t.Errorf("the list page does not name its alias:\n%s", list.Body)
	}
}

func TestManPagesFollowTheLanguage(t *testing.T) {
	en := manPageNamed(t, manRunner(t, "en").renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"}), "svc.1")
	zh := manPageNamed(t, manRunner(t, "zh").renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"}), "svc.1")

	if !strings.Contains(en.Body, ".SH NAME") {
		t.Errorf("the English page has no NAME heading:\n%s", en.Body)
	}
	if !strings.Contains(zh.Body, ".SH 名称") {
		t.Errorf("the Chinese page has no 名称 heading:\n%s", zh.Body)
	}
	if strings.Contains(zh.Body, ".SH NAME") {
		t.Error("the Chinese page still carries the English heading")
	}
	if !strings.Contains(zh.Body, "SDK 版本管理") && !strings.Contains(zh.Body, "版本") {
		t.Errorf("the Chinese page carries no Chinese prose:\n%s", zh.Body)
	}
}

// TestManDescriptionKeepsTheAuthorsLineBreaks is why the description is set
// no-fill: the root's long help aligns the two legacy commands with spaces, and
// a formatter that reflows the paragraph would destroy that alignment.
func TestManDescriptionKeepsTheAuthorsLineBreaks(t *testing.T) {
	r := manRunner(t, "en")
	root := manPageNamed(t, r.renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"}), "svc.1")

	if !strings.Contains(root.Body, ".nf\n") || !strings.Contains(root.Body, "\n.fi\n") {
		t.Errorf("the description is not set no-fill:\n%s", root.Body)
	}
	for _, want := range []string{"svc init", "svc version"} {
		if !strings.Contains(root.Body, want) {
			t.Errorf("the description lost the legacy command %q", want)
		}
	}
}

func TestManFlagEntriesCarryShortFormsAndValues(t *testing.T) {
	r := manRunner(t, "en")
	root := manPageNamed(t, r.renderManPages(manMeta{Version: "4.0.1", Date: "2026-01-02"}), "svc.1")

	for _, want := range []string{
		".TP\n\\fB\\-\\-json\\fR\n",
		".TP\n\\fB\\-q\\fR, \\fB\\-\\-quiet\\fR\n",
		".TP\n\\fB\\-\\-lang\\fR \\fIstring\\fR\n",
	} {
		if !strings.Contains(root.Body, want) {
			t.Errorf("the flag table has no %q:\n%s", want, root.Body)
		}
	}
	// --gui is a desktop-entry carrier; help hides it and so must the manual.
	if strings.Contains(root.Body, `\-\-gui`) {
		t.Error("the manual teaches the hidden --gui carrier")
	}
}

func TestDefaultManDirPerPlatform(t *testing.T) {
	for _, c := range []struct {
		name string
		goos string
		home string
		xdg  string
		want string
	}{
		{"windows has no man", "windows", `C:\Users\x`, "", ""},
		{"linux without XDG", "linux", "/home/x", "", filepath.Join("/home/x", ".local", "share", "man", "man1")},
		{"linux with XDG", "linux", "/home/x", "/data", filepath.Join("/data", "man", "man1")},
		{"macos without XDG", "darwin", "/Users/x", "", filepath.Join("/Users/x", ".local", "share", "man", "man1")},
		{"macos honours XDG too", "darwin", "/Users/x", "/data", filepath.Join("/data", "man", "man1")},
		{"no home is no default", "linux", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := defaultManDir(c.goos, c.home, c.xdg); got != c.want {
				t.Errorf("defaultManDir(%q, %q, %q) = %q, want %q", c.goos, c.home, c.xdg, got, c.want)
			}
		})
	}
}
