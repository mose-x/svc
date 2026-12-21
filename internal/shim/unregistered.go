package shim

// UnregisteredShimCommand reports an argv0 that looks like a shim invocation
// (not an app name) but names no command in shims.json. On Unix the base shim
// is a copy of the app binary, so without this check such an invocation falls
// through to the svc CLI: `ruff --version` would print svc's version and exit
// 0 -- a silent fake success that fools CI and hook liveness probes (shim gap
// report P4). The caller must refuse it with a non-zero exit instead.
// Registered names return false here: IsShimMode/Run own them.
func UnregisteredShimCommand() (string, bool) {
	inv := parseInvocation()
	if inv.Command == "" || isAppName(inv.Command) || isToolingName(inv.Command) {
		return "", false
	}
	svcHome, err := resolveSvcHome()
	if err != nil {
		return "", false
	}
	cfg, err := loadShimConfig(svcHome)
	if err != nil {
		return "", false
	}
	if _, ok := lookupCommand(cfg.Commands, inv.Command); ok {
		return "", false
	}
	return inv.Command, true
}

// isToolingName reports argv0 names under which the Wails toolchain runs a
// build of this very main(): `wails build` generates bindings by compiling the
// app and executing it as "wailsbindings". That is not a shim invocation, and
// refusing it breaks binding generation on every dev machine that has a
// ~/.svc (CI has none, which is why release builds never hit it).
func isToolingName(name string) bool {
	return name == "wailsbindings"
}
