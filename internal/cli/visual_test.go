package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// visual trail: the stage of dir's task and the ⚑ count (active tasks with a proposal + agents blocked under a root).
func TestVisualTrail(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	root := filepath.Dir(dir)
	m := &fake.Mux{Agents: []mux.Agent{{Name: "a", Status: "blocked", Cwd: dir + "/api"},
		{Name: "b", Status: "blocked", Cwd: "/elsewhere"}, {Name: "c", Status: "idle", Cwd: dir}}}
	host.Mux = m
	t.Cleanup(func() { host.Mux = nil })
	ok(run("stage", "t1", "check"))
	if out := ok(run("visual", "trail")); !strings.Contains(out, tui.Amber+"● check") || !strings.HasSuffix(out, tui.Red+"⚑ 1"+tui.Reset) {
		t.Errorf("in t1: %q", out)
	}
	// a proposal on an active task counts; outside a task only the flag shows
	md, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	_ = os.WriteFile(filepath.Join(dir, "TASK.md"), append([]byte("---\nstatus: active\n---\n"), md...), 0o644)
	ok(run("ready", "t1", "ship", "--note", "done"))
	if out := ok(run("visual", "trail", root)); out != tui.Red+"⚑ 2"+tui.Reset {
		t.Errorf("outside a task: %q", out)
	}
	ok(run("stage", "t1", "paused", "--yes"))
	m.Agents = nil
	if out := ok(run("visual", "trail", dir)); out != tui.Dim+"▮ paused"+tui.Reset {
		t.Errorf("paused: %q", out)
	}
	if code, _, _ := run("visual", "sync"); code == 0 {
		t.Error("visual sync is the bash task's")
	}
}
