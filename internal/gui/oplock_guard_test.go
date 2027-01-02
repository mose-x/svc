package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// mutatingBindings are the App methods that change SVC-owned state. Every one
// must take the operation lock through withOpLock, or a window action can race
// a terminal command on config.json, shims.json and the version tree. The
// list mirrors the CLI's withOpLock call sites; CancelInstall is absent on
// purpose (it must reach an install that holds the lock).
var mutatingBindings = []string{
	"SaveSettings", "SaveGithubToken", "SaveEndpoints",
	"UninstallVersion", "CleanTmpCache", "CleanInactiveVersions", "MigrateInstallPath",
	"ApplyUpdate", "RollbackUpdate",
	"InstallPackageManager", "UpdatePackageManager", "SetNpmRegistry",
	"InstallGlobalPackage", "UninstallGlobalPackage", "UpdateGlobalPackage",
	"InstallSdk", "SwitchVersion",
	"ImportLocalSdk", "ImportSdk", "ImportPathSdk",
	"AddProject", "RemoveProject", "PruneProjects", "SetProjectPin", "UnsetProjectPin",
}

func TestEveryMutatingBindingTakesTheOpLock(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join("app.go"), nil, 0)
	if err != nil {
		// app.go sits next to this test; parse from the package dir.
		raw, rerr := os.ReadFile("app.go")
		if rerr != nil {
			t.Fatal(rerr)
		}
		file, err = parser.ParseFile(fset, "app.go", raw, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	locked := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil {
			continue
		}
		locked[fn.Name.Name] = callsWithOpLock(fn)
	}
	for _, name := range mutatingBindings {
		if !locked[name] {
			t.Errorf("App.%s mutates SVC state without withOpLock; a window action can race a terminal command", name)
		}
	}
	// And the cancel path must stay lock-free, or it deadlocks against the
	// install it is trying to cancel.
	if fn, ok := findFunc(file, "CancelInstall"); ok && callsWithOpLock(fn) {
		t.Error("CancelInstall takes the op lock; it must stay able to reach an install that holds it")
	}
}

func findFunc(file *ast.File, name string) (*ast.FuncDecl, bool) {
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == name {
			return fn, true
		}
	}
	return nil, false
}

func callsWithOpLock(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "withOpLock" {
			found = true
		}
		return true
	})
	return found
}
