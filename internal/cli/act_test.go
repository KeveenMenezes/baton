package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/store"
)

// clockAt makes the fixture's clock stand still where the returned pointer says.
func clockAt(t *testing.T) *time.Time {
	t.Helper()
	at := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	host.Now = func() time.Time { return at }
	return &at
}

func TestActAdvance(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	clockAt(t)

	ok(run("stage", "t1", "build"))
	before := readFile(filepath.Join(dir, ".task"), "state.json")
	code, _, errw := run("act", "advance", "t1")
	if code == 0 || !strings.Contains(errw, "nothing to confirm") || readFile(filepath.Join(dir, ".task"), "state.json") != before {
		t.Errorf("nothing proposed: %d %q", code, errw)
	}

	ok(run("ready", "t1", "build", "--note", "plan: x", "--check", "yes: big"))
	ok(run("act", "advance", "t1"))
	if s := state(t, dir); s["stage"] != "build" || s["plan_approved"] != true || s["ready"] != nil {
		t.Errorf("the plan is not approved: %v", s)
	}
	if code, _, errw := run("act", "undo", "t1"); code == 0 || !strings.Contains(errw, "nothing to undo") {
		t.Errorf("the plan's approval was undone: %d %q", code, errw)
	}

	ok(run("ready", "t1", "ship"))
	_, _, errw = run("act", "advance", "t1")
	if s := state(t, dir); s["stage"] != "ship" || s["ready"] != nil || !strings.Contains(errw, "task act undo t1") {
		t.Errorf("the proposal is not confirmed: %v %q", s, errw)
	}

	if code, _, _ := run("act", "advance", "t1"); code == 0 {
		t.Error("ship with no merged PR advanced")
	}
	pr := `{"prs":[{"repo":"api","number":1,"state":"MERGED","merged":true,"comments":[]}],"fetched":1}`
	if err := os.WriteFile(filepath.Join(dir, ".task", "pr.json"), []byte(pr), 0o644); err != nil {
		t.Fatal(err)
	}
	ok(run("act", "advance", "t1"))
	if s := state(t, dir); s["stage"] != "done" {
		t.Errorf("a merged ship is not done: %v", s)
	}
}

// approve is the plan's gate alone: another proposal stays, and the message says how to confirm it.
func TestApproveKeepsAStageProposal(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	ok(run("stage", "t1", "build"))
	ok(run("ready", "t1", "ship"))
	before := readFile(filepath.Join(dir, ".task"), "state.json")
	code, _, errw := run("approve", "t1")
	if code == 0 || !strings.Contains(errw, "ship") || readFile(filepath.Join(dir, ".task"), "state.json") != before {
		t.Errorf("approve: %d %q", code, errw)
	}
}

func TestActStageAndUndo(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	at := clockAt(t)
	ok(run("stage", "t1", "build"))
	ok(run("ready", "t1", "ship", "--note", "n"))

	// an unusual step: at once, with no question
	host.Ask = func(string, io.Writer) bool { t.Error("asked"); return false }
	ok(run("act", "stage", "t1", "done"))
	if s := state(t, dir); s["stage"] != "done" || s["ready"] != nil {
		t.Errorf("not moved: %v", s)
	}
	*at = at.Add(59 * time.Second)
	ok(run("act", "undo", "t1"))
	s := state(t, dir)
	if r, _ := s["ready"].(map[string]any); s["stage"] != "build" || r == nil || r["next"] != "ship" {
		t.Errorf("not taken back: %v", s)
	}
	if code, _, errw := run("act", "undo", "t1"); code == 0 || !strings.Contains(errw, "nothing to undo") {
		t.Errorf("a second undo: %d %q", code, errw)
	}

	ok(run("act", "stage", "t1", "check"))
	*at = at.Add(61 * time.Second)
	if code, _, errw := run("act", "undo", "t1"); code == 0 || !strings.Contains(errw, "too late") || state(t, dir)["stage"] != "check" {
		t.Errorf("after the minute: %d %q", code, errw)
	}

	ok(run("act", "stage", "t1", "paused"))
	ok(run("ready", "t1", "build")) // someone moved it since
	if code, _, errw := run("act", "undo", "t1"); code == 0 || !strings.Contains(errw, "changed since") {
		t.Errorf("changed since: %d %q", code, errw)
	}
}

// ask goes to the implementer of the task, and says so when there is none.
func TestActAsk(t *testing.T) {
	_, run := fixture(t, nil)
	m := &fake.Mux{}
	host.Mux = m
	if _, out, errw := run("act", "ask", "t1"); !strings.Contains(out+errw, "no implementer running") {
		t.Errorf("without one: %q %q", out, errw)
	}
	m.Agents = []mux.Agent{{Name: agent.TaskName("t1", "", model.RoleImplementer), PaneID: "w1:p1", Status: "idle"}}
	must(t)(run("act", "ask", "t1"))
	if c := strings.Join(m.Calls, "\n"); !strings.Contains(c, "propose the stage") {
		t.Errorf("calls %q", c)
	}
}

// park is one key: paused at once, no question, and the undo brings the stage back.
func TestActParkAndUndo(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	clockAt(t)
	host.Mux = &fake.Mux{}
	host.Ask = func(string, io.Writer) bool { t.Error("asked"); return false }
	ok(run("stage", "t1", "build"))
	note := filepath.Join(dir, "TASK.md")
	if out := ok(run("act", "park", "t1")); !strings.Contains(out, "undo") || memory.FrontMatter(read(t, note), "parked") == "" {
		t.Errorf("park: %q\n%s", out, read(t, note))
	}
	if out := ok(run("act", "undo", "t1")); state(t, dir)["stage"] != "build" {
		t.Errorf("undo of the park: %q", out)
	}
	ok(run("act", "stage", "t1", "paused"))
	ok(run("act", "undo", "t1"))
	if s := state(t, dir); s["stage"] != "build" {
		t.Errorf("stage %v", s["stage"])
	}
}

// A task parked while it was not on screen: the undo takes the mark away and opens nothing.
func TestActUndoParkOffScreen(t *testing.T) {
	w := newLifeWorld(t, map[string]string{"TASK_TRACKER": "0"})
	ok := must(t)
	m := &fake.Mux{}
	host.Mux = m
	ok(w.run("new", "-", "off", "--repo", "api", "--no-open"))
	note := filepath.Join(w.root, "off", "TASK.md")
	ok(w.run("act", "park", "off"))
	if memory.FrontMatter(read(t, note), "parked") == "" {
		t.Fatal("not parked")
	}
	m.Calls = nil
	ok(w.run("act", "undo", "off"))
	if p := memory.FrontMatter(read(t, note), "parked"); p != "" {
		t.Errorf("still parked: %s", p)
	}
	if c := strings.Join(m.Calls, "\n"); strings.Contains(strings.ToLower(c), "create") {
		t.Errorf("the undo opened a screen: %s", c)
	}
}

// moveMeanwhile is a screen that moves the task again while the first move's effects still run.
type moveMeanwhile struct {
	*fake.Mux
	ready func() bool
	move  func()
}

func (m *moveMeanwhile) Snapshot(ctx context.Context) (mux.Snapshot, error) {
	if m.move != nil && m.ready() {
		f := m.move
		m.move = nil
		f()
	}
	return m.Mux.Snapshot(ctx)
}

// A slow move does not take the undo of the one made after it.
func TestActSlowMoveKeepsTheLaterUndo(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	at := clockAt(t)
	ok(run("stage", "t1", "build"))
	store.ClearUndo(dir)
	m := &moveMeanwhile{Mux: &fake.Mux{}, ready: func() bool {
		_, err := os.Stat(filepath.Join(dir, ".task", "undo.json"))
		return err == nil
	}}
	moved := false
	m.move = func() {
		moved = true
		*at = at.Add(time.Second)
		ok(run("act", "stage", "t1", "check"))
	}
	host.Mux = m
	ok(run("act", "park", "t1"))
	if !moved {
		t.Fatal("the second move did not run during the park")
	}
	if out := ok(run("act", "undo", "t1")); state(t, dir)["stage"] != "build" || !strings.Contains(out, "back to build") {
		t.Errorf("undo: %q, stage %v", out, state(t, dir)["stage"])
	}
}

func TestActUsage(t *testing.T) {
	_, run := fixture(t, nil)
	for _, a := range [][]string{{"act"}, {"act", "advance"}, {"act", "stage", "t1"}, {"act", "park", "t1", "now"}, {"act", "jump", "t1"}, {"act", "park", "t1", "--yes"}} {
		if code, _, errw := run(a...); code == 0 || !strings.Contains(errw, "act advance|stage|park|ask|undo") {
			t.Errorf("%v: %d %q", a, code, errw)
		}
	}
	if code, _, errw := run("act", "stage", "t1", "bogus"); code == 0 || !strings.Contains(errw, "bogus") {
		t.Errorf("bad stage: %d %q", code, errw)
	}
}
