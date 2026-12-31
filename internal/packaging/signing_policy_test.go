package packaging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SignPath Foundation's terms require the project's home page and release
// pages to carry a "Code signing policy" section naming the signature line,
// the team roles and a privacy policy. The section is therefore a release
// prerequisite, not prose: these guards fail the build if either language
// loses it, if the pipeline stops gating on the organisation variable, or if
// the artifact configuration stops describing the two Windows binaries.

func readRoot(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(findRepoRoot(t), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

func TestReadmesCarryTheCodeSigningPolicy(t *testing.T) {
	for _, doc := range []struct {
		file    string
		heading string
		privacy string
	}{
		{file: "README.md", heading: "## Code signing policy", privacy: "This program will not transfer any information to other networked systems unless specifically requested by the user"},
		{file: "README.ZH_CN.md", heading: "## 代码签名政策", privacy: "除非用户或安装、运行本程序的人明确要求，本程序不会向任何其他联网系统传输任何信息"},
	} {
		t.Run(doc.file, func(t *testing.T) {
			s := readRoot(t, doc.file)
			for _, want := range []string{
				doc.heading,
				"https://about.signpath.io",
				"https://signpath.org",
				"SignPath Foundation",
				doc.privacy,
				"Approvers",
			} {
				if !strings.Contains(s, want) {
					t.Errorf("%s lost %q from the code signing policy section", doc.file, want)
				}
			}
		})
	}
	// The English term is what the SignPath terms ask for; the Chinese heading
	// must still carry it so a reviewer searching the page finds it.
	if !strings.Contains(readRoot(t, "README.ZH_CN.md"), "Code signing policy") {
		t.Error("the Chinese README's heading must still carry the literal term \"Code signing policy\"")
	}
}

func TestContributingDocumentsTheSignPathRunbook(t *testing.T) {
	for _, doc := range []struct{ file, heading string }{
		{file: "CONTRIBUTING.md", heading: "### Windows Code Signing (SignPath)"},
		{file: "CONTRIBUTING.ZH_CN.md", heading: "### Windows 代码签名（SignPath）"},
	} {
		s := readRoot(t, doc.file)
		if !strings.Contains(s, doc.heading) {
			t.Errorf("%s has no SignPath runbook section", doc.file)
			continue
		}
		for _, want := range []string{"SIGNPATH_API_TOKEN", "SIGNPATH_ORGANIZATION_ID", "artifact-configuration.xml"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s runbook lost %q", doc.file, want)
			}
		}
	}
}

func TestReleasePipelineSignsWindowsAssetsBehindTheGate(t *testing.T) {
	wf := readRoot(t, filepath.Join(".github", "workflows", "build.yml"))
	for _, want := range []string{
		"signpath/github-action-submit-signing-request@v3",
		"vars.SIGNPATH_ORGANIZATION_ID != ''",
		"secrets.SIGNPATH_API_TOKEN",
		"signing-policy-slug",
		"wait-for-completion-timeout-in-seconds: 3600",
		"Get-AuthenticodeSignature",
		"signpath-unsigned.zip",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("build.yml lost %q from the SignPath pipeline", want)
		}
	}
	// The gate must be on every signing step, or an unconfigured fork fails on
	// a secret it does not have.
	signingSteps := strings.Count(wf, "SignPath")
	gates := strings.Count(wf, "vars.SIGNPATH_ORGANIZATION_ID != ''")
	if gates < 4 {
		t.Errorf("build.yml gates SignPath on the organisation variable %d times, want at least the 4 signing steps", gates)
	}
	if signingSteps == 0 {
		t.Error("build.yml no longer mentions SignPath at all")
	}
}

func TestArtifactConfigurationDescribesBothWindowsBinaries(t *testing.T) {
	xml := readRoot(t, filepath.Join(".signpath", "artifact-configuration.xml"))
	for _, want := range []string{
		`xmlns="http://signpath.io/artifact-configuration/v1"`,
		`<zip-file path="signpath-unsigned.zip">`,
		`<directory path="app">`,
		`<directory path="installer">`,
		"<authenticode-sign/>",
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("artifact configuration lost %q", want)
		}
	}
	if n := strings.Count(xml, "<authenticode-sign/>"); n != 2 {
		t.Errorf("artifact configuration signs %d file sets, want exactly the app exe and the installer", n)
	}
}
