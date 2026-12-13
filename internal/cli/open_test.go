package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/store"
)

// open, bg, run-tab, park and open again on an in-memory multiplexer: the task's own workspace in its epic's group.
func TestOpenParkOnScreen(t *testing.T) {
	dir, run := fixture(t, map[string]string{"BATON_EFFECTS_ONLY": "", "TASK_WIP_LIMIT": "3"})
	root := filepath.Dir(dir)
	if err := os.MkdirAll(filepath.Join(root, "_epics", "e1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "_epics", "e1", "EPIC.md"), []byte("---\nshort: ENV\ntitle: Environment\n---\n# e1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	md, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), append([]byte("---\ntitle: t1\nstage: build\nepic: e1\nparked: 2026-12-12 10:00\n---\n"), md...), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "ENV"}}}
	host.Mux = m
	ok := must(t)
	ok(run("open", "t1", "--no-agent"))
	if !m.Has("workspace t1 ENV") || !m.Has("rename-tab") {
		t.Fatalf("open: %q", m.Calls)
	}
	md, _ = os.ReadFile(filepath.Join(dir, "TASK.md"))
	if strings.Contains(string(md), "parked:") || !strings.Contains(string(md), "brought back up (unparked)") {
		t.Errorf("unpark\n%s", md)
	}
	_, out, _ := run("bg", "t1")
	if !strings.HasPrefix(out, "w") || !m.Has("tab ") {
		t.Errorf("bg = %q %q", out, m.Calls)
	}
	if _, out, _ := run("run-tab"); !strings.HasSuffix(out, "\trun\n") {
		t.Errorf("run-tab = %q", out)
	}
	// a process in the bg pane refuses the park; --force closes it
	m.Procs = map[string][]string{strings.TrimSpace(out): {"npm"}}
	if code, _, errw := run("park", "t1"); code != 1 || !strings.Contains(errw, "runs npm") || !strings.Contains(errw, "park --force") {
		t.Errorf("park refused = %d %s", code, errw)
	}
	errw := ok(run("park", "t1", "--force", "--reason", "switching"))
	md, _ = os.ReadFile(filepath.Join(dir, "TASK.md"))
	if !m.Has("close-workspace") || !strings.Contains(string(md), "\nparked: ") || !strings.Contains(string(md), "parked: switching") ||
		!strings.Contains(errw, "task open t1 brings it back") {
		t.Errorf("park: %q\n%s\n%s", m.Calls, md, errw)
	}
	// the agent: opens the task again and starts the reviewer in its own tab
	out = ok(run("agent", "t1", "rev"))
	if !strings.HasPrefix(out, "tt1-rev\n") || !m.Has("tab ") || !m.Has("start tt1-rev") {
		t.Errorf("agent = %q %q", out, m.Calls)
	}
	// the seam the close and epic commands use
	e, err := newEnv(os.Stdout, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := e.task("t1")
	m.Agents = []mux.Agent{{PaneID: "w9:p1", Session: "s1", Status: "working"}}
	if ps := e.placesOnScreen(r); len(ps) != 1 || ps[0].Kind != "workspace" {
		t.Errorf("places = %v", ps)
	}
	if b := e.busyOnScreen(r, true, selfPane()); len(b) != 0 {
		t.Errorf("busy = %q", b)
	}
	e.wipOnScreen(e.epicOf("e1"))
	if !m.Has("report-group ENV wip=1/3 -wip_over") {
		t.Errorf("wip: %q", m.Calls)
	}
	// close from the task's own workspace: that workspace is left to a detached __close-place, which closes it
	// after closeDelay, so the command is not killed mid-call (review f8)
	ps := e.placesOnScreen(r)
	var me string
	for _, p := range m.PaneList {
		if p.WorkspaceID == ps[0].ID {
			me = p.ID
		}
	}
	var spawned []string
	sl, sd := life, closeDelay
	t.Cleanup(func() { life, closeDelay = sl, sd })
	life.Spawn = func(_ string, args ...string) error { spawned = append(spawned, strings.Join(args, " ")); return nil }
	closeDelay = 0
	e.closeOnScreen(ps, me)
	if want := "__close-place workspace " + ps[0].ID; len(spawned) != 1 || spawned[0] != want || len(e.placesOnScreen(r)) != 1 {
		t.Fatalf("own workspace: spawned %q, want %q; %q", spawned, want, m.Calls)
	}
	ok(run(strings.Fields(spawned[0])...))
	if len(e.placesOnScreen(r)) != 0 {
		t.Errorf("closed: %q", m.Calls)
	}
	// the watch parks a task done upstream in Go (no bash task to run)
	ok(run("open", "t1", "--no-agent"))
	md, _ = os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(strings.Replace(string(md), "stage: build", "stage: done", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := (goSteps{e: e}).Autopark(context.Background()); !strings.Contains(out, "parked t1 (auto, done upstream)") {
		t.Errorf("watch autopark = %q (%q)", out, m.Calls)
	}
	if code, _, errw := run("agent", "t1", "boss"); code == 0 || !strings.Contains(errw, "unknown role") {
		t.Errorf("bad role = %d %s", code, errw)
	}
	// the epic's controller: in its control workspace, its session kept in the epic's note
	if out := ok(run("agent", "e1", "controller", "--focus")); !strings.HasPrefix(out, "ee1-ctl\n") || !m.Has("start ee1-ctl") {
		t.Errorf("controller = %q %q", out, m.Calls)
	}
	if epic, _ := os.ReadFile(filepath.Join(root, "_epics", "e1", "EPIC.md")); !strings.Contains(string(epic), "session_controller: ") {
		t.Errorf("no session in the epic's note\n%s", epic)
	}
	if errw := ok(run("epic", "open", "e1", "--agent", "--no-board")); !strings.Contains(errw, "controller: ee1-ctl") {
		t.Errorf("epic open --agent: %q", errw)
	}
	if code, _, errw := run("agent", "nope", "ctl"); code == 0 || !strings.Contains(errw, "epic not found") {
		t.Errorf("unknown epic = %d %s", code, errw)
	}
}

// doctor relayout: a dry run prints the plan, --apply runs it (the screen side is internal/screen's test).
func TestDoctorRelayout(t *testing.T) {
	dir, run := fixture(t, map[string]string{"BATON_EFFECTS_ONLY": ""})
	root := filepath.Dir(dir)
	if err := os.MkdirAll(filepath.Join(root, "_epics", "e1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "_epics", "e1", "EPIC.md"), []byte("---\nshort: ENV\ntitle: Environment\n---\n# e1\n\n## Log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	md, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), append([]byte("---\ntitle: t1\nstage: build\nepic: e1\n---\n"), md...), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &fake.Mux{}
	host.Mux = m
	ok := must(t)
	out := ok(run("doctor", "relayout", "e1"))
	if !strings.Contains(out, "layout: workspaces") || !strings.Contains(out, "off      t1  not on screen") ||
		!strings.Contains(out, "Dry run") || len(m.Calls) != 0 {
		t.Errorf("dry run:\n%s\n%q", out, m.Calls)
	}
	ok(run("doctor", "relayout", "e1", "--apply"))
	epic, _ := os.ReadFile(filepath.Join(root, "_epics", "e1", "EPIC.md"))
	if !m.Has("workspace controller ENV") || !strings.Contains(string(epic), "relayout to the workspaces layout") {
		t.Errorf("apply: %q\n%s", m.Calls, epic)
	}
	if code, _, _ := run("doctor", "relayout", "nope"); code == 0 {
		t.Error("an unknown epic")
	}
}

// open puts a task without an epic in the loose epic and writes it to the front matter (review f9).
func TestOpenWithoutEpicGoesLoose(t *testing.T) {
	dir, run := fixture(t, map[string]string{"BATON_EFFECTS_ONLY": ""})
	m := &fake.Mux{}
	host.Mux = m
	must(t)(run("open", "t1", "--no-agent"))
	md, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if !strings.Contains(string(md), "epic: 0-loose") || !store.Exists(filepath.Join(filepath.Dir(dir), "_epics", "0-loose", "EPIC.md")) {
		t.Errorf("loose epic\n%s\n%q", md, m.Calls)
	}
	if !m.Has("workspace t1 Loose") {
		t.Errorf("not in the loose epic's group: %q", m.Calls)
	}
}

// Ported from task_up (dotfiles task/layout.sh): an epic: naming an epic whose note is gone goes loose too (f10).
func TestOpenWithAGoneEpicGoesLoose(t *testing.T) {
	dir, run := fixture(t, map[string]string{"BATON_EFFECTS_ONLY": ""})
	md := strings.Replace(taskMD, "tags: [task]", "tags: [task]\nepic: 70-gone", 1)
	must0(t, os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(md), 0o644))
	m := &fake.Mux{}
	host.Mux = m
	must(t)(run("open", "t1", "--no-agent"))
	got, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if !strings.Contains(string(got), "epic: 0-loose") || strings.Contains(string(got), "70-gone") || !m.Has("workspace t1 Loose") {
		t.Errorf("gone epic: not moved to the loose one\n%s\n%q", got, m.Calls)
	}
}

// popupMux is a fake multiplexer with herdr's popup.
type popupMux struct {
	*fake.Mux
	closed int
}

func (p *popupMux) ClosePopup(context.Context) error { p.closed++; return nil }

// open from herdr's popup (TASK_IN_POPUP=1) closes it once the task is on screen; --no-focus, or outside a popup,
// leaves it. Ported from popup_close (dotfiles bin/task).
func TestOpenClosesThePopup(t *testing.T) {
	for _, c := range []struct {
		popup string
		args  []string
		want  int
	}{{"1", []string{"open", "t1", "--no-agent"}, 1}, {"1", []string{"open", "t1", "--no-agent", "--no-focus"}, 0},
		{"", []string{"open", "t1", "--no-agent"}, 0}} {
		_, run := fixture(t, map[string]string{"TASK_IN_POPUP": c.popup})
		m := &popupMux{Mux: &fake.Mux{}}
		host.Mux = m
		t.Cleanup(func() { host.Mux = nil })
		must(t)(run(c.args...))
		if m.closed != c.want {
			t.Errorf("%v with TASK_IN_POPUP=%q: closed %d, want %d", c.args, c.popup, m.closed, c.want)
		}
	}
}

// map add-node puts the map pane up in baton (the bash ran the map-pane effect before); an effect nobody runs is
// a warning, never dropped in silence.
func TestMapPaneOnScreen(t *testing.T) {
	_, run := fixture(t, map[string]string{"BATON_EFFECTS_ONLY": "", "BATON_EFFECTS": "", "TASK_CYCLE": "1"})
	m := &fake.Mux{}
	host.Mux = m
	ok := must(t)
	ok(run("open", "t1", "--no-agent"))
	errw := ok(run("map", "t1", "add-node", "api", "service", "The API"))
	mapPane := false
	for _, c := range m.Calls {
		mapPane = mapPane || strings.HasPrefix(c, "rename-pane ") && strings.HasSuffix(c, " map")
	}
	if !mapPane || strings.Contains(errw, "not run") {
		t.Errorf("map pane: %q %s", m.Calls, errw)
	}
}
