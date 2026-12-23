package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/tui/proc"
)

// A screen's action runs this binary (host.Self; baton in PATH without one), with the name errors carry.
func TestActions(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "baton")
	if err := os.WriteFile(self, []byte("#!/bin/sh\necho \"$BATON_PROG\" \"$@\"\n[ \"$BATON_QUIET\" = 1 ] || echo loud\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := host
	t.Cleanup(func() { host = saved })
	host.Environ = func() []string { return []string{"PATH=/usr/bin:/bin"} }
	host.Self = func() (string, error) { return self, nil }
	e := &env{}
	e.Prog = "task"
	a := e.actionsWith("TASK_STAGE_BY=user")
	for _, args := range []string{"park t1", "stage t1 ship --yes", "cycle t1 --ask-stage", "visual sync"} {
		if out, err := a.Run(context.Background(), strings.Fields(args)...); err != nil || strings.TrimSpace(out) != "task "+args {
			t.Errorf("%s = %q %v", args, out, err)
		}
	}
	var b strings.Builder
	c := a.Interactive("open", "t1") // on the terminal: not quiet
	c.SetStdout(&b)
	if err := c.Run(); err != nil || b.String() != "task open t1\nloud\n" {
		t.Errorf("interactive: %q %v", b.String(), err)
	}
	host.Self = nil
	if got := e.actionsWith().(proc.Task).Bin; got != "baton" {
		t.Errorf("no Self: %q", got)
	}
}
