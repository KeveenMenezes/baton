package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

func writeState(t *testing.T, dir, json string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".task"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".task", "state.json"), []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Ported from cmd_preflight's cases (dotfiles task/tests/e2e.sh: blocked: env, then task preflight clears it).
func TestPreflight(t *testing.T) {
	dir, run := fixture(t, map[string]string{"TASK_PREFLIGHT_FAIL": "VPN off"})
	ok := must(t)
	writeState(t, dir, `{"stage":"check","check_phase":"test","env_blocked":["VPN off"]}`)
	if out := ok(run("preflight", ".", "--list")); out != "VPN off\n" {
		t.Errorf("--list: %q", out)
	}
	if out := ok(run("preflight", ".")); !strings.Contains(out, "blocked: VPN off\n") {
		t.Errorf("blocked: %q", out)
	}
	if e := effects(t, dir); len(e) != 1 || !strings.Contains(e[0], "start-tester") {
		t.Errorf("waiting: the tester's start is the bash's here: %v", e)
	}

	// all good, on screen: env_blocked emptied and the tester briefed, nothing handed back
	dir, run = fixture(t, map[string]string{"BATON_EFFECTS_ONLY": ""})
	writeState(t, dir, `{"stage":"check","check_phase":"test","env_blocked":["VPN off"]}`)
	m := &fake.Mux{
		Workspaces: []mux.Workspace{{ID: "w1", Label: "t1"}},
		TabList:    []mux.Tab{{ID: "w1:t1", Label: "dev", WorkspaceID: "w1"}},
		PaneList:   []mux.Pane{{ID: "w1:p1", TabID: "w1:t1", WorkspaceID: "w1", Label: "implementer"}},
	}
	host.Mux = m
	if out := ok(run("preflight", ".")); !strings.Contains(out, "preflight: all good") {
		t.Errorf("all good: %q", out)
	}
	if bl := state(t, dir)["env_blocked"]; bl == nil || len(bl.([]any)) != 0 {
		t.Errorf("env_blocked %v", bl)
	}
	if e := effects(t, dir); len(e) != 0 || !strings.Contains(strings.Join(m.Calls, "\n"), "| Task t1, test. Your part:") {
		t.Errorf("effects %v calls\n%s", e, strings.Join(m.Calls, "\n"))
	}

	// blocked from the checks: the Log tells how to go on
	host.Preflight = func(string) []string { return []string{"tunnel down"} }
	writeState(t, dir, `{"stage":"check","check_phase":"test","env_blocked":["x"]}`)
	ok(run("preflight", "."))
	if !strings.Contains(taskNote(t, dir), "check: blocked: env — tunnel down (the tester starts when it is fixed)") {
		t.Errorf("TASK.md\n%s", taskNote(t, dir))
	}

	// not waiting (build): only the report
	writeState(t, dir, `{"stage":"build"}`)
	m.Calls = nil
	ok(run("preflight", "."))
	if len(m.Calls) != 0 {
		t.Errorf("build: %v", m.Calls)
	}
}
