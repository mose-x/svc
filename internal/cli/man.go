package cli

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Manual pages are the one result this CLI produces that another program
// renders: man(1) reads roff, not text. Everything here therefore has two
// jobs -- walk the same command tree --help walks, so a page can never describe
// a command that does not exist, and escape the prose so a dash in a flag name
// or a dot at the start of a line stays a character instead of becoming a
// request to the formatter.
//
// The pages are generated from the live tree rather than checked in. A checked
// in page is a second copy of every Short/Long string in the catalogs, in two
// languages, and it goes stale the first time a flag is renamed. Generating
// them also means --lang applies: `svc --lang en man` writes English pages and
// `svc man` writes the language the rest of the CLI speaks.

// manSection is the manual section every page belongs to: 1, user commands.
const manSection = "1"

// manPage is one rendered page: the file name it is written under and its body.
type manPage struct {
	File string
	Body string
}

// manMeta is what the .TH header carries. The version is svc's own, so a reader
// can tell which build a page was generated from; the date is the generation
// date in ISO form, which needs no month names and therefore no translation.
type manMeta struct {
	Version string
	Date    string
}

// ManResult is the envelope `svc man` prints under --json. There is no GUI
// counterpart to share a schema with -- no window writes manual pages -- so
// this one is the CLI's own, like CleanResult.
type ManResult struct {
	// Directory is where the pages were written, absolute.
	Directory string `json:"directory"`
	// Pages lists the file names, sorted, so a caller can diff two runs.
	Pages []string `json:"pages"`
	// Count is len(Pages), repeated because it is the number a human reads and
	// a script asserts without walking the array.
	Count int `json:"count"`
}

// defaultManDir is where `svc man` writes when given no directory.
//
// It is a pure function of (goos, home, xdgDataHome) so all three platforms'
// answers are testable on any host. Windows has no man(1) and no user manpath:
// it gets no default, and the command asks for a directory instead of guessing
// at one. On the Unixes the target is the XDG data directory when the user set
// one, and ~/.local/share/man/man1 otherwise -- which is on man-db's default
// search path, because man-db maps every PATH entry ending in bin to its
// sibling share/man, and ~/.local/bin is where svc's own symlink lives.
func defaultManDir(goos, home, xdgDataHome string) string {
	if goos == "windows" || home == "" {
		return ""
	}
	base := xdgDataHome
	if base == "" {
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "man", "man1")
}

// renderManPages walks the tree and renders one page per visible command.
// Hidden commands are skipped for the same reason the README guard skips them:
// `svc __refresh` is a carrier no user is meant to type, and a manual page for
// it would teach exactly that.
func (r *runner) renderManPages(meta manMeta) []manPage {
	// cobra attaches the help command while ExecuteC runs, so a tree built by
	// hand -- a structural test, or a future caller outside an invocation --
	// would otherwise render one page fewer than the command actually ships.
	// InitDefaultHelpCmd is idempotent: it re-attaches the command SetHelpCommand
	// installed rather than replacing it with cobra's English one.
	r.root.InitDefaultHelpCmd()
	var pages []manPage
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd != r.root && !manVisible(cmd) {
			return
		}
		pages = append(pages, manPage{File: manFileName(cmd), Body: r.renderManPage(cmd, meta)})
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(r.root)
	sort.Slice(pages, func(i, j int) bool { return pages[i].File < pages[j].File })
	return pages
}

// manFileName is the page's file name: the command path with spaces turned into
// dashes, which is the convention man(1) itself uses for `svc-pkg-list`.
func manFileName(cmd *cobra.Command) string {
	return strings.ReplaceAll(cmd.CommandPath(), " ", "-") + "." + manSection
}

// manVisible is the predicate cobra's own usage template uses:
// IsAvailableCommand, plus the help command. cobra excludes help from
// IsAvailableCommand and special-cases it in the template, so a walk that used
// IsAvailableCommand alone would drop the one command every user types first.
func manVisible(cmd *cobra.Command) bool {
	return cmd.IsAvailableCommand() || cmd.Name() == "help"
}

// manSubcommands lists the children a page may name, in cobra's own order.
func manSubcommands(cmd *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, sub := range cmd.Commands() {
		if manVisible(sub) {
			out = append(out, sub)
		}
	}
	return out
}

func (r *runner) renderManPage(cmd *cobra.Command, meta manMeta) string {
	var b strings.Builder
	title := strings.TrimSuffix(manFileName(cmd), "."+manSection)
	fmt.Fprintf(&b, ".TH %s %s %s %s %s\n",
		roffArg(strings.ToUpper(title)), manSection, roffArg(meta.Date),
		roffArg("svc "+meta.Version), roffArg(r.T("cli.man.manual", nil)))

	manHeader(&b, r.T("cli.man.name", nil))
	fmt.Fprintf(&b, "%s \\- %s\n", roffText(title), roffText(cmd.Short))

	manHeader(&b, r.T("cli.usage.usage", nil))
	fmt.Fprintf(&b, "\\fB%s\\fP\n", roffText(cmd.UseLine()))
	if cmd.HasAvailableSubCommands() {
		fmt.Fprintf(&b, ".br\n\\fB%s\\fR \\fIcommand\\fR\n", roffText(cmd.CommandPath()))
	}

	// The Long texts are already wrapped for a terminal and carry deliberate
	// line breaks -- the root's list of legacy commands is aligned with spaces.
	// Filling them again would undo both, so the description is set no-fill.
	long := cmd.Long
	if long == "" {
		long = cmd.Short
	}
	manHeader(&b, r.T("cli.man.description", nil))
	b.WriteString(".nf\n" + roffText(long) + "\n.fi\n")

	if len(cmd.Aliases) > 0 {
		manHeader(&b, r.T("cli.usage.aliases", nil))
		b.WriteString(roffText(strings.Join(cmd.Aliases, ", ")) + "\n")
	}

	if flags := manFlags(cmd.LocalFlags()); len(flags) > 0 {
		manHeader(&b, r.T("cli.usage.flags", nil))
		for _, f := range flags {
			b.WriteString(r.manFlag(f))
		}
	}
	if flags := manFlags(cmd.InheritedFlags()); len(flags) > 0 {
		manHeader(&b, r.T("cli.usage.globalFlags", nil))
		for _, f := range flags {
			b.WriteString(r.manFlag(f))
		}
	}

	if subs := manSubcommands(cmd); len(subs) > 0 {
		manHeader(&b, r.T("cli.usage.availableCommands", nil))
		for _, sub := range subs {
			fmt.Fprintf(&b, ".TP\n\\fB%s\\fR\n%s\n", roffText(sub.CommandPath()), roffText(sub.Short))
		}
	}

	if cmd.Example != "" {
		manHeader(&b, r.T("cli.usage.examples", nil))
		b.WriteString(".nf\n" + roffText(cmd.Example) + "\n.fi\n")
	}

	// The exit codes are the CLI's contract with scripts, so they belong on the
	// front page rather than only in the README. The keys are written out one by
	// one because the catalog guards read the source AST and cannot see a
	// dynamic key; man_test.go asserts the list covers every code the exit-code
	// table maps to.
	if cmd == r.root {
		manHeader(&b, r.T("cli.man.exitStatus", nil))
		for _, e := range []struct {
			code int
			text string
		}{
			{ExitOK, r.T("cli.man.exitOk", nil)},
			{ExitError, r.T("cli.man.exitError", nil)},
			{ExitUsage, r.T("cli.man.exitUsage", nil)},
			{ExitNotFound, r.T("cli.man.exitNotFound", nil)},
			{ExitIntegrity, r.T("cli.man.exitIntegrity", nil)},
			{ExitCanceled, r.T("cli.man.exitCanceled", nil)},
			{ExitNetwork, r.T("cli.man.exitNetwork", nil)},
			{ExitBusy, r.T("cli.man.exitBusy", nil)},
		} {
			fmt.Fprintf(&b, ".TP\n\\fB%d\\fR\n%s\n", e.code, roffText(e.text))
		}
	}

	manHeader(&b, r.T("cli.man.seeAlso", nil))
	var refs []string
	if cmd.HasParent() {
		refs = append(refs, manRef(cmd.Parent()))
	}
	for _, sub := range manSubcommands(cmd) {
		refs = append(refs, manRef(sub))
	}
	b.WriteString(strings.Join(refs, ", ") + "\n")

	return b.String()
}

// manFlags lists the flags a page documents, hidden ones excluded: --gui is a
// desktop-entry carrier and help never teaches it either.
func manFlags(set *pflag.FlagSet) []*pflag.Flag {
	var out []*pflag.Flag
	if set == nil {
		return nil
	}
	set.VisitAll(func(f *pflag.Flag) {
		if !f.Hidden {
			out = append(out, f)
		}
	})
	return out
}

// manFlag renders one option as a tagged paragraph: the names on the first
// line, the description on the next, which is what makes man indent the
// description under the flag.
func (r *runner) manFlag(f *pflag.Flag) string {
	var b strings.Builder
	b.WriteString(".TP\n")
	if f.Shorthand != "" && f.ShorthandDeprecated == "" {
		fmt.Fprintf(&b, "\\fB\\-%s\\fR, ", roffText(f.Shorthand))
	}
	fmt.Fprintf(&b, "\\fB\\-\\-%s\\fR", roffText(f.Name))
	if name, _ := pflag.UnquoteUsage(f); name != "" {
		fmt.Fprintf(&b, " \\fI%s\\fR", roffText(name))
	}
	b.WriteString("\n")
	usage := f.Usage
	// pflag's own "(default ...)" suffix is not in the usage string; the help
	// template adds it, so the page has to add it too or the two disagree.
	if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" {
		usage += " (" + r.T("cli.usage.default", nil) + " " + f.DefValue + ")"
	}
	b.WriteString(roffText(usage) + "\n")
	return b.String()
}

// manRef is a cross-reference to another page in this set.
func manRef(cmd *cobra.Command) string {
	return fmt.Sprintf("\\fB%s\\fR(%s)", roffText(strings.TrimSuffix(manFileName(cmd), "."+manSection)), manSection)
}

// manHeader writes a section heading. The catalog supplies the wording -- the
// same labels the help template uses, so a page and --help call a section the
// same thing -- and the upper case is the roff convention for English; it is a
// no-op for Chinese.
func manHeader(b *strings.Builder, title string) {
	b.WriteString(".SH " + strings.ToUpper(title) + "\n")
}

// roffText escapes prose for the formatter. A backslash starts a font or
// glyph escape, a leading dot or apostrophe starts a request, and a bare
// hyphen is a hyphenation point -- so `--json` would render as an en dash in
// some output devices. Escaping the backslash first is what keeps the
// backslashes this function itself inserts from being escaped again.
func roffText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\e`)
	s = strings.ReplaceAll(s, "-", `\-`)
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, ".") || strings.HasPrefix(line, "'") {
			lines[i] = `\&` + line
		}
	}
	return strings.Join(lines, "\n")
}

// roffArg quotes one macro argument. Inside quotes a double quote would end
// the argument early, so it becomes the \(dq glyph.
func roffArg(s string) string {
	s = strings.ReplaceAll(s, `\`, `\e`)
	s = strings.ReplaceAll(s, `"`, `\(dq`)
	return `"` + s + `"`
}
