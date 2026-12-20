package cli

import (
	"runtime"
	"strconv"
	"strings"
)

// Kind is what main should do with the command line.
//
// Splitting the decision out of main.go is what makes the compatibility red
// line testable. The GUI is a desktop entry point, not a terminal behaviour:
// bare `svc` prints help, and only a macOS bundle launch or the hidden --gui
// flag (what desktop shortcuts pass) opens the window. The four commands that
// predate the CLI keep behaving exactly as they did; all of it is assertions
// over a pure function instead of things a reviewer has to remember. Mapping each legacy spelling to its own Kind -- rather than to one
// "legacy" bucket that main switches over again -- keeps the argument-to-action
// table in exactly one place.
type Kind int

const (
	// KindGUI launches the Wails application. Reached only from a desktop
	// entry point: a macOS .app bundle launch with no arguments, or --gui.
	KindGUI Kind = iota
	// KindLegacyInit runs the one-time shim setup.
	KindLegacyInit
	// KindLegacyVersion prints the version line.
	KindLegacyVersion
	// KindCommand runs the cobra command tree.
	KindCommand
)

// String names the kind for logs and test failures.
func (k Kind) String() string {
	switch k {
	case KindGUI:
		return "gui"
	case KindLegacyInit:
		return "legacy-init"
	case KindLegacyVersion:
		return "legacy-version"
	case KindCommand:
		return "command"
	default:
		return "Kind(" + strconv.Itoa(int(k)) + ")"
	}
}

// legacyCommands maps the exact argument spellings main.go switched on before
// the CLI existed to what each one did. They stay on that code path byte for
// byte: `svc version` in particular is parsed by scripts, so its output is
// frozen.
//
// help, -h and --help are NOT in this table any more. They used to print a
// static four-line list, which was the right answer while the command tree was
// empty and became actively misleading the moment it was not: a help that does
// not mention `svc list` sends the user back to the README. cobra now owns
// them, and the two commands that genuinely stay legacy are named in the root
// command's long help so they remain discoverable. `svc version` could follow
// the same route once --verbose gives it something to do, but its output is
// frozen by scripts, so it waits.
var legacyCommands = map[string]Kind{
	"init":      KindLegacyInit,
	"setup":     KindLegacyInit,
	"version":   KindLegacyVersion,
	"-v":        KindLegacyVersion,
	"--version": KindLegacyVersion,
}

// Dispatch decides which shell handles argv, excluding the program name.
// argv0 is the program name as invoked: on macOS a launch from inside an
// .app bundle (Finder, Dock, `open -a`) is a desktop launch and opens the
// window even with no arguments; the same binary invoked from a terminal
// (e.g. through the ~/.local/bin/svc symlink) prints help instead.
//
// Only the first argument is consulted, which is what the original switch did.
// Global flags before a command (`svc --json list`) therefore land in the
// command tree, and an argument that names no legacy command is a CLI command
// -- including a misspelled one, which cobra reports as a usage error rather
// than silently opening a window.
func Dispatch(args []string, argv0 string) Kind {
	return dispatchFor(args, argv0, runtime.GOOS)
}

// dispatchFor is Dispatch with the OS injected, so every platform's decision
// is testable on any host.
func dispatchFor(args []string, argv0, goos string) Kind {
	if len(args) == 0 {
		if goos == "darwin" && IsMacBundlePath(argv0) {
			return KindGUI
		}
		// Bare `svc` in a terminal is a help request, exit 0. The root
		// command's RunE prints help when no flag was given.
		return KindCommand
	}
	// --gui is the desktop-entry carrier: hidden from help, passed by the
	// Linux .desktop Exec line and the Windows shortcuts. Exactly one
	// argument; combined with anything else it is an ordinary (hidden) flag.
	if len(args) == 1 && args[0] == "--gui" {
		return KindGUI
	}
	if kind, ok := legacyCommands[args[0]]; ok {
		return kind
	}
	return KindCommand
}

// IsMacBundlePath reports whether argv0 is a binary inside a macOS .app
// bundle — the shape LaunchServices execs for Finder/Dock/open -a launches.
func IsMacBundlePath(argv0 string) bool {
	return strings.Contains(argv0, ".app/Contents/MacOS/")
}

// AppBundleRoot returns the .app bundle directory containing exe, or "" when
// exe is not inside a bundle. Used to hand a terminal `svc --gui` over to
// LaunchServices so the window gets the registered app name and icon.
func AppBundleRoot(exe string) string {
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
		return exe[:i+len(".app")]
	}
	return ""
}
