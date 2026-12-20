package cli

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// This file owns the user-facing shape of the command tree: the usage
// template, the help and completion commands cobra would otherwise generate
// in English only, and the translation of the parse/arity errors cobra and
// pflag produce. Every label and sentence comes from the catalogs, so --lang
// (and SVC_LANG, and the saved language) applies to help exactly as it does to
// results. Command names, flag names and the generated completion scripts
// themselves are machine surface and stay untranslated.

// usageTemplate mirrors cobra's default template with catalog-driven labels.
// The structure is cobra's (including the command-groups branch the tree does
// not use today) so a cobra upgrade that changes the default can be diffed
// against this one. Every key is a literal call: the catalog guards read the
// source, and a dynamic key is one they cannot see.
func (r *runner) usageTemplate() string {
	return fmt.Sprintf(`%s:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

%s:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

%s:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

%s:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

%s:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

%s:
{{flagUsages .LocalFlags | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

%s:
{{flagUsages .InheritedFlags | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

%s:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

%s{{end}}
`,
		r.T("cli.usage.usage", nil),
		r.T("cli.usage.aliases", nil),
		r.T("cli.usage.examples", nil),
		r.T("cli.usage.availableCommands", nil),
		r.T("cli.usage.additionalHelpTopics", nil),
		r.T("cli.usage.flags", nil),
		r.T("cli.usage.globalFlags", nil),
		r.T("cli.usage.additionalHelpTopics", nil),
		fmt.Sprintf(r.T("cli.usage.moreInfo", nil), "{{.CommandPath}}"))
}

// localizeFlagDefaults translates pflag's hardcoded "(default ...)" suffix.
// The flag values themselves are data and stay as they are.
func (r *runner) localizeFlagDefaults(usages string) string {
	if r.catalog == nil || r.catalog.Lang() == "en" {
		return usages
	}
	return strings.ReplaceAll(usages, "(default ", "("+r.T("cli.usage.default", nil)+" ")
}

// newHelpCommand replaces cobra's English-only help command. The behaviour is
// cobra's: help for the named command, root help with no argument, and an
// unknown topic reported with the root usage (exit 0, as cobra does).
func (r *runner) newHelpCommand(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: r.T("cli.help.short", nil),
		Long:  r.T("cli.help.long", nil),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Find returns the deepest matched command plus the args it did
			// not consume; leftovers mean the topic names no command.
			target, rest, err := root.Find(args)
			if err != nil || target == nil || len(rest) > 0 {
				fmt.Fprintf(r.in.Stderr, "svc: %s\n", r.T("cli.err.unknownHelpTopic", map[string]string{"topic": strings.Join(args, " ")}))
				fmt.Fprint(r.in.Stderr, root.UsageString())
				return nil
			}
			return target.Help()
		},
	}
}

// newCompletionCommand replaces cobra's default completion command so its
// Short/Long and the per-shell descriptions are catalog-driven. The scripts
// themselves are cobra's generators, byte for byte what the default command
// produced -- they are machine data, not prose. Keys are literal per shell so
// the catalog guards can see every one of them.
func (r *runner) newCompletionCommand(root *cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: r.T("cli.completion.short", nil),
		Long:  r.T("cli.completion.long", nil),
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "bash",
		Short: r.T("cli.completion.bash.short", nil),
		Long:  r.T("cli.completion.bash.long", nil),
		Args:  r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return root.GenBashCompletionV2(r.in.Stdout, true)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "zsh",
		Short: r.T("cli.completion.zsh.short", nil),
		Long:  r.T("cli.completion.zsh.long", nil),
		Args:  r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return root.GenZshCompletion(r.in.Stdout)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "fish",
		Short: r.T("cli.completion.fish.short", nil),
		Long:  r.T("cli.completion.fish.long", nil),
		Args:  r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return root.GenFishCompletion(r.in.Stdout, true)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "powershell",
		Short: r.T("cli.completion.powershell.short", nil),
		Long:  r.T("cli.completion.powershell.long", nil),
		Args:  r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return root.GenPowerShellCompletionWithDesc(r.in.Stdout)
		},
	})
	return cmd
}

// usageErrorPatterns maps the parse and arity errors cobra and pflag produce
// (their formats are stable, unexported prose) onto catalog keys. Each render
// closure names its key literally -- the catalog guards read the source, and
// a table of key strings would be invisible to them.
var usageErrorPatterns = []struct {
	re     *regexp.Regexp
	render func(r *runner, m []string) string
}{
	{regexp.MustCompile(`^unknown command "([^"]*)" for "([^"]*)"$`), func(r *runner, m []string) string {
		return r.T("cli.err.unknownCommand", map[string]string{"command": m[1], "parent": m[2]})
	}},
	{regexp.MustCompile(`^accepts (\d+) arg\(s\), received (\d+)$`), func(r *runner, m []string) string {
		return r.T("cli.err.acceptsArgs", map[string]string{"count": m[1], "received": m[2]})
	}},
	{regexp.MustCompile(`^accepts between (\d+) and (\d+) arg\(s\), received (\d+)$`), func(r *runner, m []string) string {
		return r.T("cli.err.rangeArgs", map[string]string{"min": m[1], "max": m[2], "received": m[3]})
	}},
	{regexp.MustCompile(`^requires at least (\d+) arg\(s\), only received (\d+)$`), func(r *runner, m []string) string {
		return r.T("cli.err.atLeastArgs", map[string]string{"min": m[1], "received": m[2]})
	}},
	{regexp.MustCompile(`^unknown flag: --(.*)$`), func(r *runner, m []string) string {
		return r.T("cli.err.unknownFlag", map[string]string{"flag": m[1]})
	}},
	{regexp.MustCompile(`^unknown shorthand flag: '(.)' in -(.*)$`), func(r *runner, m []string) string {
		return r.T("cli.err.unknownShorthandFlag", map[string]string{"flag": m[1], "in": m[2]})
	}},
	{regexp.MustCompile(`^flag needs an argument: --(.*)$`), func(r *runner, m []string) string {
		return r.T("cli.err.flagNeedsArg", map[string]string{"flag": m[1]})
	}},
	{regexp.MustCompile(`^flag needs an argument: '(.)' in -(.*)$`), func(r *runner, m []string) string {
		return r.T("cli.err.flagNeedsArgShort", map[string]string{"flag": m[1], "in": m[2]})
	}},
	{regexp.MustCompile(`^invalid argument "([^"]*)" for "([^"]*)" flag: (.*)$`), func(r *runner, m []string) string {
		return r.T("cli.err.invalidFlagArg", map[string]string{"value": m[1], "flag": m[2], "reason": m[3]})
	}},
}

// translateUsageError renders a usage failure in the run's language. Patterns
// cobra/pflag own are mapped to keys; the no-command sentinel has its own key;
// anything else falls back to the marker-aware rendering, so an apperr wrapped
// in a UsageError still translates.
func (r *runner) translateUsageError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errNoCommand) {
		return r.T("cli.err.noCommand", nil)
	}
	raw := err.Error()
	for _, p := range usageErrorPatterns {
		if m := p.re.FindStringSubmatch(raw); m != nil {
			return p.render(r, m)
		}
	}
	return translateWrapped(r.catalog, err)
}
