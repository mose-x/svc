package cli

import (
	"errors"
	"strings"
	"testing"
)

func usageErr(raw string) error { return &UsageError{errors.New(raw)} }

// The tree surface (help, usage labels, parse errors, completion descriptions)
// is catalog-driven. These tests pin the language resolution that feeds it and
// the translation of the errors cobra/pflag produce in English.

func TestScanLangFlag(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"list"}, ""},
		{[]string{"--lang", "zh", "list"}, "zh"},
		{[]string{"--lang=en", "list"}, "en"},
		{[]string{"list", "--lang", "en"}, "en"},
		{[]string{"--lang"}, ""},
		{[]string{"--", "--lang", "en"}, ""},
		{[]string{"--lang=zh"}, "zh"},
	} {
		if got := scanLangFlag(tc.args); got != tc.want {
			t.Errorf("scanLangFlag(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

// helpRun drives one help invocation with injectable language sources. Help
// must never open the SVC home (closedHome fails the test if it does).
func helpRun(t *testing.T, args []string, envLang string, settingsLang func() string) (int, *streams) {
	t.Helper()
	s := newStreams()
	code := Execute(ExecuteInput{
		Args:         args,
		Catalogs:     shippedCatalogs(t),
		Stdin:        s.stdin,
		Stdout:       s.stdout,
		Stderr:       s.stderr,
		OpenHome:     closedHome(t),
		Env:          &Environment{EnvLang: envLang},
		SettingsLang: settingsLang,
	})
	return code, s
}

func TestHelpLanguageFollowsTheResolvedPrecedence(t *testing.T) {
	zhSettings := func() string { return "zh" }
	enSettings := func() string { return "en" }
	for _, tc := range []struct {
		name         string
		args         []string
		envLang      string
		settingsLang func() string
		wantHeading  string
	}{
		{"flag zh beats env en", []string{"--lang", "zh", "--help"}, "en", enSettings, "可用命令:"},
		{"flag en beats settings zh", []string{"--lang=en", "--help"}, "", zhSettings, "Available Commands:"},
		{"env zh beats settings en", []string{"--help"}, "zh", enSettings, "可用命令:"},
		{"settings en when nothing else", []string{"--help"}, "", enSettings, "Available Commands:"},
		{"default is zh", []string{"--help"}, "", nil, "可用命令:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, s := helpRun(t, tc.args, tc.envLang, tc.settingsLang)
			if code != ExitOK {
				t.Fatalf("help exited %d: %s", code, s.stderr)
			}
			if !strings.Contains(s.stdout.String(), tc.wantHeading) {
				t.Errorf("help heading %q missing:\n%s", tc.wantHeading, s.stdout)
			}
		})
	}
}

func TestUsageLabelsAndErrorsAreLocalized(t *testing.T) {
	code, s := helpRun(t, []string{"--lang", "zh", "--help"}, "", nil)
	if code != ExitOK {
		t.Fatalf("help exited %d", code)
	}
	for _, want := range []string{"用法:", "标志:"} {
		if !strings.Contains(s.stdout.String(), want) {
			t.Errorf("zh help missing label %q:\n%s", want, s.stdout)
		}
	}
	// Global Flags only appears on a command that inherits them.
	code, s = helpRun(t, []string{"--lang", "zh", "list", "--help"}, "", nil)
	if code != ExitOK {
		t.Fatalf("list help exited %d", code)
	}
	if !strings.Contains(s.stdout.String(), "全局标志:") {
		t.Errorf("zh subcommand help missing 全局标志:\n%s", s.stdout)
	}

	// A misspelled command renders the unknown-command error in zh with the
	// offending name and the parent, followed by the zh usage.
	s2 := newStreams()
	code = Execute(ExecuteInput{
		Args:     []string{"--lang", "zh", "instal"},
		Catalogs: shippedCatalogs(t),
		Stdin:    s2.stdin,
		Stdout:   s2.stdout,
		Stderr:   s2.stderr,
		OpenHome: closedHome(t),
		Env:      &Environment{},
	})
	if code != ExitUsage {
		t.Fatalf("misspelling exited %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(s2.stderr.String(), `未知命令 "instal"`) {
		t.Errorf("zh unknown-command error missing:\n%s", s2.stderr)
	}
	if !strings.Contains(s2.stderr.String(), "用法:") {
		t.Errorf("zh usage missing after the error:\n%s", s2.stderr)
	}
	if s2.stdout.Len() != 0 {
		t.Errorf("a usage failure wrote to stdout:\n%s", s2.stdout)
	}
}

func TestTranslateUsageErrorPatterns(t *testing.T) {
	s := newStreams()
	r := newRunner(t, s, globalFlags{}, tempHome(t, nil))
	r.in.Env = &Environment{EnvLang: "en"}
	if err := r.resolveOptions(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{`unknown command "instal" for "svc"`, `unknown command "instal" for "svc"`},
		{"accepts 2 arg(s), received 3", "accepts 2 arg(s), received 3"},
		{"accepts between 1 and 2 arg(s), received 0", "accepts between 1 and 2 arg(s), received 0"},
		{"requires at least 1 arg(s), only received 0", "requires at least 1 arg(s), only received 0"},
		{"unknown flag: --jsonn", "unknown flag: --jsonn"},
		{"unknown shorthand flag: 'z' in -zq", "unknown shorthand flag: 'z' in -zq"},
		{"flag needs an argument: --lang", "flag needs an argument: --lang"},
		{"flag needs an argument: 'l' in -l", "flag needs an argument: 'l' in -l"},
		{`invalid argument "xx" for "--lang" flag: bad value`, `invalid argument "xx" for "--lang" flag: bad value`},
	} {
		if got := r.translateUsageError(usageErr(tc.raw)); got != tc.want {
			t.Errorf("en translateUsageError(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	// The same shapes in zh.
	r.in.Env = &Environment{EnvLang: "zh"}
	if err := r.resolveOptions(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{`unknown command "instal" for "svc"`, `未知命令 "instal"（属于 "svc"）`},
		{"accepts 2 arg(s), received 3", "需要 2 个参数，收到 3 个"},
		{"unknown flag: --jsonn", "未知标志: --jsonn"},
		{"flag needs an argument: --lang", "标志需要参数: --lang"},
	} {
		if got := r.translateUsageError(usageErr(tc.raw)); got != tc.want {
			t.Errorf("zh translateUsageError(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	// The no-command sentinel has its own key.
	if got := r.translateUsageError(errNoCommand); !strings.Contains(got, "未指定命令") {
		t.Errorf("errNoCommand rendered %q, want the zh no-command sentence", got)
	}
	// An unmapped shape falls through to the marker-aware rendering.
	if got := r.translateUsageError(usageErr("dial tcp: refused")); got != "dial tcp: refused" {
		t.Errorf("unmapped error rendered %q, want it untouched", got)
	}
}

func TestLocalizeFlagDefaults(t *testing.T) {
	s := newStreams()
	r := newRunner(t, s, globalFlags{}, tempHome(t, nil))
	r.in.Env = &Environment{EnvLang: "zh"}
	if err := r.resolveOptions(); err != nil {
		t.Fatal(err)
	}
	in := "  -n, --n string   desc (default \"x\")"
	if got := r.localizeFlagDefaults(in); !strings.Contains(got, `(默认 "x")`) {
		t.Errorf("zh defaults not localized: %q", got)
	}
	r.in.Env = &Environment{EnvLang: "en"}
	if err := r.resolveOptions(); err != nil {
		t.Fatal(err)
	}
	if got := r.localizeFlagDefaults(in); got != in {
		t.Errorf("en defaults changed: %q", got)
	}
}

func TestHelpCommandAnswersForASubcommand(t *testing.T) {
	code, s := helpRun(t, []string{"--lang", "en", "help", "list"}, "", nil)
	if code != ExitOK {
		t.Fatalf("svc help list exited %d: %s", code, s.stderr)
	}
	if !strings.Contains(s.stdout.String(), "svc list") {
		t.Errorf("svc help list did print the list command's help:\n%s", s.stdout)
	}
	// An unknown topic is cobra's behaviour: a note plus the root usage, exit 0.
	code, s = helpRun(t, []string{"--lang", "en", "help", "klingon"}, "", nil)
	if code != ExitOK {
		t.Fatalf("svc help klingon exited %d, want 0 (cobra semantics)", code)
	}
	if !strings.Contains(s.stderr.String(), `unknown help topic "klingon"`) {
		t.Errorf("unknown help topic not reported:\n%s", s.stderr)
	}
}

func TestCompletionCommandIsLocalizedAndGenerates(t *testing.T) {
	code, s := helpRun(t, []string{"--lang", "zh", "completion", "--help"}, "", nil)
	if code != ExitOK {
		t.Fatalf("completion help exited %d: %s", code, s.stderr)
	}
	for _, want := range []string{"为指定 shell 生成 svc 的自动补全脚本", "bash", "zsh", "fish", "powershell"} {
		if !strings.Contains(s.stdout.String(), want) {
			t.Errorf("zh completion help missing %q:\n%s", want, s.stdout)
		}
	}
}
