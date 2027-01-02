package sdk

import (
	"maps"
	"runtime"
	"slices"
	"testing"

	"svc/internal/config"
)

// TestLayoutResolvesPerPlatform walks the platform-dependent layouts on every
// host. The accessors take goos as a parameter precisely so this table does not
// need three CI machines to be meaningful.
func TestLayoutResolvesPerPlatform(t *testing.T) {
	c := DefaultCatalog()
	for _, tc := range []struct {
		name    string
		sdk     SdkType
		goos    string
		binDirs []string
		env     map[string]string
		command string
		args    []string
		strip   bool
	}{
		{"node on unix", NodeJS, "linux", []string{"bin"}, nil, "node", []string{"--version"}, true},
		{"node on windows is the archive root", NodeJS, "windows", []string{""}, nil, "node", []string{"--version"}, true},
		{"jdk on linux", JDK, "linux", []string{"bin"}, map[string]string{"JAVA_HOME": ""}, "java", []string{"-version"}, true},
		{"jdk on macos is a bundle", JDK, "darwin", []string{"Contents/Home/bin"}, map[string]string{"JAVA_HOME": "Contents/Home"}, "java", []string{"-version"}, true},
		{"python on unix verifies python3", Python, "linux", []string{"python/bin"}, nil, "python3", []string{"--version"}, false},
		{"python on windows verifies python", Python, "windows", []string{"python"}, nil, "python", []string{"--version"}, false},
		{"perl on windows has two bin dirs", Perl, "windows", []string{"perl/bin", "c/bin"}, nil, "perl", []string{"--version"}, false},
		{"perl on unix strips the top dir", Perl, "linux", []string{"bin"}, nil, "perl", []string{"--version"}, true},
		{"php strips only on windows", PHP, "windows", []string{""}, nil, "php", []string{"--version"}, true},
		{"php keeps the top dir on unix", PHP, "linux", []string{""}, nil, "php", []string{"--version"}, false},
		{"go keeps its go/ layer", Golang, "linux", []string{"go/bin"}, map[string]string{"GOROOT": "go"}, "go", []string{"version"}, false},
		{"rust lists every component", Rust, "linux", []string{"cargo/bin", "rustc/bin", "rustfmt-preview/bin", "clippy-preview/bin", "rust-analyzer-preview/bin"}, nil, "rustc", []string{"--version"}, true},
		{"android keeps cmdline-tools", Android, "linux", []string{"cmdline-tools/bin", "platform-tools", "emulator"}, map[string]string{"ANDROID_HOME": "", "ANDROID_SDK_ROOT": ""}, "sdkmanager", []string{"--version"}, false},
		{"dart keeps dart-sdk", Dart, "darwin", []string{"dart-sdk/bin"}, nil, "dart", []string{"--version"}, false},
		{"uv on unix strips its triple dir", UV, "linux", []string{""}, nil, "uv", []string{"--version"}, true},
		{"uv on windows is the flat zip", UV, "windows", []string{""}, nil, "uv", []string{"--version"}, false},
		{"bun strips its dir on every host", Bun, "windows", []string{""}, nil, "bun", []string{"--version"}, true},
		{"deno zip is flat", Deno, "linux", []string{""}, nil, "deno", []string{"--version"}, false},
		{"gh on unix has bin under the release dir", GH, "linux", []string{"bin"}, nil, "gh", []string{"--version"}, true},
		{"gh on windows is flat with bin", GH, "windows", []string{"bin"}, nil, "gh", []string{"--version"}, false},
		{"cmake on linux", CMake, "linux", []string{"bin"}, nil, "cmake", []string{"--version"}, true},
		{"cmake on darwin lives in CMake.app", CMake, "darwin", []string{"CMake.app/Contents/bin"}, nil, "cmake", []string{"--version"}, true},
		{"cmake on windows", CMake, "windows", []string{"bin"}, nil, "cmake", []string{"--version"}, true},
		{"helm keeps its platform top dir", Helm, "linux", []string{""}, nil, "helm", []string{"version"}, true},
		{"kustomize tar is flat", Kustomize, "linux", []string{""}, nil, "kustomize", []string{"version"}, false},
		{"just tar is flat", Just, "linux", []string{""}, nil, "just", []string{"--version"}, false},
		{"nushell on unix strips its dir", Nushell, "linux", []string{""}, nil, "nu", []string{"--version"}, true},
		{"nushell on windows is the flat zip", Nushell, "windows", []string{""}, nil, "nu", []string{"--version"}, false},
		{"duckdb tar is flat", DuckDB, "linux", []string{""}, nil, "duckdb", []string{"--version"}, false},
		{"k9s tar is flat", K9s, "linux", []string{""}, nil, "k9s", []string{"version"}, false},
		{"buf has bin under the buf dir", Buf, "linux", []string{"bin"}, nil, "buf", []string{"--version"}, true},
		{"opentofu tar is flat", OpenTofu, "linux", []string{""}, nil, "tofu", []string{"version"}, false},
		{"zig strips its platform dir", Zig, "linux", []string{""}, nil, "zig", []string{"version"}, true},
		{"kotlin has bin under the kotlinc dir", Kotlin, "linux", []string{"bin"}, nil, "kotlinc", []string{"-version"}, true},
		{"sbt has bin under the sbt dir", Sbt, "linux", []string{"bin"}, nil, "sbt", []string{"--script-version"}, true},
		{"protoc zip is not wrapped in a top dir", Protoc, "linux", []string{"bin"}, nil, "protoc", []string{"--version"}, false},
		{"terraform zip is flat", Terraform, "linux", []string{""}, nil, "terraform", []string{"version"}, false},
		{"kubectl is a bare binary at the version root", Kubectl, "linux", []string{""}, nil, "kubectl", []string{"version", "--client"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.BinDirs(tc.sdk, tc.goos); !slices.Equal(got, tc.binDirs) {
				t.Errorf("BinDirs(%s, %s) = %v, want %v", tc.sdk, tc.goos, got, tc.binDirs)
			}
			if got := c.EnvVars(tc.sdk, tc.goos); !maps.Equal(got, tc.env) {
				t.Errorf("EnvVars(%s, %s) = %v, want %v", tc.sdk, tc.goos, got, tc.env)
			}
			command, args := c.VerifyCommand(tc.sdk, tc.goos)
			if command != tc.command || !slices.Equal(args, tc.args) {
				t.Errorf("VerifyCommand(%s, %s) = %q %v, want %q %v", tc.sdk, tc.goos, command, args, tc.command, tc.args)
			}
			if got := c.StripArchiveTopDir(tc.sdk, tc.goos); got != tc.strip {
				t.Errorf("StripArchiveTopDir(%s, %s) = %v, want %v", tc.sdk, tc.goos, got, tc.strip)
			}
		})
	}
}

// TestLayoutFallsBackToTheDefault is the rule that keeps a new SDK describable
// with one entry: a platform nobody named gets the default, not an empty layout.
func TestLayoutFallsBackToTheDefault(t *testing.T) {
	c := DefaultCatalog()
	for _, goos := range []string{"linux", "darwin", "windows", "freebsd"} {
		dirs := c.BinDirs(Ruby, goos)
		if !slices.Equal(dirs, []string{"bin"}) {
			t.Errorf("BinDirs(ruby, %s) = %v, want the default [bin]", goos, dirs)
		}
	}
}

func TestLayoutAccessorsReturnCopies(t *testing.T) {
	c := DefaultCatalog()

	dirs := c.BinDirs(Rust, "linux")
	dirs[0] = "tampered"
	if c.BinDirs(Rust, "linux")[0] == "tampered" {
		t.Error("BinDirs handed out the shared slice")
	}

	env := c.EnvVars(JDK, "linux")
	env["JAVA_HOME"] = "tampered"
	if c.EnvVars(JDK, "linux")["JAVA_HOME"] == "tampered" {
		t.Error("EnvVars handed out the shared map")
	}

	_, args := c.VerifyCommand(NodeJS, "linux")
	args[0] = "tampered"
	if _, again := c.VerifyCommand(NodeJS, "linux"); again[0] == "tampered" {
		t.Error("VerifyCommand handed out the shared args slice")
	}
}

func TestLayoutOfAnUnknownSdkIsEmpty(t *testing.T) {
	c := DefaultCatalog()
	unknown := SdkType("not-an-sdk")
	if got := c.BinDirs(unknown, "linux"); got != nil {
		t.Errorf("BinDirs of an unknown SDK = %v, want nil", got)
	}
	if got := c.EnvVars(unknown, "linux"); got != nil {
		t.Errorf("EnvVars of an unknown SDK = %v, want nil", got)
	}
	if command, args := c.VerifyCommand(unknown, "linux"); command != "" || args != nil {
		t.Errorf("VerifyCommand of an unknown SDK = %q %v, want empty", command, args)
	}
	if c.StripArchiveTopDir(unknown, "linux") {
		t.Error("StripArchiveTopDir of an unknown SDK = true, want false")
	}
}

// TestFetchersDelegateToTheLayout is the drift guard for the delegation itself:
// every fetcher must answer with what the data says for the host it runs on. A
// fetcher that grew its own if-runtime.GOOS again would pass its own unit test
// and fail here.
func TestFetchersDelegateToTheLayout(t *testing.T) {
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	home := t.TempDir()
	cfg.SetHomeDir(home)
	cfg.SetSvcDir(home + "/.svc")

	c := DefaultCatalog()
	goos := runtime.GOOS
	for _, f := range NewRegistry(cfg, nil).All() {
		kind := f.Type()
		if got, want := f.GetBinDirs(), c.BinDirs(kind, goos); !slices.Equal(got, want) {
			t.Errorf("%s.GetBinDirs() = %v, want the registry's %v", kind, got, want)
		}
		if got, want := f.GetExtraEnvVars(), c.EnvVars(kind, goos); !maps.Equal(got, want) {
			t.Errorf("%s.GetExtraEnvVars() = %v, want the registry's %v", kind, got, want)
		}
		gotCmd, gotArgs := f.VerifyCommand()
		wantCmd, wantArgs := c.VerifyCommand(kind, goos)
		if gotCmd != wantCmd || !slices.Equal(gotArgs, wantArgs) {
			t.Errorf("%s.VerifyCommand() = %q %v, want the registry's %q %v", kind, gotCmd, gotArgs, wantCmd, wantArgs)
		}
		if got, want := f.StripArchiveTopDir(), c.StripArchiveTopDir(kind, goos); got != want {
			t.Errorf("%s.StripArchiveTopDir() = %v, want the registry's %v", kind, got, want)
		}
		if got, want := f.SupportedPlatforms(), c.SupportedPlatforms(kind); !slices.Equal(got, want) {
			t.Errorf("%s.SupportedPlatforms() = %v, want the registry's %v", kind, got, want)
		}
		if got, want := f.Prerequisites(), c.Prerequisites(kind); !slices.Equal(got, want) {
			t.Errorf("%s.Prerequisites() = %v, want the registry's %v", kind, got, want)
		}
		if got, want := f.RawBinary(), c.RawBinary(kind); got != want {
			t.Errorf("%s.RawBinary() = %v, want the registry's %v", kind, got, want)
		}
	}
}

// TestGlobalToolDirsComeFromTheRegistry pins the last declarative fact that
// used to be a switch in shimmanager: which SDKs write tools outside the version
// tree, and where.
func TestGlobalToolDirsComeFromTheRegistry(t *testing.T) {
	c := DefaultCatalog()

	got := c.GlobalToolDirs(Golang)
	if len(got) != 1 {
		t.Fatalf("go has %d global tool dirs, want 1", len(got))
	}
	want := GlobalToolDir{Env: "GOPATH", Fallback: "$HOME/go", Suffix: "/bin", Windows: `%USERPROFILE%\go\bin`}
	if got[0] != want {
		t.Errorf("go's global tool dir = %+v, want %+v", got[0], want)
	}

	// Dart and Flutter share the pub cache; both must list it, or activating one
	// of them would drop the other's tools from PATH.
	if !slices.Equal(c.GlobalToolDirs(Dart), c.GlobalToolDirs(Flutter)) {
		t.Error("dart and flutter disagree about the pub cache")
	}
	if len(c.GlobalToolDirs(NodeJS)) != 0 {
		t.Error("nodejs has global tool dirs; npm's global prefix is inside the version tree")
	}
	if got := c.GlobalToolDirs(SdkType("not-an-sdk")); got != nil {
		t.Errorf("an unknown SDK has global tool dirs %v, want nil", got)
	}

	if want := []string{"dart", "dotnet", "flutter", "go", "php", "rust"}; !slices.Equal(c.GlobalDirSdkTypes(), want) {
		t.Errorf("GlobalDirSdkTypes() = %v, want %v", c.GlobalDirSdkTypes(), want)
	}

	dirs := c.GlobalToolDirs(Golang)
	dirs[0].Env = "tampered"
	if c.GlobalToolDirs(Golang)[0].Env == "tampered" {
		t.Error("GlobalToolDirs handed out the shared slice")
	}
}
