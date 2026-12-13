package screen

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/mux/none"
)

// A task workspace under its old label and out of its group, one already right whose agent works, the epic's control
// workspace under its old long label: the dry run says where each goes; sync --names renames and regroups (the
// busy one too: a label changes nothing it runs) and reports the tokens and the group's WIP.
// Ported from the visual sync cases of tests/unit.sh (dotfiles).
func TestVisualSync(t *testing.T) {
	ctx := context.Background()
	m := &fake.Mux{
		Workspaces: []mux.Workspace{
			{ID: "w1", Label: "ENV · Environment"},
			{ID: "w2", Label: "8880 · migracao-plataforma · build"},
			{ID: "w3", Label: "9001 deploy", Group: "ENV"},
		},
		Agents: []mux.Agent{{PaneID: "p3", WorkspaceID: "w3", Name: "deploy-implementer", Status: "working"}},
	}
	var warns, infos []string
	d := &desk{}
	s := lifeService(m, d, &warns, &infos)
	ready := model.State{Stage: model.StageCheck, Ready: &model.Ready{Next: "ship"}}
	a := Task{ID: id, Dir: "/t/a", Notes: newNotes(ready), Epic: epic}
	b := Task{ID: "9001-deploy", Dir: "/t/b", Notes: newNotes(model.State{Stage: "weird"}), Epic: epic}
	c := Task{ID: "9002-off", Dir: "/t/c", Notes: newNotes(model.State{}), Epic: epic} // not on screen
	d.tasks = []Card{{Task: a}, {Task: b}, {Task: c}}

	plan, err := s.VisualPlan(ctx, []Task{a, b, c}, []Epic{epic})
	if err != nil {
		t.Fatal(err)
	}
	dry := strings.Join(s.VisualDry(ctx, plan, []Epic{epic}), "\n")
	for _, want := range []string{
		"live workspaces (workspaces layout):",
		`epic w1    "ENV · Environment" [] → "controller" [ENV]  role=epic`,
		`task w2    "8880 · migracao-plataforma · build" [] → "8880 migracao-plataforma" [ENV]  stage=check needs_you=ready`,
		`task w3    "9001 deploy" [ENV] unchanged  stage=none needs_you=-  (agents deploy-implementer:working: label only, untouched)`,
		`group "ENV"      wip=2/2 (clears wip_over)`,
	} {
		if !strings.Contains(dry, want) {
			t.Errorf("dry run lacks %q:\n%s", want, dry)
		}
	}
	if len(m.Calls) != 0 {
		t.Fatalf("the dry run changed the screen: %q", m.Calls)
	}

	if n := s.VisualSync(ctx, plan, []Epic{epic}, true); n != 2 {
		t.Errorf("renamed %d, want 2", n)
	}
	want := []string{
		"rename-workspace w1 controller", "group w1 ENV", "report w1 role=epic",
		"rename-workspace w2 8880 migracao-plataforma", "group w2 ENV", "report w2 stage=check needs_you=ready",
		"report w3 stage=none -needs_you",
		"report-group ENV wip=2/2 -wip_over",
	}
	if !reflect.DeepEqual(m.Calls, want) {
		t.Errorf("calls:\n%q\nwant\n%q", m.Calls, want)
	}
	if len(warns) != 0 {
		t.Errorf("warnings %q", warns)
	}

	// without --names, or in the tabs layout, only the tokens
	m.Calls = nil
	plan, _ = s.VisualPlan(ctx, []Task{a}, nil)
	s.Env.Layout = "tabs"
	s.VisualSync(ctx, plan, nil, true)
	if !reflect.DeepEqual(m.Calls, []string{"report w2 stage=check needs_you=ready"}) {
		t.Errorf("tabs layout: %q", m.Calls)
	}
}

// A rename the multiplexer refuses is a warning; the tokens are still reported.
func TestVisualSyncRenameFails(t *testing.T) {
	ctx := context.Background()
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w2", Label: "8880 · migracao-plataforma", Group: "ENV"}},
		Fail: map[string]error{"RenameWorkspace": mux.ErrNoScreen}}
	var warns, infos []string
	s := lifeService(m, &desk{}, &warns, &infos)
	a := Task{ID: id, Dir: "/t/a", Notes: newNotes(model.State{Stage: model.StageBuild}), Epic: epic}
	plan, _ := s.VisualPlan(ctx, []Task{a}, nil)
	if n := s.VisualSync(ctx, plan, nil, true); n != 0 {
		t.Errorf("renamed %d", n)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "could not rename w2") {
		t.Errorf("warnings %q", warns)
	}
	if !reflect.DeepEqual(m.Calls, []string{"report w2 stage=build -needs_you"}) {
		t.Errorf("calls %q", m.Calls)
	}
}

// Without a screen there is nothing live: an empty plan, and no group lines.
func TestVisualSyncNone(t *testing.T) {
	ctx := context.Background()
	var warns, infos []string
	s := lifeService(none.Mux{}, &desk{}, &warns, &infos)
	plan, err := s.VisualPlan(ctx, []Task{{ID: id, Notes: newNotes(model.State{}), Epic: epic}}, []Epic{epic})
	if err != nil || len(plan) != 0 {
		t.Fatalf("plan %v %v", plan, err)
	}
	if got := s.VisualDry(ctx, plan, []Epic{epic}); got[len(got)-1] != "groups: this multiplexer has no groups (skipped)" {
		t.Errorf("dry %q", got)
	}
	if n := s.VisualSync(ctx, plan, []Epic{epic}, true); n != 0 || len(warns) != 0 {
		t.Errorf("sync %d %q", n, warns)
	}
}
