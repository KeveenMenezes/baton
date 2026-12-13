package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/tui/bashtask"
)

// A screen's action on a ported command runs this binary; the rest, and every one with TASK_BATON=0, the bash task.
func TestGoActions(t *testing.T) {
	dir := t.TempDir()
	script := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho "+name+" \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := goActions{bash: bashtask.Task{Bin: script("task")}, self: script("baton")}
	vars := map[string]string{}
	saved := host
	t.Cleanup(func() { host = saved })
	host.Getenv = func(k string) string { return vars[k] }
	ctx := context.Background()
	for args, want := range map[string]string{"park t1": "baton park t1", "autopark --dry-run": "baton autopark --dry-run", "relink a b": "baton relink a b", "issue-new --azure": "baton issue-new --azure", "approve t1": "baton approve t1", "stage t1 ship --yes": "baton stage t1 ship --yes", "cycle t1 --key s": "task cycle t1 --key s", "not-ported x": "task not-ported x"} {
		if out, err := a.Run(ctx, strings.Fields(args)...); err != nil || strings.TrimSpace(out) != want {
			t.Errorf("%s = %q %v", args, out, err)
		}
	}
	vars["TASK_BATON_EFFECTS"] = "bash" // the cycle's effects back to the bash: only its baton_cmd reads them
	if out, _ := a.Run(ctx, "approve", "t1"); strings.TrimSpace(out) != "task approve t1" {
		t.Errorf("TASK_BATON_EFFECTS=bash: %q", out)
	}
	vars["TASK_BATON"] = "0"
	if out, _ := a.Run(ctx, "park", "t1"); strings.TrimSpace(out) != "task park t1" {
		t.Errorf("TASK_BATON=0: %q", out)
	}
	// the screens take this binary from host.Self; without one (the tests' binary is not baton) all go to the bash
	host.Environ = func() []string { return nil }
	e := &env{}
	e.Prog = "task"
	host.Self = func() (string, error) { return "/bin/baton", nil }
	if got := e.actionsWith().(goActions).self; got != "/bin/baton" {
		t.Errorf("self = %q", got)
	}
	host.Self = nil
	if got := e.actionsWith().(goActions).self; got != "" {
		t.Errorf("no Self: %q", got)
	}
}
