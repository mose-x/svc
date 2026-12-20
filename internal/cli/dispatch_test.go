package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestDispatch(t *testing.T) {
	const bundle = "/Applications/svc.app/Contents/MacOS/svc"
	cases := []struct {
		name  string
		args  []string
		argv0 string
		goos  string
		want  Kind
	}{
		// The GUI is a desktop entry point. A macOS bundle launch (Finder,
		// Dock, open -a) with no arguments opens the window; the same binary
		// from a terminal prints help. Other OSes have no bundle shape.
		{"mac bundle launch opens the GUI", nil, bundle, "darwin", KindGUI},
		{"mac terminal launch prints help", nil, "/Users/x/.local/bin/svc", "darwin", KindCommand},
		{"empty slice behaves like nil", []string{}, "/usr/bin/svc", "linux", KindCommand},
		{"windows bare svc prints help", nil, `C:\Program Files\SVC\svc.exe`, "windows", KindCommand},
		{"linux bare svc prints help", nil, "/usr/bin/svc", "linux", KindCommand},

		// --gui is the desktop-entry carrier on every OS.
		{"--gui opens the GUI on windows", []string{"--gui"}, "svc.exe", "windows", KindGUI},
		{"--gui opens the GUI on linux", []string{"--gui"}, "/usr/bin/svc", "linux", KindGUI},
		{"--gui opens the GUI on mac", []string{"--gui"}, "/Users/x/.local/bin/svc", "darwin", KindGUI},
		{"--gui with a command is an ordinary flag", []string{"--gui", "list"}, "/usr/bin/svc", "linux", KindCommand},

		{"init stays on the legacy path", []string{"init"}, "svc", "linux", KindLegacyInit},
		{"setup is an alias of init", []string{"setup"}, "svc", "linux", KindLegacyInit},
		{"init with extra arguments is still init", []string{"init", "--force"}, "svc", "linux", KindLegacyInit},

		{"version", []string{"version"}, "svc", "linux", KindLegacyVersion},
		{"-v", []string{"-v"}, "svc", "linux", KindLegacyVersion},
		{"--version", []string{"--version"}, "svc", "linux", KindLegacyVersion},
		{"version with a flag", []string{"version", "--verbose"}, "svc", "linux", KindLegacyVersion},

		// Everything else belongs to the command tree, including the three help
		// spellings (cobra owns them now that the tree has commands to list), a
		// global flag in first position, and a misspelling: opening a window
		// because someone typo'd `instal` is the failure this table prevents.
		{"help", []string{"help"}, "svc", "linux", KindCommand},
		{"-h", []string{"-h"}, "svc", "linux", KindCommand},
		{"--help", []string{"--help"}, "svc", "linux", KindCommand},
		{"help for one command", []string{"help", "list"}, "svc", "linux", KindCommand},
		{"list", []string{"list"}, "svc", "linux", KindCommand},
		{"install with arguments", []string{"install", "nodejs", "20.11.0"}, "svc", "linux", KindCommand},
		{"a global flag first", []string{"--json", "list"}, "svc", "linux", KindCommand},
		{"a misspelled command", []string{"instal"}, "svc", "linux", KindCommand},
		{"the hidden refresh carrier", []string{"__refresh", "go"}, "svc", "linux", KindCommand},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := dispatchFor(c.args, c.argv0, c.goos); got != c.want {
				t.Errorf("dispatchFor(%q, %q, %q) = %v, want %v", c.args, c.argv0, c.goos, got, c.want)
			}
		})
	}
}

func TestMacBundleHelpers(t *testing.T) {
	bundle := "/Applications/svc.app/Contents/MacOS/svc"
	if !IsMacBundlePath(bundle) {
		t.Errorf("IsMacBundlePath(%q) = false", bundle)
	}
	for _, plain := range []string{"/usr/bin/svc", "/Users/x/.local/bin/svc", `C:\Program Files\SVC\svc.exe`, ""} {
		if IsMacBundlePath(plain) {
			t.Errorf("IsMacBundlePath(%q) = true, want false", plain)
		}
	}
	if got := AppBundleRoot(bundle); got != "/Applications/svc.app" {
		t.Errorf("AppBundleRoot = %q, want /Applications/svc.app", got)
	}
	if got := AppBundleRoot("/usr/bin/svc"); got != "" {
		t.Errorf("AppBundleRoot(non-bundle) = %q, want empty", got)
	}
}

func TestKindString(t *testing.T) {
	want := map[Kind]string{
		KindGUI:           "gui",
		KindLegacyInit:    "legacy-init",
		KindLegacyVersion: "legacy-version",
		KindCommand:       "command",
		Kind(42):          "Kind(42)",
	}
	for kind, name := range want {
		if got := kind.String(); got != name {
			t.Errorf("Kind(%d).String() = %q, want %q", int(kind), got, name)
		}
	}
}

// TestLegacyCommandsMatchMain pins the legacy spelling list to the exact set
// main.go still switches on. Adding a spelling here routes an argument away
// from the command tree; removing one sends a long-standing invocation to
// cobra, where it becomes "unknown command" -- which for `svc version`, whose
// output scripts parse, is a breaking change disguised as a cleanup.
func TestLegacyCommandsMatchMain(t *testing.T) {
	// Byte order, which puts both dash-dash spellings ahead of the short ones.
	want := []string{"--version", "-v", "init", "setup", "version"}
	got := make([]string, 0, len(legacyCommands))
	for name := range legacyCommands {
		got = append(got, name)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("legacyCommands = %v, want exactly %v", got, want)
	}
}

// TestNoCommandNameCollidesWithAnSdkBinary is the other half of §4.6: a new
// subcommand must not share a name with a command an SDK installs, or a user
// reading `svc --help` cannot tell whether `svc go` means the SDK or a
// subcommand. The shim itself dispatches on argv[0], so this is about clarity
// rather than a functional clash -- which is exactly why it needs a test
// instead of a reviewer's memory.
func TestNoCommandNameCollidesWithAnSdkBinary(t *testing.T) {
	sdkBinaries := []string{
		"node", "npm", "npx", "yarn", "pnpm", "go", "gofmt", "cargo", "rustc", "rustup",
		"java", "javac", "mvn", "gradle", "python", "python3", "pip", "pip3", "php",
		"composer", "dotnet", "flutter", "dart", "perl", "cpan", "adb", "sdkmanager",
	}

	r := &runner{in: ExecuteInput{Catalogs: shippedCatalogs(t)}}
	r.applyDefaults()
	root := r.newRootCommand()
	// cobra adds its own help and completion commands during Execute, not at
	// construction time, so ask for them explicitly before enumerating.
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd("completion")

	for _, command := range root.Commands() {
		names := append([]string{command.Name()}, command.Aliases...)
		for _, name := range names {
			if slices.Contains(sdkBinaries, name) {
				t.Errorf("the %q command shadows an SDK binary of the same name", name)
			}
			if _, isLegacy := legacyCommands[name]; isLegacy {
				t.Errorf("the %q command shadows a legacy spelling that must keep its original behaviour", name)
			}
		}
	}

	// An empty tree would pass forever, so assert the enumeration really saw
	// something. Every command a later phase adds is then covered by the loop
	// above without touching this test again.
	names := make([]string, 0, len(root.Commands()))
	for _, command := range root.Commands() {
		names = append(names, command.Name())
	}
	slices.Sort(names)
	// `help` only appears once the root has a real subcommand (cobra's
	// InitDefaultHelpCmd returns early otherwise), so requiring it also pins
	// that the tree is not empty.
	for _, want := range []string{"completion", "help", "list", "status", "storage"} {
		if !slices.Contains(names, want) {
			t.Errorf("the root command exposes [%s]; %q is missing", strings.Join(names, " "), want)
		}
	}
	// The read-only command set P3 ships. A command added without appearing
	// here is not an error -- the loop above already checked its name -- but a
	// command REMOVED silently shrinks the surface this guard proves non-empty.
	if len(names) < 13 {
		t.Errorf("the root command exposes only %d commands: [%s]", len(names), strings.Join(names, " "))
	}
}
