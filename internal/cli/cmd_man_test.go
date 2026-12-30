package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"svc/internal/svclock"
)

// TestManWritesEveryPageIntoTheNamedDirectory drives the command end to end:
// the envelope it prints, the files it leaves behind, and the agreement between
// the two. A page count that does not match the directory is the failure a
// caller packaging the manual would hit.
func TestManWritesEveryPageIntoTheNamedDirectory(t *testing.T) {
	dir := t.TempDir()
	code, s := pipedRun(t, nil, "--json", "--lang", "en", "man", dir)
	if code != ExitOK {
		t.Fatalf("svc man = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	var result ManResult
	decodeJSON(t, s, &result)
	if result.Directory != dir {
		t.Errorf("directory = %q, want %q", result.Directory, dir)
	}
	if result.Count != len(result.Pages) || result.Count < 40 {
		t.Fatalf("count = %d for %d pages, want the two to agree and to cover the tree", result.Count, len(result.Pages))
	}
	for _, name := range result.Pages {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("page %s was reported but not written: %v", name, err)
		}
		if !strings.HasPrefix(string(raw), ".TH ") {
			t.Errorf("page %s does not start with a .TH header:\n%s", name, raw)
		}
	}
	if !strings.Contains(strings.Join(result.Pages, " "), "svc.1") {
		t.Errorf("the front page is missing from %v", result.Pages)
	}
	if s.stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing under --json", s.stderr)
	}
}

// TestManDefaultsToTheUserManpath covers both platforms' answers to "no
// directory given": the Unixes write into the user's manpath, Windows has no
// man(1) and must ask for a directory rather than invent one.
func TestManDefaultsToTheUserManpath(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	var home string
	code, s := pipedRun(t, func(h string) { home = h }, "--lang", "en", "man")

	if runtime.GOOS == "windows" {
		if code != ExitUsage {
			t.Fatalf("svc man on Windows = exit %d, want %d; stderr:\n%s", code, ExitUsage, s.stderr)
		}
		if !strings.Contains(s.stderr.String(), "directory") {
			t.Errorf("the Windows refusal does not say what to pass:\n%s", s.stderr)
		}
		return
	}
	if code != ExitOK {
		t.Fatalf("svc man = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	want := filepath.Join(home, ".local", "share", "man", "man1", "svc.1")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("the default manpath has no front page at %s: %v", want, err)
	}
}

func TestManHonoursXDGDataHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no manpath and no default directory")
	}
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	code, s := pipedRun(t, nil, "--lang", "en", "man")
	if code != ExitOK {
		t.Fatalf("svc man = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	if _, err := os.Stat(filepath.Join(data, "man", "man1", "svc.1")); err != nil {
		t.Fatalf("XDG_DATA_HOME was ignored: %v", err)
	}
}

// TestManWritesTheLanguageOfTheRun is the reason the pages are generated rather
// than checked in: the default language is the one the app speaks, and a page
// written in English under a Chinese run would be a second, untranslated copy
// of the help.
func TestManWritesTheLanguageOfTheRun(t *testing.T) {
	dir := t.TempDir()
	code, s := pipedRun(t, nil, "man", dir)
	if code != ExitOK {
		t.Fatalf("svc man = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "svc.1"))
	if err != nil {
		t.Fatalf("read the front page: %v", err)
	}
	if !strings.Contains(string(raw), ".SH 名称") {
		t.Errorf("the default-language page is not Chinese:\n%s", raw)
	}
}

func TestManRejectsTwoDirectories(t *testing.T) {
	s := newStreams()
	code := Execute(ExecuteInput{
		Args:     []string{"man", "one", "two"},
		Catalogs: shippedCatalogs(t),
		Stdin:    s.stdin,
		Stdout:   s.stdout,
		Stderr:   s.stderr,
		OpenHome: closedHome(t),
		Env:      &Environment{EnvLang: "en"},
	})
	if code != ExitUsage {
		t.Fatalf("two directories = exit %d, want %d", code, ExitUsage)
	}
}

// TestManKeepsTheHintOffStdout pins the output contract: the count is a result,
// the advice about MANPATH is not, and a pipe must not have to filter it out.
func TestManKeepsTheHintOffStdout(t *testing.T) {
	dir := t.TempDir()
	code, s := pipedRun(t, nil, "--lang", "en", "man", dir)
	if code != ExitOK {
		t.Fatalf("svc man = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	if !strings.Contains(s.stdout.String(), dir) {
		t.Errorf("stdout does not report where the pages went:\n%s", s.stdout)
	}
	if strings.Contains(s.stdout.String(), "MANPATH") {
		t.Errorf("the MANPATH advice leaked into the result stream:\n%s", s.stdout)
	}
}

// TestManRunsWhileAnotherSvcHoldsTheLock is the executable form of "generating
// pages is not a mutating SVC operation": it writes only to the directory the
// user named, so an install in progress must not block it and it must not queue
// behind one.
func TestManRunsWhileAnotherSvcHoldsTheLock(t *testing.T) {
	dir := t.TempDir()
	var svcDir string
	openHome := tempHome(t, func(home string) {
		svcDir = filepath.Join(home, ".svc")
		if err := os.MkdirAll(svcDir, 0o755); err != nil {
			t.Fatalf("mkdir the SVC dir: %v", err)
		}
	})
	lock, err := svclock.TryAcquire(svcDir)
	if err != nil {
		t.Fatalf("take the operation lock: %v", err)
	}
	defer lock.Release()

	s := newStreams()
	code := Execute(ExecuteInput{
		Args:     []string{"--lang", "en", "--no-wait", "man", dir},
		Catalogs: shippedCatalogs(t),
		Stdin:    s.stdin,
		Stdout:   s.stdout,
		Stderr:   s.stderr,
		OpenHome: openHome,
		Env:      &Environment{},
	})
	if code != ExitOK {
		t.Fatalf("svc man under a held lock = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "svc.1")); err != nil {
		t.Fatalf("the pages were not written while the lock was held: %v", err)
	}
}

// TestManNeedsNoServiceGraph asserts the command never bootstraps: building the
// service graph self-heals fourteen SDK layouts and rewrites shims.json, which
// is a great deal of writing to answer a question about the command tree. The
// files bootstrap would leave behind are the evidence.
func TestManNeedsNoServiceGraph(t *testing.T) {
	dir := t.TempDir()
	var home string
	code, s := pipedRun(t, func(h string) { home = h }, "--lang", "en", "man", dir)
	if code != ExitOK {
		t.Fatalf("svc man = exit %d, want %d; stderr:\n%s", code, ExitOK, s.stderr)
	}
	// shims.json is what a bootstrap rewrites; config.json is not evidence,
	// because config.NewConfig creates it while opening the home view.
	if _, err := os.Stat(filepath.Join(home, ".svc", "shims.json")); err == nil {
		t.Error("svc man bootstrapped the service graph: shims.json was written")
	}
}
