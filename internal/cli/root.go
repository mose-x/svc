package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"svc/internal/appcore"
	"svc/internal/cli/clirt"
	"svc/internal/cli/i18n"
)

// UsageError marks a mistake in how the command was written -- a missing
// argument, an unknown flag, a refusal to confirm without --yes -- as opposed
// to a failure while doing what was asked. It is what makes cobra's own parse
// errors exit 2 instead of 1 without string-matching their messages.
type UsageError struct{ Err error }

func (e *UsageError) Error() string { return e.Err.Error() }

func (e *UsageError) Unwrap() error { return e.Err }

// errNoCommand is reported when the tree is entered with flags but no command.
// `svc` with no arguments at all never gets here: main routes that to the GUI.
var errNoCommand = errors.New("no command given; run 'svc --help' to list the commands")

// ExecuteInput is everything the command tree needs from the process. The
// streams are injected rather than reached for so the whole tree is testable
// with buffers, and OpenHome is injectable so a test can point the run at a
// temporary SVC home instead of the user's.
type ExecuteInput struct {
	// Args is argv without the program name.
	Args []string
	// Catalogs are the embedded frontend i18n catalogs keyed by language.
	// Only the root package can embed them.
	Catalogs map[string][]byte
	// AboutJSON is the embedded about.json the version info is parsed from.
	AboutJSON []byte
	// Stdin, Stdout and Stderr are the process streams. Stdout carries results
	// only; everything a human reads while waiting goes to Stderr.
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// OpenHome builds the SVC home view. Nil means appcore.OpenHome.
	OpenHome func(aboutJSON []byte) (*appcore.Home, error)
	// Env overrides the environment the run resolves against. Nil means
	// CollectEnvironment, which probes the real descriptors; tests set it so
	// the resolved mode does not depend on whether the test binary happens to
	// be attached to a terminal.
	Env *Environment
	// Spawn starts a detached background child. Nil means spawnDetached, which
	// is detach.Spawn with the child's stdio sent to the null device. Injectable
	// for the same reason OpenHome is: a test must be able to assert that a
	// command decided to spawn, with which arguments, without starting a process
	// that would outlive the test and touch a real cache.
	Spawn func(exe string, argv []string, logFile string) error
	// SettingsLang reads the language saved in settings.json for help text,
	// which cobra answers before any SVC home is opened. Nil means "no saved
	// language" (tests); main wires the real fixed-path reader. It must agree
	// with what OpenHome's SettingsManager loads -- both read the same file.
	SettingsLang func() string
	// Swap hands the running binary over to the platform swap script. Nil means
	// swapBinary, which calls the Updater's own ApplyUpdate / RollbackUpdate
	// with the relaunch left off.
	//
	// Injectable for the same reason Spawn is, and for a sharper one: the real
	// thing writes a script that waits for THIS process to exit and then
	// renames the binary it ran from, which under `go test` is the test
	// executable. A test that let it run would leave a background process
	// swapping the test binary out from under the suite that had just finished,
	// on a delay of up to a minute.
	Swap SwapFunc
	// NotifyStateChange, when set, is called once after the invocation
	// settles so a running GUI learns the shared state changed. Nil in tests
	// and in help-only callers that must not touch the real home.
	NotifyStateChange func()
	// Cwd overrides the working directory project lookups resolve against
	// (the .svc.toml discovery of `svc use` and the --project views). Empty
	// means os.Getwd. Tests set it so a case can stand inside a repository
	// without changing the process's own directory, which would break every
	// guard that reads the repository through a relative path.
	Cwd string
}

// Execute runs one CLI invocation and returns the process exit code. It never
// calls os.Exit itself, so a test can assert the code a command would have
// produced.
func Execute(in ExecuteInput) int {
	r := &runner{in: in}
	if len(r.in.Catalogs) == 0 {
		// A caller that forgot to wire cliCatalogs() has no way to speak to the
		// user; fail loudly rather than printing raw catalog keys.
		stderr := r.in.Stderr
		if stderr == nil {
			stderr = io.Discard
		}
		fmt.Fprintln(stderr, "svc: no i18n catalogs were supplied")
		return ExitError
	}
	r.applyDefaults()
	// The catalog is resolved before the tree is built: Short/Long/flag text
	// and the usage template are catalog-driven, and cobra answers --help
	// without running PersistentPreRunE. Precedence is the documented one:
	// --lang beats SVC_LANG beats settings.json.
	if err := r.resolveEarlyCatalog(); err != nil {
		fmt.Fprintf(r.in.Stderr, "svc: %v\n", err)
		return ExitError
	}
	defer r.shutdown()

	r.root = r.newRootCommand()
	r.usageTarget = r.root
	r.root.SetArgs(in.Args)
	code := r.finish(r.root.Execute())
	if r.in.NotifyStateChange != nil {
		r.in.NotifyStateChange()
	}
	return code
}

// resolveEarlyCatalog picks the language and builds the catalog before the
// command tree exists. resolveOptions repeats the resolution with the home's
// settings after OpenHome; in production both read the same settings.json, so
// the two agree and help text matches result text.
func (r *runner) resolveEarlyCatalog() error {
	envLang := os.Getenv(EnvLang)
	if r.in.Env != nil {
		envLang = r.in.Env.EnvLang
	}
	settingsLang := ""
	if r.in.SettingsLang != nil {
		settingsLang = r.in.SettingsLang()
	}
	lang := i18n.ResolveLang(scanLangFlag(r.in.Args), envLang, settingsLang)
	catalog, err := i18n.New(r.in.Catalogs, lang)
	if err != nil {
		return err
	}
	r.catalog = catalog
	return nil
}

// scanLangFlag finds --lang's value in raw argv, before cobra parses it. Help
// needs the language that early; everything after -- is positional and does
// not count.
func scanLangFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return ""
		}
		if a == "--lang" && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(a, "--lang=") {
			return strings.TrimPrefix(a, "--lang=")
		}
	}
	return ""
}

// cwd is the directory project lookups resolve against: the ExecuteInput
// override when a caller supplied one, the process working directory
// otherwise. An unreadable working directory yields "", which every project
// lookup treats as "no project".
func (r *runner) cwd() string {
	if r.in.Cwd != "" {
		return r.in.Cwd
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return dir
}

// T renders a catalog key while the command tree is being built (Short, Long,
// flag descriptions). A runner constructed without a catalog -- structural
// tests that call newRootCommand directly -- gets the key back, not a panic.
func (r *runner) T(key string, params map[string]string) string {
	if r.catalog == nil {
		return key
	}
	return r.catalog.T(key, params)
}

// runner carries the resolved state of one invocation. Fields are filled in
// order -- flags, then options, then the home, then the service graph -- and
// each stage is reachable on its own so it can be tested on its own.
type runner struct {
	in    ExecuteInput
	flags globalFlags

	opts        Options
	spawn       func(exe string, argv []string, logFile string) error
	swap        SwapFunc
	catalog     *i18n.Catalog
	printer     *Printer
	home        *appcore.Home
	core        *appcore.Core
	runtime     *clirt.Runtime
	progress    *ProgressRenderer
	scan        *ScanRenderer
	prompt      *Prompt
	stopSignals context.CancelFunc

	// root is the command tree, kept so a usage failure can print the usage of
	// the command that was actually being parsed.
	root *cobra.Command
	// usageTarget is that command; it defaults to root.
	usageTarget *cobra.Command
}

// globalFlags mirrors the persistent flags on the root command.
type globalFlags struct {
	json        bool
	quiet       bool
	noColor     bool
	yes         bool
	noWait      bool
	lang        string
	installPath string
}

func (r *runner) applyDefaults() {
	if r.in.OpenHome == nil {
		r.in.OpenHome = appcore.OpenHome
	}
	r.spawn = r.in.Spawn
	if r.spawn == nil {
		r.spawn = spawnDetached
	}
	r.swap = r.in.Swap
	if r.swap == nil {
		r.swap = performSwap
	}
	if r.in.Stdout == nil {
		r.in.Stdout = io.Discard
	}
	if r.in.Stderr == nil {
		r.in.Stderr = io.Discard
	}
	if r.in.Stdin == nil {
		r.in.Stdin = strings.NewReader("")
	}
}

// newRootCommand builds the command tree. Subcommands are attached by the
// packages that implement them; the root only owns the global flags and the
// option resolution every command shares.
//
// SilenceErrors and SilenceUsage are both set because this file renders errors
// itself: the message goes through the catalog, the exit code comes from the
// error's own type, and the usage text is printed to stderr only for a usage
// failure. Leaving SilenceUsage off would send cobra's usage dump to stdout --
// it writes to OutOrStderr, which is the writer set for help -- and a
// half-written result stream is exactly what the output contract forbids.
func (r *runner) newRootCommand() *cobra.Command {
	// Declared before its own literal because PersistentPreRunE has to compare
	// the command it was given against the root, and a closure cannot refer to
	// a variable that is still being initialised.
	var root *cobra.Command
	root = &cobra.Command{
		Use:           "svc",
		Short:         r.T("cli.root.root.short", nil),
		Long:          r.T("cli.root.root.long", nil),
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if cmd == root {
				// Flags but no command: RunE reports the usage error, and
				// there is nothing to resolve options for yet.
				return nil
			}
			if cmd.Name() == "help" && cmd.Parent() == root {
				// The help command answers questions about the tree, not
				// about the installation: it must work with a broken or
				// absent SVC home, exactly like the --help flag.
				return nil
			}
			return r.resolveOptions()
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			// Bare `svc` is a help request (exit 0). Flags but no command
			// (`svc --json`) is still a usage error: a script that set output
			// options meant to run something.
			if cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			return &UsageError{errNoCommand}
		},
	}
	// Help goes to stdout -- it is the result the user asked for -- while
	// errors and usage go to stderr.
	root.SetOut(r.in.Stdout)
	root.SetErr(r.in.Stderr)
	root.SetIn(r.in.Stdin)
	// Localized tree surface: usage labels, the "(default ...)" flag suffix,
	// and the help/completion commands cobra would otherwise ship in English.
	root.SetUsageTemplate(r.usageTemplate())
	cobra.AddTemplateFunc("flagUsages", func(fl *pflag.FlagSet) string {
		return r.localizeFlagDefaults(fl.FlagUsages())
	})
	root.SetHelpCommand(r.newHelpCommand(root))
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(r.newCompletionCommand(root))
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		r.usageTarget = cmd
		return &UsageError{err}
	})
	// Replaces cobra's legacyArgs. Setting Args at all stops Find from
	// producing its own untyped "unknown command" error, so the failure is
	// validated inside execute() instead -- where it can carry UsageError, exit
	// 2, and do so before PersistentPreRunE opens the SVC home.
	root.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		return &UsageError{fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())}
	}

	flags := root.PersistentFlags()
	flags.BoolVar(&r.flags.json, "json", false, r.T("cli.flag.json", nil))
	flags.BoolVarP(&r.flags.quiet, "quiet", "q", false, r.T("cli.flag.quiet", nil))
	flags.BoolVar(&r.flags.noColor, "no-color", false, r.T("cli.flag.no-color", nil))
	flags.BoolVarP(&r.flags.yes, "yes", "y", false, r.T("cli.flag.yes", nil))
	flags.BoolVar(&r.flags.noWait, "no-wait", false, r.T("cli.flag.no-wait", nil))
	flags.StringVar(&r.flags.lang, "lang", "", r.T("cli.flag.lang", nil))
	flags.StringVar(&r.flags.installPath, "install-path", "", r.T("cli.flag.install-path", nil))
	// --gui is the desktop-entry carrier (Linux .desktop Exec, Windows
	// shortcuts). Dispatch intercepts a lone --gui before cobra sees it; the
	// flag is registered hidden so `svc --gui <command>` parses instead of
	// erroring, and help never teaches it.
	flags.Bool("gui", false, "launch the graphical application (used by desktop entries)")
	_ = flags.MarkHidden("gui")

	r.addCommands(root)
	return root
}

// resolveOptions reads the saved language, collects the environment and turns
// both plus the flags into the run configuration. It runs in
// PersistentPreRunE, not at construction time, so a parse failure never opens
// the SVC home or initialises the logger.
func (r *runner) resolveOptions() error {
	home, err := r.in.OpenHome(r.in.AboutJSON)
	if err != nil {
		return err
	}

	// settings.json lives at the fixed home location regardless of any install
	// path, so its language is read before the override is applied.
	settings := home.Settings.Get()
	env := r.in.Env
	if env == nil {
		collected := CollectEnvironment(settings.Language)
		env = &collected
	} else if env.SettingsLang == "" {
		env.SettingsLang = settings.Language
	}
	r.opts = Resolve(Inputs{
		JSON:        r.flags.json,
		Quiet:       r.flags.quiet,
		NoColor:     r.flags.noColor,
		Yes:         r.flags.yes,
		NoWait:      r.flags.noWait,
		Lang:        r.flags.lang,
		InstallPath: r.flags.installPath,
		Environment: *env,
	})
	// Bootstrap prefers this over the saved InstallPath, so --install-path
	// works for a user who has a custom path configured in the GUI.
	home.InstallPathOverride = r.opts.InstallPath

	catalog, err := r.opts.Catalog(r.in.Catalogs)
	if err != nil {
		return err
	}
	r.home = home
	r.catalog = catalog
	r.printer = NewPrinter(r.opts, catalog, r.in.Stdout, r.in.Stderr)
	r.prompt = NewPrompt(r.in.Stdin, r.in.Stderr)
	return nil
}

// bootstrap assembles the service graph every command shares, through the same
// appcore.Bootstrap the GUI calls. Level decides how much side effect the
// command is allowed to have: read-only commands pass LevelRead and never touch
// the shell rc or the registry PATH.
//
// The context is the signal context, so the first Ctrl-C cancels the running
// operation and the services unwind instead of leaving a half-written version
// directory behind.
func (r *runner) bootstrap(level appcore.Level) (*appcore.Core, error) {
	if r.core != nil {
		return r.core, nil
	}
	if r.home == nil {
		if err := r.resolveOptions(); err != nil {
			return nil, err
		}
	}

	ctx, stop := clirt.SignalContext(context.Background())
	r.stopSignals = stop
	// The renderers are built before the runtime that routes to them, so the
	// first event a service emits already has somewhere to go.
	r.progress = NewProgressRenderer(r.opts, r.catalog, r.in.Stderr)
	r.scan = NewScanRenderer(r.opts, r.catalog, r.in.Stderr)
	// The Printer settles the line the renderers leave open before it writes a
	// result. Both Close methods are idempotent and nil-safe, and settleProgress
	// reads the fields at call time, so the wiring does not depend on the order
	// of the assignments above it.
	r.printer.SetProgressSettler(r.settleProgress)
	r.runtime = clirt.New(ctx, r.eventSink())

	core, err := r.home.Bootstrap(ctx, r.runtime, level)
	if err != nil {
		stop()
		r.stopSignals = nil
		r.runtime = nil
		return nil, err
	}
	r.core = core
	return core, nil
}

// eventSink routes service events to this run's renderers.
//
// install:progress and update:progress share the ProgressRenderer: the two
// events carry different structs and use different catalog keys for the same
// stage tokens, but the three output modes, the tty redraw and the plain-mode
// decimation are the same rules, and Render / RenderUpdate are the two entry
// points into them. A renderer that has not been built yet leaves the handler
// nil, which RouteEvent drops quietly rather than panicking inside a service
// callback.
//
// The handlers are collected per event rather than once when the sink is
// built. Capturing them early is how a renderer that does not exist yet gets
// frozen into the closure as nil, and the result is silence that looks exactly
// like a service that emitted nothing: `svc list` would scan fourteen SDKs
// without saying so. Reading the fields at call time makes the ordering of
// bootstrap's assignments unable to break the wiring again.
func (r *runner) eventSink() clirt.EventSink {
	return func(eventName string, payload any) {
		handlers := EventHandlers{}
		if r.progress != nil {
			handlers.InstallProgress = r.progress.Render
			handlers.UpdateProgress = r.progress.RenderUpdate
		}
		if r.scan != nil {
			handlers.ScanProgress = r.scan.Render
		}
		RouteEvent(handlers, eventName, payload)
	}
}

// settleProgress gives the tty progress line its newline, if it still needs
// one. It is the single place the two renderers are closed early: the Printer
// calls it before every result write, and finish calls it before an error is
// reported, because the error text goes to the same stream and would otherwise
// land on the same line as the last frame.
//
// Both Close methods are no-ops once the line is clean and no-ops at all outside
// tty mode, so calling this more than once -- and calling it again from
// shutdown -- is harmless.
func (r *runner) settleProgress() {
	r.scan.Close()
	r.progress.Close()
}

// shutdown releases what the run opened, in the order that matters: the
// progress line gets its newline before the signal handlers are released, so a
// Ctrl-C arriving during teardown cannot leave the terminal mid-line.
func (r *runner) shutdown() {
	if r.scan != nil {
		r.scan.Close()
	}
	if r.progress != nil {
		r.progress.Close()
	}
	if r.stopSignals != nil {
		r.stopSignals()
		r.stopSignals = nil
	}
}

// finish turns the outcome of the run into an exit code, reporting the error
// first so the code and the message can never disagree.
func (r *runner) finish(err error) int {
	if err != nil {
		r.settleProgress()
		r.reportError(err)
	}
	if r.runtime != nil && r.runtime.QuitRequested() {
		// The updater launched the platform swap script, which replaces the
		// running binary. Leaving now is the success case, not a failure.
		return ExitOK
	}
	return ExitCodeForError(err)
}

// reportError writes the failure to stderr, translated when a catalog was
// resolved, and follows it with the usage of the command that was being parsed
// when -- and only when -- the failure was a usage one. A failure that happens
// before resolution (an unknown flag, an unopenable SVC home) has no catalog
// yet and is printed as-is.
func (r *runner) reportError(err error) {
	text := err.Error()
	if r.catalog != nil {
		text = translateWrapped(r.catalog, err)
		var usage *UsageError
		if errors.As(err, &usage) {
			text = r.translateUsageError(usage.Err)
		}
	}
	fmt.Fprintf(r.in.Stderr, "svc: %s\n", text)

	var usage *UsageError
	if errors.As(err, &usage) {
		target := r.usageTarget
		if target == nil {
			target = r.root
		}
		if target != nil {
			fmt.Fprint(r.in.Stderr, target.UsageString())
		}
	}
}

// translateWrapped renders the apperr marker inside err and keeps any prose the
// caller wrapped around it.
//
// The catalog's own RenderErrorText is anchored on purpose: it is the exact Go
// counterpart of errMsg() in frontend/src/utils/error.ts, and the Wails bus only
// ever carries a bare marker. A Go error chain wraps, so an anchored match here
// would hand the user the raw "[svc:...]{...}" text while ExitCodeForError --
// which walks the same tree -- still reported the right code. Walking first and
// replacing the marker in place keeps the two consistent and keeps the caller's
// context, which is the whole reason the wrap was added.
func translateWrapped(catalog *i18n.Catalog, err error) string {
	raw := err.Error()
	marker, ok := firstMarker(err)
	if !ok {
		return raw
	}
	return strings.Replace(raw, marker, catalog.RenderErrorText(marker), 1)
}
