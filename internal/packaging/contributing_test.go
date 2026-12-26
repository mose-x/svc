package packaging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The READMEs document how to *use* SVC and how to *build* it. How to *ship* it
// -- the tag that triggers build.yml, what that workflow publishes, which tags
// stay out of releases/latest, how the tap picks the release up -- is maintainer
// runbook material. It lived in the READMEs until PR #224 moved it into
// CONTRIBUTING, and these tests pin both halves of that decision: the runbook is
// present in both languages here, and it does not creep back into the READMEs.
//
// The pair is also held to the same structural parity the READMEs are held to
// (see TestReadmeCliChaptersStayParallel in internal/cli), because a section
// that exists in only one language is a section half the readers cannot find.

// contributingDocs pairs each CONTRIBUTING file with the README that links to it
// and the sibling language it must link back to.
var contributingDocs = []struct {
	contributing string
	readme       string
	sibling      string
}{
	{contributing: "CONTRIBUTING.md", readme: "README.md", sibling: "CONTRIBUTING.ZH_CN.md"},
	{contributing: "CONTRIBUTING.ZH_CN.md", readme: "README.ZH_CN.md", sibling: "CONTRIBUTING.md"},
}

// docFile reads one repo-root markdown file with its line endings normalized to
// LF. .gitattributes forces LF for markdown, but a guard that depends on a
// checkout setting staying as it is fails on a machine nobody tested it on, and
// fails confusingly: the heading it reports as missing is visibly there and only
// the trailing \r differs.
func docFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(findRepoRoot(t), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// TestReleaseRunbookLivesInContributing asserts the facts a maintainer needs are
// documented somewhere. The tag commands are literal and therefore the same in
// both languages; the rest are filenames and identifiers, which no translation
// changes.
func TestReleaseRunbookLivesInContributing(t *testing.T) {
	for _, doc := range contributingDocs {
		text := docFile(t, doc.contributing)
		for _, want := range []string{
			"git tag -a v",
			"git push origin v",
			".github/workflows/build.yml",
			"sha256sums.txt",
			// The pre-release suffix rule, and the tap that consumes the release.
			"-rc",
			"mose-x/homebrew-tap",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the release runbook must mention %q -- with the section gone from the READMEs, this file is the only place it is written down", doc.contributing, want)
			}
		}
	}
}

// TestReleaseRunbookStaysOutOfTheReadmes is the other half: the deleted section
// must not come back. The banned strings are narrow on purpose -- the READMEs do
// talk about releases (the asset tables, releases/latest, the tap), what they
// must not carry is the act of cutting one.
func TestReleaseRunbookStaysOutOfTheReadmes(t *testing.T) {
	for _, doc := range contributingDocs {
		text := docFile(t, doc.readme)
		for _, banned := range []string{
			"git tag",
			"git push origin",
			"Release a New Version",
			"发布新版本",
		} {
			if strings.Contains(text, banned) {
				t.Errorf("%s: must not document %q -- cutting a release is maintainer runbook material and belongs in %s", doc.readme, banned, doc.contributing)
			}
		}
	}
}

// TestReadmesLinkToTheirContributingFile keeps the new file discoverable. GitHub
// surfaces a root CONTRIBUTING.md on its own, but a reader of the rendered
// README should not have to know that, and each CONTRIBUTING must reach both its
// own README and the other language.
func TestReadmesLinkToTheirContributingFile(t *testing.T) {
	for _, doc := range contributingDocs {
		if link := "](" + doc.contributing + ")"; !strings.Contains(docFile(t, doc.readme), link) {
			t.Errorf("%s: must link to %s with %s", doc.readme, doc.contributing, link)
		}
		contributing := docFile(t, doc.contributing)
		for _, link := range []string{"](" + doc.sibling + ")", "](" + doc.readme + ")"} {
			if !strings.Contains(contributing, link) {
				t.Errorf("%s: must contain the link %s", doc.contributing, link)
			}
		}
	}
}

// TestContributingFilesStayParallel compares the two files by shape rather than
// by wording, which is the only comparison that survives translation: same
// number of sections at each level, same number of copy-paste blocks, same
// number of tables.
func TestContributingFilesStayParallel(t *testing.T) {
	type shape struct {
		file         string
		h2           int
		h3           int
		fencedBlocks int
		tableRows    int
	}
	var shapes []shape
	for _, doc := range contributingDocs {
		var got shape
		got.file = doc.contributing
		fences := 0
		for _, line := range strings.Split(docFile(t, doc.contributing), "\n") {
			switch {
			case strings.HasPrefix(line, "## "):
				got.h2++
			case strings.HasPrefix(line, "### "):
				got.h3++
			case strings.HasPrefix(line, "```"):
				fences++
			case strings.HasPrefix(line, "|---"):
				got.tableRows++
			}
		}
		if fences%2 != 0 {
			t.Errorf("%s: %d fence lines is not a whole number of blocks", doc.contributing, fences)
		}
		got.fencedBlocks = fences / 2
		shapes = append(shapes, got)
	}
	for _, got := range shapes[1:] {
		if got.h2 != shapes[0].h2 || got.h3 != shapes[0].h3 ||
			got.fencedBlocks != shapes[0].fencedBlocks || got.tableRows != shapes[0].tableRows {
			t.Errorf("the CONTRIBUTING files have drifted apart: %+v vs %+v", shapes[0], got)
		}
	}
}
