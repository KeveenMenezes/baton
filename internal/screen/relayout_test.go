package screen

import (
	"context"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// An epic in the tabs layout moved to workspaces: a task moves with its panes (the reviewer to review, the bg tab
// along), one done upstream parks, one with a working agent stays put, one off screen is left alone.
// Ported from the relayout cases of tests/e2e.sh (dotfiles).
func TestRelayout(t *testing.T) {
	ctx := context.Background()
	m := &fake.Mux{}
	var warns, infos []string
	d := &desk{}
	s := lifeService(m, d, &warns, &infos)
	s.Env.Panels, s.Env.Layout, s.Env.WIPLimit = false, "tabs", 9
	mk := func(id string, c Card) Task {
		n := newNotes(model.State{Stage: model.StageBuild})
		n.fields["session_reviewer"] = "u-" + id
		c.Task = Task{ID: id, Dir: "/t/" + id, Notes: n, Epic: epic}
		d.tasks = append(d.tasks, c)
		return c.Task
	}
	mv, done, work := mk("a1", Card{Next: "go"}), mk("b2", Card{Done: true, Next: "merged"}), mk("c3", Card{Next: "go"})
	mk("d4", Card{Next: "go"})
	for _, tk := range []Task{mv, done, work} {
		if _, _, err := s.Up(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}
	// a1: a reviewer pane beside the implementer and a bg tab; c3: its reviewer works
	snap, _ := m.Snapshot(ctx)
	a1, _ := tabIn(snap, snap.Workspaces[0].ID, "a1")
	impl := panesOf(m, a1)[0]
	rev, _ := m.Split(ctx, impl, "down", "/t/a1", 0)
	_ = m.RenamePane(ctx, rev, "reviewer")
	bgTab, bg, _ := m.CreateTab(ctx, snap.Workspaces[0].ID, "/t/a1", "a1 · bg")
	c3, _ := tabIn(snap, snap.Workspaces[0].ID, "c3")
	m.Agents = []mux.Agent{{PaneID: panesOf(m, c3)[0], Session: "u-c3", Status: "working"}}

	s.Env.Layout = "auto"
	plan, err := s.RelayoutPlan(ctx, epic)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range plan {
		got = append(got, p.Action+" "+p.ID)
	}
	if strings.Join(got, ",") != "control -,move a1,park b2,keep c3,off d4" {
		t.Fatalf("plan %q", plan)
	}
	if !strings.Contains(plan[0].Detail, `group "ENV"`) || !strings.Contains(plan[3].Detail, "reviewer is working") {
		t.Errorf("details %q", plan)
	}
	if err := s.Relayout(ctx, epic, plan); err != nil {
		t.Fatal(err)
	}
	snap, _ = m.Snapshot(ctx)
	var own mux.Workspace
	for _, w := range snap.Workspaces {
		if w.Label == "a1" {
			own = w
		}
	}
	if own.ID == "" || own.Group != "ENV" {
		t.Fatalf("a1's workspace: %+v", snap.Workspaces)
	}
	at := map[string]string{} // pane -> its tab's label
	for _, p := range m.PaneList {
		for _, tb := range m.TabList {
			if tb.ID == p.TabID && p.WorkspaceID == own.ID {
				at[p.ID] = tb.Label
			}
		}
	}
	if at[impl] != "dev" || at[rev] != "review" || at[bg] != "bg" || len(at) != 3 {
		t.Errorf("a1's panes %v (%q)", at, m.Calls)
	}
	for _, tb := range m.TabList {
		if tb.ID == a1 || tb.ID == bgTab {
			t.Errorf("the emptied tab %s stayed", tb.Label)
		}
	}
	if done.Notes.Field("parked") == "" {
		t.Errorf("b2 not parked: %q", m.Calls)
	}
	if _, _, _, ok := live(snap, work); !ok {
		t.Error("c3 closed")
	}
	if !m.Has("run ") || len(d.logs) != 1 || d.logs[0] != epic.ID+": relayout to the workspaces layout" {
		t.Errorf("hub, log: %q %q", m.Calls, d.logs)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "c3 kept where it is") {
		t.Errorf("warns %q", warns)
	}
}
