package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// The effects run on screen (an in-memory multiplexer here); only what baton does not run reaches BATON_EFFECTS.
func TestEffectsRunOnScreen(t *testing.T) {
	dir, run := fixture(t, map[string]string{"BATON_EFFECTS_ONLY": ""})
	m := &fake.Mux{
		Workspaces: []mux.Workspace{{ID: "w1", Label: "t1"}},
		TabList:    []mux.Tab{{ID: "w1:t1", Label: "dev", WorkspaceID: "w1"}},
		PaneList:   []mux.Pane{{ID: "w1:p1", TabID: "w1:t1", WorkspaceID: "w1", Label: "implementer"}},
	}
	host.Mux = m
	md, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), append([]byte("---\ntitle: t1\n---\n"), md...), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := must(t)
	ok(run("stage", ".", "build"))
	if e := effects(t, dir); len(e) != 0 {
		t.Errorf("handed back: %v", e)
	}
	if !m.Has("report w1 stage=build -needs_you") || !m.Has("start tt1-impl w1:p1 ") || !m.Has("prompt tt1-impl | Task t1, build. Your part: write the plan") {
		t.Errorf("calls\n%s", strings.Join(m.Calls, "\n"))
	}
	md, _ = os.ReadFile(filepath.Join(dir, "TASK.md"))
	if !regexp.MustCompile(`(?m)^session_implementer: [0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).Match(md) ||
		!strings.Contains(string(md), "cycle: build → implementer (tt1-impl) briefed") {
		t.Errorf("TASK.md\n%s", md)
	}
	// paused parks the task in baton: its workspace closes, the note says parked (task-v2-lifecycle)
	m.Calls = nil
	ok(run("stage", ".", "paused"))
	md, _ = os.ReadFile(filepath.Join(dir, "TASK.md"))
	if e := effects(t, dir); len(e) != 0 || !m.Has("close-workspace w1") || !regexp.MustCompile(`(?m)^parked: \d{4}-`).Match(md) {
		t.Errorf("paused: effects %v calls %v\n%s", e, m.Calls, md)
	}
	// BATON_MUX=none: the role's command and briefing are printed; status shows the agent once its hooks ran
	host.Mux = nil
	state := t.TempDir()
	dir, run = fixture(t, map[string]string{"BATON_EFFECTS_ONLY": "", "BATON_MUX": "none", "BATON_STATE_DIR": state})
	md, _ = os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), append([]byte("---\ntitle: t1\n---\n"), md...), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errw := run("stage", ".", "build")
	if code != 0 || len(effects(t, dir)) != 0 {
		t.Fatalf("none: %d %v %s", code, effects(t, dir), errw)
	}
	m2 := regexp.MustCompile(`# start tt1-impl in a terminal:\nsh -c '[^\n]*' sh \S+ tt1-impl claude .*--session-id (\S+)\n# paste into tt1-impl:\nTask t1, build\.`).FindStringSubmatch(errw)
	if m2 == nil {
		t.Fatalf("none printed\n%s", errw)
	}
	// no TASK_ROLES_DIR: the embedded roles, written out to the state folder
	if role := filepath.Join(state, "roles", "implementer.md"); !strings.Contains(errw, "--append-system-prompt-file "+role) {
		t.Errorf("role file not the embedded one written out\n%s", errw)
	} else if b, err := os.ReadFile(role); err != nil || !strings.Contains(string(b), "Role: task implementer") {
		t.Errorf("%s: %v\n%s", role, err, b)
	}
	host.Stdin = strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"` + m2[1] + `","cwd":"` + dir + `"}`)
	ok(run("hook", "agent-state"))
	if _, out, _ := run("list", "--all", "--json"); !strings.Contains(out, `"working"`) {
		t.Errorf("list after the hook\n%s", out)
	}
	// an agent waiting on the user overnight (its last hook 25 h ago) is still known, and not started again
	f := filepath.Join(agentstate.Dir(host.Getenv), m2[1]+".json")
	b, err := os.ReadFile(f)
	var en agentstate.Entry
	if err != nil || json.Unmarshal(b, &en) != nil {
		t.Fatalf("entry %s: %v", b, err)
	}
	en.Status, en.Updated = "idle", time.Now().Add(-25*time.Hour)
	b, _ = json.Marshal(en)
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := run("list", "--all", "--json"); !strings.Contains(out, `"implementer": "idle"`) {
		t.Errorf("list with a 25h-old agent\n%s", out)
	}
}
