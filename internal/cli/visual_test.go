package cli

import (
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
	// a proposal on an active task counts (the fixture's front matter says status: active); outside a task only the flag shows
	ok(run("ready", "t1", "ship", "--note", "done"))
	if out := ok(run("visual", "trail", root)); out != tui.Red+"⚑ 2"+tui.Reset {
		t.Errorf("outside a task: %q", out)
	}
	ok(run("stage", "t1", "paused", "--yes"))
	m.Agents = nil
	if out := ok(run("visual", "trail", dir)); out != tui.Dim+"▮ paused"+tui.Reset {
		t.Errorf("paused: %q", out)
	}
	if code, _, _ := run("visual", "sync", "--bogus"); code == 0 {
		t.Error("visual sync takes an unknown option")
	}
}

// visual sync: the dry run lists the task's workspace and where it goes; --names renames it and reports its tokens;
// visual report reports one task's.
func TestVisualSync(t *testing.T) {
	_, run := fixture(t, nil)
	ok := must(t)
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "t1 · build"}}}
	host.Mux = m
	t.Cleanup(func() { host.Mux = nil })
	ok(run("stage", "t1", "build"))
	m.Calls = nil
	if out := ok(run("visual", "sync", "--dry-run")); !strings.Contains(out, `task w1    "t1 · build" [] → "t1" []  stage=build needs_you=-`) {
		t.Errorf("dry run: %q", out)
	}
	if len(m.Calls) != 0 {
		t.Errorf("the dry run changed the screen: %q", m.Calls)
	}
	_, _, errs := run("visual", "sync", "--names")
	if !strings.Contains(errs, "1 workspace(s) renamed") || !strings.Contains(strings.Join(m.Calls, ","), "rename-workspace w1 t1,report w1 stage=build -needs_you") {
		t.Errorf("sync --names: %q %q", errs, m.Calls)
	}
	m.Calls = nil
	ok(run("visual", "report", "t1"))
	if strings.Join(m.Calls, ",") != "report w1 stage=build -needs_you" {
		t.Errorf("report: %q", m.Calls)
	}
}
