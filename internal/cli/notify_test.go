package cli

import "testing"

// TestExecuteNotifiesStateChange pins the cross-process seam: every settled
// invocation tells the caller once, so main can bump state.rev for the GUI.
func TestExecuteNotifiesStateChange(t *testing.T) {
	calls := 0
	s := newStreams()
	code := Execute(ExecuteInput{
		Args:              []string{"--help"},
		Catalogs:          shippedCatalogs(t),
		Stdin:             s.stdin,
		Stdout:            s.stdout,
		Stderr:            s.stderr,
		OpenHome:          closedHome(t),
		Env:               &Environment{EnvLang: "en"},
		NotifyStateChange: func() { calls++ },
	})
	if code != ExitOK {
		t.Fatalf("help exited %d", code)
	}
	if calls != 1 {
		t.Errorf("NotifyStateChange called %d times, want 1", calls)
	}
}
