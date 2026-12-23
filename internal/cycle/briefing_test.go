package cycle

import (
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Ported cases from cycle_briefing (dotfiles task/cycle.sh); the whole text is compared with the bash in
// dotfiles task/tests/baton-parity.sh (baton __briefing).
func TestBriefing(t *testing.T) {
	rev := []model.Finding{
		{ID: "f1", Severity: "blocking", File: "a.go", Line: 3, Summary: "nil map", Status: "open"},
		{ID: "f2", Severity: "minor", File: "b.go", Summary: "name", Status: "open"},
		{ID: "f3", Severity: "blocking", File: "c.go", Summary: "old", Status: "fixed"},
	}
	cases := []struct {
		name, what string
		s          Snapshot
		has        []string
	}{
		{"plan", "build", Snapshot{State: model.State{Stage: model.StageBuild}},
			[]string{"Task x, build. Your part: write the plan in TASK.md", "(gate 1). After the approval you code, test and document without asking again. Keep the first line", " Cycle now: stage build · plan not approved yet."}},
		{"back from check", "build", Snapshot{State: model.State{Stage: model.StageBuild, PlanApproved: true, Rounds: 2}, Rev: rev},
			[]string{"Task x, build (round 2). Your part: this round comes back from the check", "Fix what came back — these findings first: [f1] a.go:3 nil map (a failed test"}},
		{"back without findings", "build", Snapshot{State: model.State{Stage: model.StageBuild, PlanApproved: true}},
			[]string{"Fix what came back (a failed test"}},
		{"check no", "plan-approved", Snapshot{State: model.State{Stage: model.StageBuild, PlanApproved: true, Check: "no"}},
			[]string{"the user approved the plan, with check: no.", "straight to ship)."}},
		{"check yes", "plan-approved", Snapshot{State: model.State{Stage: model.StageBuild, PlanApproved: true}},
			[]string{"Your part: the user approved the plan. Now write", "a fresh reviewer, then the tester)."}},
		{"check", "check", Snapshot{State: model.State{Stage: model.StageCheck}}, []string{"Your part: fresh review, read-only."}},
		{"first review", "check", Snapshot{State: model.State{Stage: model.StageCheck, Reviewing: "api@abc1234"}}, []string{"Scope: the whole change (no review of it has finished yet)"}},
		{"delta review", "check", Snapshot{State: model.State{Stage: model.StageCheck, Reviewed: "api@abc1234 web@def5678"}, Rev: rev},
			[]string{"Your part: fresh review, read-only.", "Scope: a delta review. First verify every open finding", "git -C api diff abc1234; git -C web diff def5678 (after a rebase"}},
		{"test", "test", Snapshot{State: model.State{Stage: model.StageCheck}}, []string{"Task x, test. Your part: run every acceptance criterion"}},
		{"ship", "ship", Snapshot{State: model.State{Stage: model.StageShip}}, []string{"Your part: prepare the pull request"}},
	}
	for _, c := range cases {
		got := Briefing("x", c.what, c.s, "")
		for _, h := range c.has {
			if !strings.Contains(got, h) {
				t.Errorf("%s: no %q in\n%s", c.name, h, got)
			}
		}
	}
	if got := Briefing("x", "test", Snapshot{State: model.State{Stage: model.StageCheck}}, "Use the db tool."); !strings.Contains(got, "(back to build by itself). Use the db tool. Keep the first line") || strings.Contains(got, "Wiipo") {
		t.Errorf("extra:\n%s", got)
	}
	for what, r := range map[string]model.Role{"build": model.RoleImplementer, "plan-approved": model.RoleImplementer, "check": model.RoleReviewer, "test": model.RoleTester, "ship": model.RoleImplementer} {
		if BriefedRole(what) != r {
			t.Errorf("BriefedRole(%s) = %s", what, BriefedRole(what))
		}
	}
	if RoleOf(model.StageCheck) != model.RoleReviewer || RoleOf(model.StageShip) != model.RoleImplementer || RoleOf(model.StageDone) != "" {
		t.Error("RoleOf")
	}
}
