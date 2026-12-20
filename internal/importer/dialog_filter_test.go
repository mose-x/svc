package importer

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"svc/internal/wailsrt"
)

// dialogFake captures the filters SelectLocalFile hands to the runtime and
// returns a canned answer. The real macOS runtime turns each filter segment
// into a UTType; these tests pin the contract that keeps that conversion
// safe, because a bad segment crashes the app before any Go code can react.
type dialogFake struct {
	gotTitle   string
	gotFilters []wailsrt.FileFilter
	path       string
	err        error
}

func (f *dialogFake) Context() context.Context  { return context.Background() }
func (f *dialogFake) EventsEmit(string, ...any) {}
func (f *dialogFake) OpenDirectoryDialog(string) (string, error) {
	return "", errors.New("not used by SelectLocalFile")
}
func (f *dialogFake) Quit() {}
func (f *dialogFake) OpenFileDialog(title string, filters []wailsrt.FileFilter) (string, error) {
	f.gotTitle = title
	f.gotFilters = filters
	return f.path, f.err
}

// singleExtGlob is the only shape macOS can convert to a concrete UTType:
// "*." followed by one extension with no interior dot. "tar.gz"/"tar.xz"
// resolve to nil and crash the dialog; a bare "*" or "*.*" becomes a dynamic
// UTType that filters nothing usefully.
var singleExtGlob = regexp.MustCompile(`^\*\.[A-Za-z0-9]+$`)

func TestSelectLocalFileFiltersAreSingleExtensionGlobs(t *testing.T) {
	f := &dialogFake{path: "/tmp/sdk.zip"}
	s := &Service{rt: f}
	if _, err := s.SelectLocalFile(); err != nil {
		t.Fatalf("SelectLocalFile: %v", err)
	}
	if len(f.gotFilters) == 0 {
		t.Fatal("SelectLocalFile passed no filters to the dialog")
	}
	for _, filter := range f.gotFilters {
		for _, seg := range strings.Split(filter.Pattern, ";") {
			if !singleExtGlob.MatchString(seg) {
				t.Errorf("filter %q segment %q is not a single-extension glob; macOS UTType conversion returns nil for compound extensions (tar.gz) and crashes the app with NSInvalidArgumentException", filter.DisplayName, seg)
			}
		}
	}
}

// TestSelectLocalFileFiltersCoverEveryExtractableFormat ties the dialog to
// the extractor's real capability list (extractor.go: zip, tar.gz/tgz,
// tar.xz, 7z). A format the extractor accepts but the dialog hides is a
// format users cannot import; a format the dialog shows but the extractor
// rejects is a guaranteed failure after selection.
func TestSelectLocalFileFiltersCoverEveryExtractableFormat(t *testing.T) {
	f := &dialogFake{path: "/tmp/sdk.zip"}
	s := &Service{rt: f}
	if _, err := s.SelectLocalFile(); err != nil {
		t.Fatalf("SelectLocalFile: %v", err)
	}
	var exts []string
	for _, filter := range f.gotFilters {
		for _, seg := range strings.Split(filter.Pattern, ";") {
			exts = append(exts, strings.TrimPrefix(seg, "*"))
		}
	}
	for _, name := range []string{"sdk.zip", "sdk.tar.gz", "sdk.tgz", "sdk.tar.xz", "sdk.7z"} {
		matched := false
		for _, ext := range exts {
			if strings.HasSuffix(name, ext) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("%q is extractable but no dialog filter %v matches it", name, exts)
		}
	}
}

func TestSelectLocalFileReturnsTheChosenPath(t *testing.T) {
	f := &dialogFake{path: "/tmp/node.tar.gz"}
	s := &Service{rt: f}
	got, err := s.SelectLocalFile()
	if err != nil || got != "/tmp/node.tar.gz" {
		t.Fatalf("SelectLocalFile = (%q, %v), want the dialog's path untouched", got, err)
	}
	if f.gotTitle == "" {
		t.Error("SelectLocalFile passed an empty dialog title")
	}
}

func TestSelectLocalFilePropagatesDialogError(t *testing.T) {
	want := errors.New("dialog cancelled")
	s := &Service{rt: &dialogFake{err: want}}
	if _, err := s.SelectLocalFile(); !errors.Is(err, want) {
		t.Fatalf("SelectLocalFile error = %v, want the dialog error propagated", err)
	}
}

func TestSelectLocalFileUninitializedCoded(t *testing.T) {
	s := &Service{}
	if _, err := s.SelectLocalFile(); err == nil || !strings.Contains(err.Error(), "[svc:app-not-initialized]") {
		t.Fatalf("SelectLocalFile with nil runtime = %v, want the app-not-initialized marker", err)
	}
}
