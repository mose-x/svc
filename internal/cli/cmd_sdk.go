package cli

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"svc/internal/appcore"
	"svc/internal/apperr"
	"svc/internal/project"
	"svc/internal/sdk"
)

// placeholderNone is what a table cell shows when there is nothing to show. A
// dash rather than an empty string: an empty cell in a sparse column reads as
// a rendering bug, and it makes the columns visually line up.
const placeholderNone = "-"

// newListCommand builds `svc list`.
//
// The result is []sdk.SdkStatus verbatim -- the exact value GetAllSdkStatus
// returns to the GUI -- so there is no second schema to keep in sync. That is
// also why the table has no conflict column: conflicts come from a second
// call, and folding them in would mean either inventing a CLI-only envelope or
// making --json and the table disagree about what the command reports.
// `svc conflicts <sdk>` and `svc status <sdk>` are where conflicts live.
func (r *runner) newListCommand() *cobra.Command {
	var projectMode bool
	command := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   r.T("cli.sdk.list.short", nil),
		Long:    r.T("cli.sdk.list.long", nil),
		Args:    r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			if projectMode {
				return r.reportProjectView(core)
			}
			statuses := core.Installer.GetAllSdkStatus()
			if err := r.printer.JSON(statuses); err != nil {
				return err
			}
			r.printStatusTable(statuses)
			r.noteProjectContext(core)
			return nil
		},
	}
	r.addProjectFlag(command, &projectMode)
	return command
}

// reportProjectView prints the --project answer of a read command: the view of
// the project governing the working directory, as JSON in JSON mode and as the
// project table otherwise.
func (r *runner) reportProjectView(core *appcore.Core) error {
	view, err := r.projectViewForCWD(core)
	if err != nil {
		return err
	}
	if err := r.printer.JSON(view); err != nil {
		return err
	}
	r.printProjectView(view)
	return nil
}

// printStatusTable renders the shared SDK/status table used by `list` and by
// `current` with no argument.
func (r *runner) printStatusTable(statuses []sdk.SdkStatus) {
	table := Table{
		Columns: []Column{
			{Header: r.printer.T("path.sdkColumn", nil)},
			{Header: r.printer.T("detail.currentVersion", nil)},
			{Header: r.printer.T("detail.installed", nil), Right: true},
			{Header: r.printer.T("cli.columnPath", nil)},
		},
	}
	for _, status := range statuses {
		current := status.CurrentVersion
		if !status.Configured || current == "" {
			current = placeholderNone
		}
		table.Rows = append(table.Rows, []string{
			status.DisplayName,
			current,
			strconv.Itoa(len(status.InstalledVersions)),
			r.pathState(status),
		})
		// A dangling active version is the one state a reader must not miss:
		// every shim for that SDK is currently broken.
		if status.NeedsSwitch {
			table.RowTones = append(table.RowTones, ToneError)
			continue
		}
		table.RowTones = append(table.RowTones, TonePlain)
	}
	r.printer.Table(table)

	// The two conditions the GUI raises a banner for. They go to stderr as
	// notes, so a piped table stays clean and a script never has to filter
	// prose out of its result.
	for _, status := range statuses {
		if status.NeedsSwitch {
			r.printer.Note("%s: %s", status.DisplayName, r.printer.T("detail.needsSwitch", nil))
		}
		if status.ExternalManager != "" {
			r.printer.Note("%s: %s", status.DisplayName,
				r.printer.T("detail.externalManagerHint", map[string]string{"manager": ExternalManagerLabel(status.ExternalManager)}))
		}
	}
}

// pathState names how a copy of the SDK relates to PATH, using the GUI's own
// four words. The precedence matches the home page's chip label, with
// system-managed and externally-managed checked first because both are reasons
// svc will refuse to import the copy -- the more specific answer is the useful
// one.
func (r *runner) pathState(status sdk.SdkStatus) string {
	switch {
	case status.Configured:
		return r.printer.T("app.configured", nil)
	case status.SystemProtected:
		return r.printer.T("app.systemManaged", nil)
	case status.ExternalManager != "":
		return r.printer.T("app.externalManager", map[string]string{"manager": ExternalManagerLabel(status.ExternalManager)})
	case status.PathConfigured:
		return r.printer.T("app.inPathOnly", nil)
	default:
		return r.printer.T("app.notConfigured", nil)
	}
}

// StatusResult is what `svc status` reports.
//
// This one is a composite, and deliberately so: the GUI's detail panel makes
// three separate binding calls (GetSdkStatus, CheckSystemConflicts,
// DetectPathVersion) and assembles them in React. A CLI command answers once,
// so the assembly has to happen here. Each field is still the service value
// verbatim; only the envelope is new.
type StatusResult struct {
	// Status is GetSdkStatus, the same object the GUI renders.
	Status *sdk.SdkStatus `json:"status"`
	// Conflicts is CheckSystemConflicts. Always an array, never null, so a
	// consumer can take its length without a nil check.
	Conflicts []string `json:"conflicts"`
	// PathVersion is DetectPathVersion: what the copy on PATH reports itself
	// as, which is empty when there is no copy or it does not answer.
	PathVersion string `json:"pathVersion"`
	// InstallDir is GetInstallDir.
	InstallDir string `json:"installDir"`
}

func (r *runner) newStatusCommand() *cobra.Command {
	var projectMode bool
	command := &cobra.Command{
		Use:               "status <sdk>",
		Short:             r.T("cli.sdk.status.short", nil),
		Long:              r.T("cli.sdk.status.long", nil),
		Args:              r.exactArgs(1),
		ValidArgsFunction: r.sdkCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			kind, err := r.resolveSdk(core, args[0])
			if err != nil {
				return err
			}
			if projectMode {
				return r.reportProjectResolution(core, kind)
			}
			status, err := core.Installer.GetSdkStatus(string(kind))
			if err != nil {
				return err
			}
			conflicts, err := core.Installer.CheckSystemConflicts(string(kind))
			if err != nil {
				return err
			}
			result := StatusResult{
				Status:      status,
				Conflicts:   emptyIfNil(conflicts),
				PathVersion: core.Installer.DetectPathVersion(string(kind)),
				InstallDir:  core.Installer.GetInstallDir(string(kind)),
			}
			if err := r.printer.JSON(result); err != nil {
				return err
			}
			r.printStatus(result)
			r.noteProjectContext(core)
			return nil
		},
	}
	r.addProjectFlag(command, &projectMode)
	return command
}

// reportProjectResolution is `svc status <sdk> --project`: one SDK's project
// resolution -- the pin, the global version, which one wins and whether it is
// on disk -- as the JSON document and as a KeyValue block.
func (r *runner) reportProjectResolution(core *appcore.Core, kind sdk.SdkType) error {
	view, err := r.projectViewForCWD(core)
	if err != nil {
		return err
	}
	res, ok := resolutionFor(view, string(kind))
	if !ok {
		return apperr.New(apperr.UnknownSdkType, map[string]string{"sdk": string(kind)})
	}
	if err := r.printer.JSON(res); err != nil {
		return err
	}
	r.printProjectResolution(res)
	return nil
}

// printProjectResolution renders one Resolution as a KeyValue block.
func (r *runner) printProjectResolution(res project.Resolution) {
	pairs := []Pair{
		{Key: r.printer.T("path.sdkColumn", nil), Value: res.DisplayName},
		{Key: r.printer.T("project.columnProject", nil), Value: orNone(res.ProjectVersion)},
		{Key: r.printer.T("project.columnGlobal", nil), Value: orNone(res.GlobalVersion)},
		{Key: r.printer.T("project.columnEffective", nil), Value: orNone(res.EffectiveVersion)},
		{Key: r.printer.T("project.columnSource", nil), Value: r.projectSourceLabel(res.Source)},
		{Key: r.printer.T("cli.columnState", nil), Value: r.projectStateLabel(res)},
	}
	r.printer.KeyValue(pairs)
	if res.Missing {
		r.printer.Blank()
		r.printer.Line("%s", r.printer.Paint(r.printer.T("project.missingPin", map[string]string{
			"sdk":     res.SDK,
			"name":    res.DisplayName,
			"version": res.ProjectVersion,
		}), ToneError))
	}
}

// projectSourceLabel names where a resolution's effective version came from.
func (r *runner) projectSourceLabel(source string) string {
	switch source {
	case project.SourceProject:
		return r.printer.T("project.sourceProject", nil)
	case project.SourceGlobal:
		return r.printer.T("project.sourceGlobal", nil)
	default:
		return r.printer.T("project.sourceNone", nil)
	}
}

// projectStateLabel names whether the effective version is installed.
func (r *runner) projectStateLabel(res project.Resolution) string {
	switch {
	case res.EffectiveVersion == "":
		return r.printer.T("project.stateNone", nil)
	case res.Installed:
		return r.printer.T("project.stateInstalled", nil)
	default:
		return r.printer.T("project.stateMissing", nil)
	}
}

func (r *runner) printStatus(result StatusResult) {
	status := result.Status
	if status == nil {
		return
	}

	current := status.CurrentVersion
	tone := TonePlain
	if !status.Configured || current == "" {
		current = placeholderNone
	}
	if status.NeedsSwitch {
		tone = ToneError
	}

	// A KeyValue block has room for words, unlike a table cell, so "nothing
	// installed" says so instead of showing a dash that reads as a gap.
	installed := r.printer.T("cli.noVersionsInstalled", nil)
	if len(status.InstalledVersions) > 0 {
		labels := make([]string, 0, len(status.InstalledVersions))
		for _, version := range status.InstalledVersions {
			if version == status.CurrentVersion {
				version += r.printer.T("cli.activeSuffix", nil)
			}
			labels = append(labels, version)
		}
		installed = strings.Join(labels, ", ")
	}

	pairs := []Pair{
		{Key: r.printer.T("path.sdkColumn", nil), Value: status.DisplayName},
		{Key: r.printer.T("detail.currentVersion", nil), Value: current, Tone: tone},
		{Key: r.printer.T("detail.installed", nil), Value: installed},
		{Key: r.printer.T("cli.installDir", nil), Value: orNone(result.InstallDir)},
		{Key: r.printer.T("cli.columnPath", nil), Value: r.pathState(*status)},
	}
	if status.PathBinary != "" {
		pairs = append(pairs, Pair{Key: r.printer.T("detail.pathBinaryTitle", nil), Value: status.PathBinary})
	}
	if result.PathVersion != "" {
		pairs = append(pairs, Pair{Key: r.printer.T("app.inPathOnly", nil), Value: result.PathVersion})
	}
	r.printer.KeyValue(pairs)

	if status.NeedsSwitch {
		r.printer.Blank()
		r.printer.Line("%s", r.printer.Paint(r.printer.T("detail.needsSwitch", nil), ToneError))
	}
	if status.ExternalManager != "" {
		r.printer.Blank()
		// The label, not the machine name: every other place that renders a
		// manager -- `svc list`'s note, the PATH column, `svc path`, and all
		// eight sites in the frontend -- goes through the same table, and this
		// was the one that did not. The GUI shows "nvm(nvm-rust)" for the same
		// installation this line described as "nvm-rust".
		r.printer.Line("%s", r.printer.T("detail.externalManagerHint",
			map[string]string{"manager": ExternalManagerLabel(status.ExternalManager)}))
	}

	r.printer.Blank()
	r.printLine("%s", r.printer.T("detail.systemConflictTitle", nil))
	r.printConflicts(result.Conflicts)
}

// printConflicts renders a conflict list under its heading. Shared by `status`
// and `conflicts` so the two cannot drift into describing the same thing two
// ways.
func (r *runner) printConflicts(conflicts []string) {
	if len(conflicts) == 0 {
		r.printer.Line("%s", r.printer.T("cli.noConflicts", nil))
		return
	}
	for _, conflict := range conflicts {
		r.printer.Line("  %s", conflict)
	}
}

func (r *runner) newCurrentCommand() *cobra.Command {
	var projectMode bool
	command := &cobra.Command{
		Use:               "current [sdk]",
		Short:             r.T("cli.sdk.current.short", nil),
		Long:              r.T("cli.sdk.current.long", nil),
		Args:              r.rangeArgs(0, 1),
		ValidArgsFunction: r.sdkCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			if projectMode {
				return r.runCurrentProject(core, args)
			}
			if len(args) == 0 {
				statuses := core.Installer.GetAllSdkStatus()
				if err := r.printer.JSON(statuses); err != nil {
					return err
				}
				r.printStatusTable(statuses)
				r.noteProjectContext(core)
				return nil
			}

			kind, err := r.resolveSdk(core, args[0])
			if err != nil {
				return err
			}
			status, err := core.Installer.GetSdkStatus(string(kind))
			if err != nil {
				return err
			}
			if err := r.printer.JSON([]sdk.SdkStatus{*status}); err != nil {
				return err
			}
			if status.CurrentVersion != "" {
				r.printLine("%s", status.CurrentVersion)
			}
			r.noteProjectContext(core)
			return nil
		},
	}
	r.addProjectFlag(command, &projectMode)
	return command
}

// runCurrentProject is `svc current [sdk] --project`: the version a command
// run in this directory would actually execute -- the project pin when there
// is one, the global version otherwise. With no argument it is the whole
// project view, the same document `svc list --project` prints.
func (r *runner) runCurrentProject(core *appcore.Core, args []string) error {
	if len(args) == 0 {
		return r.reportProjectView(core)
	}
	kind, err := r.resolveSdk(core, args[0])
	if err != nil {
		return err
	}
	view, err := r.projectViewForCWD(core)
	if err != nil {
		return err
	}
	res, ok := resolutionFor(view, string(kind))
	if !ok {
		return apperr.New(apperr.UnknownSdkType, map[string]string{"sdk": args[0]})
	}
	if err := r.printer.JSON(res); err != nil {
		return err
	}
	if res.EffectiveVersion != "" {
		r.printLine("%s", res.EffectiveVersion)
	}
	if res.Missing {
		r.printer.Note("%s", r.printer.T("project.missingPin", map[string]string{
			"sdk":     res.SDK,
			"name":    res.DisplayName,
			"version": res.ProjectVersion,
		}))
	}
	return nil
}

func (r *runner) newDirCommand() *cobra.Command {
	var projectMode bool
	command := &cobra.Command{
		Use:               "dir <sdk>",
		Short:             r.T("cli.sdk.dir.short", nil),
		Args:              r.exactArgs(1),
		ValidArgsFunction: r.sdkCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			kind, err := r.resolveSdk(core, args[0])
			if err != nil {
				return err
			}
			dir := core.Installer.GetInstallDir(string(kind))
			if projectMode {
				// --project asks for the directory of the version this project
				// resolves to, not the SDK's install root. With no effective
				// version there is nothing more specific to name, so the root
				// is the honest answer.
				view, verr := r.projectViewForCWD(core)
				if verr != nil {
					return verr
				}
				if res, ok := resolutionFor(view, string(kind)); ok && res.EffectiveVersion != "" {
					dir = filepath.Join(dir, res.EffectiveVersion)
				}
			}
			if err := r.printer.JSON(dir); err != nil {
				return err
			}
			r.printLine("%s", dir)
			if !projectMode {
				r.noteProjectContext(core)
			}
			return nil
		},
	}
	r.addProjectFlag(command, &projectMode)
	return command
}

func (r *runner) newURLCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "url <sdk> <version>",
		Short: r.T("cli.sdk.url.short", nil),
		Long:  r.T("cli.sdk.url.long", nil),
		Args:  r.exactArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return r.sdkCompletion(cmd, args, toComplete)
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			kind, err := r.resolveSdk(core, args[0])
			if err != nil {
				return err
			}
			url, err := core.Installer.GetSdkDownloadURL(string(kind), args[1])
			if err != nil {
				return err
			}
			if err := r.printer.JSON(url); err != nil {
				return err
			}
			r.printLine("%s", url)
			return nil
		},
	}
}

func (r *runner) newConflictsCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "conflicts <sdk>",
		Short:             r.T("cli.sdk.conflicts.short", nil),
		Long:              r.T("cli.sdk.conflicts.long", nil),
		Args:              r.exactArgs(1),
		ValidArgsFunction: r.sdkCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			kind, err := r.resolveSdk(core, args[0])
			if err != nil {
				return err
			}
			conflicts, err := core.Installer.CheckSystemConflicts(string(kind))
			if err != nil {
				return err
			}
			conflicts = emptyIfNil(conflicts)
			if err := r.printer.JSON(conflicts); err != nil {
				return err
			}
			r.printLine("%s", r.printer.T("detail.systemConflictTitle", nil))
			r.printConflicts(conflicts)
			return nil
		},
	}
}

// printLine writes one result line. It is Printer.Line with the JSON-mode
// branch already decided by the Printer itself; the alias exists only so the
// call sites in this file read as "print a result" without repeating the
// receiver.
func (r *runner) printLine(format string, args ...any) {
	if r.printer != nil {
		r.printer.Line(format, args...)
	}
}

// emptyIfNil turns a nil slice into an empty one so JSON encodes [] rather
// than null. A consumer that does `.length` or ranges over the field should not
// have to know which of the two Go happened to produce.
func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// orNone renders an empty value as the table placeholder, so a KeyValue block
// never shows a key with nothing after it.
func orNone(value string) string {
	if strings.TrimSpace(value) == "" {
		return placeholderNone
	}
	return value
}
