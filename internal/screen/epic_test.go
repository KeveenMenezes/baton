package screen

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// epic open makes the control workspace once (the controller in the epic's group), focuses its control tab, and
// says where it is to epic list. Ported from epic_open / epic_workspace / epic_list (dotfiles task/epic.sh).
func TestEpicOpenPlace(t *testing.T) {
	ctx := context.Background()
	m := &fake.Mux{}
	var warns, infos []string
	s := lifeService(m, &desk{}, &warns, &infos)
	if ws, _ := s.EpicPlace(ctx, epic); ws != "" {
		t.Fatalf("off screen: %q", ws)
	}
	if err := s.EpicOpen(ctx, epic, true, false); err != nil {
		t.Fatal(err)
	}
	if err := s.EpicOpen(ctx, epic, false, false); err != nil {
		t.Fatal(err)
	}
	snap, _ := m.Snapshot(ctx)
	if len(snap.Workspaces) != 1 || snap.Workspaces[0].Label != "controller" || snap.Workspaces[0].Group != "ENV" {
		t.Fatalf("workspaces %+v", snap.Workspaces)
	}
	ws := snap.Workspaces[0].ID
	tab, _ := tabIn(snap, ws, "control")
	if !contains(m.Calls, "focus "+ws+" "+tab+" ") {
		t.Errorf("calls %q", m.Calls)
	}
	m.Agents = []mux.Agent{{WorkspaceID: ws, Status: "idle"}}
	if got, _ := s.EpicPlace(ctx, epic); got != ws {
		t.Errorf("EpicPlace = %q, want %q", got, ws)
	}
}

// epic close is refused while an agent of its workspace works or is blocked; idle ones do not stop it, and
// nothing on screen is no error. Ported from epic_close (dotfiles task/epic.sh).
func TestEpicClose(t *testing.T) {
	ctx := context.Background()
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "ENV"}, {ID: "w2", Label: "other"}}}
	m.Agents = []mux.Agent{{WorkspaceID: "w1", Name: "ctl", Status: "working"}, {WorkspaceID: "w2", Name: "x", Status: "blocked"}}
	var warns, infos []string
	s := lifeService(m, &desk{}, &warns, &infos)
	busy, err := s.EpicClose(ctx, epic)
	if err != nil || !reflect.DeepEqual(busy, []string{"ctl"}) || len(m.Workspaces) != 2 {
		t.Fatalf("busy %q %v %+v", busy, err, m.Workspaces)
	}
	m.Agents[0].Status = "idle"
	if busy, err := s.EpicClose(ctx, epic); err != nil || busy != nil || len(m.Workspaces) != 1 || m.Workspaces[0].ID != "w2" {
		t.Fatalf("close: %q %v %+v", busy, err, m.Workspaces)
	}
	if busy, err := s.EpicClose(ctx, epic); err != nil || busy != nil {
		t.Errorf("again: %q %v", busy, err)
	}
}

// task move: a task with its own workspace goes to the new epic's group (both WIP tokens refreshed); one in a tab
// of the old epic stays there until it is opened again; one off screen says nothing. Ported from cmd_move.
func TestMove(t *testing.T) {
	ctx := context.Background()
	other := Epic{ID: "261210-other", Dir: "/o", Label: "OTH · Other", Short: "OTH"}
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "ENV"}}}
	var warns, infos []string
	s := lifeService(m, &desk{}, &warns, &infos)
	s.Env.Panels = false
	tk := task(newNotes(model.State{Stage: model.StageBuild}))
	if msg := s.Move(ctx, tk, epic, other); msg != "" {
		t.Fatalf("off screen: %q", msg)
	}
	if _, _, err := s.Up(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if msg := s.Move(ctx, tk, epic, other); !strings.Contains(msg, "workspace now in OTH") {
		t.Fatalf("move: %q", msg)
	}
	if !contains(m.Calls, "report-group OTH wip=") || !contains(m.Calls, "report-group ENV wip=") {
		t.Errorf("wip tokens: %q", m.Calls)
	}

	m2 := &fake.Mux{NoGroups: true}
	s2 := lifeService(m2, &desk{}, &warns, &infos)
	s2.Env.Panels = false
	if _, _, err := s2.Up(ctx, tk); err != nil {
		t.Fatal(err)
	}
	if msg := s2.Move(ctx, tk, epic, other); !strings.Contains(msg, "stays where it is") {
		t.Errorf("tabs: %q", msg)
	}
}

// relink --rename: the roles whose agents run now, by the session ids of the note. Ported from cmd_relink.
func TestRunning(t *testing.T) {
	n := newNotes(model.State{Stage: model.StageBuild})
	n.fields["session_implementer"], n.fields["session_reviewer"], n.fields["session_tester"] = "u1", "u2", "u3"
	m := &fake.Mux{Agents: []mux.Agent{{Session: "u1", Status: "idle"}, {Session: "u3", Status: "done"}}}
	var warns, infos []string
	s := lifeService(m, &desk{}, &warns, &infos)
	if got := s.Running(context.Background(), task(n)); !reflect.DeepEqual(got, []string{"implementer", "tester"}) {
		t.Errorf("Running = %q", got)
	}
}

func contains(calls []string, prefix string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// the epic's controller: started once in the control tab's pane labeled controller, named after the epic's ref
// (or its id), with the epic's label as the session's title and its vault folder added; a second call finds it by
// its session. Ported from role_up epic … controller (dotfiles task/epic.sh).
func TestController(t *testing.T) {
	ctx := context.Background()
	m := &fake.Mux{}
	var warns, infos []string
	s := lifeService(m, &desk{}, &warns, &infos)
	n := newNotes(model.State{})
	name, err := s.Controller(ctx, epic, n, "/vault/261206-environment", "-", true)
	if err != nil || name != "e261206-environment-ctl" {
		t.Fatalf("Controller = %q, %v", name, err)
	}
	if n.fields["session_controller"] != "uuid-1" {
		t.Errorf("session %q", n.fields["session_controller"])
	}
	snap, _ := m.Snapshot(ctx)
	ws := snap.Workspaces[0].ID
	tab, _ := tabIn(snap, ws, "control")
	var start string
	for _, c := range m.Calls {
		if strings.HasPrefix(c, "start ") {
			start = c
		}
	}
	for _, want := range []string{"e261206-environment-ctl", "ENV · Environment · controller", "--add-dir /vault/261206-environment", "--session-id uuid-1"} {
		if !strings.Contains(start, want) {
			t.Errorf("start %q lacks %q", start, want)
		}
	}
	if !contains(m.Calls, "focus "+ws+" "+tab+" ") {
		t.Errorf("not focused: %q", m.Calls)
	}
	before := len(m.Agents)
	if name, err := s.Controller(ctx, epic, n, "/vault/261206-environment", "acme/infra#7", false); err != nil || name != "einfra-7-ctl" || len(m.Agents) != before {
		t.Errorf("again: %q %v, agents %d → %d", name, err, before, len(m.Agents))
	}
}
