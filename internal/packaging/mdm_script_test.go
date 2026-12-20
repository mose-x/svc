package packaging

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The MDM variant of the first-launch script must do everything under sudo
// (MDM-deployed apps are root-owned) and install the system-wide CLI link;
// the standard script must stay root-free (~/.local/bin is app-managed).
func TestMdmScriptIsTheSudoVariant(t *testing.T) {
	root := findRepoRoot(t)
	mdm, err := os.ReadFile(filepath.Join(root, "scripts", "run-first-installed-local-mac-mdm.sh"))
	if err != nil {
		t.Fatalf("MDM script missing: %v", err)
	}
	for _, want := range []string{
		`sudo xattr -cr "$APP"`,
		`sudo codesign --force --sign - "$APP/Contents/MacOS/svc"`,
		`sudo ln -sf "$APP/Contents/MacOS/svc" /usr/local/bin/svc`,
		"docs/mdm-install.md",
	} {
		if !strings.Contains(string(mdm), want) {
			t.Errorf("MDM script missing %q", want)
		}
	}
	std, err := os.ReadFile(filepath.Join(root, "scripts", "run-first-installed-local-mac.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?m)^\s*sudo `).Match(std) {
		t.Error("the standard script gained a sudo invocation; it must stay root-free (MDM users get the -mdm variant)")
	}
	if !strings.Contains(string(std), "run-first-installed-local-mac-mdm.sh") {
		t.Error("the standard script no longer points MDM users at the -mdm variant")
	}
}

func TestMdmDocCoversTheStrictCase(t *testing.T) {
	root := findRepoRoot(t)
	doc, err := os.ReadFile(filepath.Join(root, "docs", "mdm-install.md"))
	if err != nil {
		t.Fatalf("docs/mdm-install.md missing: %v", err)
	}
	for _, want := range []string{"-423", "Developer ID", "com.wails.svc", "~/.local/bin/svc", "/usr/local/bin/svc", "build-macos-local.sh"} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("mdm-install.md missing %q", want)
		}
	}
}
