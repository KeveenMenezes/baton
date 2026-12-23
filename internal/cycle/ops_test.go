package cycle

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Cases ported from cmd_stage / cmd_ready / cmd_approve / cycle_review_done (dotfiles task/cycle.sh) and the cycle
// assertions of dotfiles task/tests/unit.sh.

var at = time.Date(2026, 12, 12, 10, 0, 0, 0, time.FixedZone("-03", -3*3600))

func eff(e ...[]string) []Effect {
	out := make([]Effect, len(e))
	for i, x := range e {
		out[i] = x
	}
	return out
}

func TestSetStage(t *testing.T) {
	tests := []struct {
		name      string
		st        model.State
		to        model.Stage
		f         Facts
		rounds    int
		approved  bool
		phase     string
		log       []string
		effects   []Effect
		warnCount int
	}{
		{"first stage", model.State{}, model.StageBuild, Facts{}, 0, false, "",
			[]string{"stage: none → build"}, eff([]string{"relabel"}, []string{"roles", "", "build"}, []string{"exit", "build", "0"}), 0},
		{"to check keeps the plan", model.State{Stage: model.StageBuild, PlanApproved: true}, model.StageCheck, Facts{}, 0, true, "review",
			[]string{"stage: build → check"}, eff([]string{"relabel"}, []string{"roles", "build", "check"}, []string{"exit", "check", "0"}), 0},
		{"back from check: a round, plan kept", model.State{Stage: model.StageCheck, PlanApproved: true, CheckPhase: "test"}, model.StageBuild, Facts{}, 1, true, "",
			[]string{"stage: check → build"}, eff([]string{"relabel"}, []string{"roles", "check", "build"}, []string{"exit", "build", "0"}), 0},
		{"PR round needs the plan again", model.State{Stage: model.StageShip, PlanApproved: true, Rounds: 1}, model.StageBuild, Facts{}, 2, false, "",
			[]string{"stage: ship → build"}, eff([]string{"relabel"}, []string{"roles", "ship", "build"}, []string{"exit", "build", "0"}), 0},
		{"ship with failing criteria warns", model.State{Stage: model.StageCheck}, model.StageShip, Facts{Passing: 1, Total: 2}, 0, false, "",
			[]string{"stage: check → ship", "ship with acceptance 1/2 passing"}, eff([]string{"relabel"}, []string{"roles", "check", "ship"}, []string{"exit", "ship", "0"}), 1},
		{"a reopened task needs the plan again", model.State{Stage: model.StageDone, PlanApproved: true}, model.StageBuild, Facts{}, 0, false, "",
			[]string{"stage: done → build"}, eff([]string{"relabel"}, []string{"roles", "done", "build"}, []string{"exit", "build", "0"}), 0},
		{"check again: a fresh review", model.State{Stage: model.StageCheck, PlanApproved: true, CheckPhase: "test"}, model.StageCheck, Facts{}, 0, true, "review",
			nil, eff([]string{"relabel"}, []string{"roles", "check", "check"}, []string{"exit", "check", "0"}), 0},
		{"same stage: no log, no roles", model.State{Stage: model.StageBuild, PlanApproved: true}, model.StageBuild, Facts{}, 0, true, "",
			nil, eff([]string{"relabel"}, []string{"exit", "build", "0"}), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := SetStage(tt.st, "t1", tt.to, "user", false, tt.f, at)
			s := o.State
			if s.Stage != tt.to || s.Rounds != tt.rounds || s.PlanApproved != tt.approved || s.CheckPhase != tt.phase {
				t.Errorf("state: %+v", s)
			}
			if s.Ready != nil || len(s.EnvBlocked) != 0 || s.EnvBlocked == nil {
				t.Errorf("ready and env_blocked must be cleared: %+v", s)
			}
			last := s.StageLog[len(s.StageLog)-1]
			if last.Stage != tt.to || last.From != tt.st.Stage || last.By != "user" || last.At != "2026-12-12T10:00:00-0300" || last.TS != at.Unix() {
				t.Errorf("stage_log entry: %+v", last)
			}
			if !reflect.DeepEqual(o.Log, tt.log) || !reflect.DeepEqual(o.Effects, tt.effects) || len(o.Warnings) != tt.warnCount {
				t.Errorf("log %q effects %q warnings %q", o.Log, o.Effects, o.Warnings)
			}
		})
	}
}

func TestReady(t *testing.T) {
	approved := model.State{Stage: model.StageBuild, PlanApproved: true, Check: "yes"}
	tests := []struct {
		name    string
		st      model.State
		next    model.Stage
		note    string
		chk     string
		f       Facts
		stage   model.Stage
		log     []string
		kinds   []string
		message string
	}{
		{"plan", model.State{Stage: model.StageBuild}, model.StageBuild, "plan: x", "no", Facts{Prog: "task"}, model.StageBuild,
			[]string{"ready: plan: x — plan, check no (small), next build (waiting for the user)"}, []string{"relabel", "notify-ready"},
			"plan ready (check: no) — the user approves it (y in its cycle panel or hub)"},
		{"build done starts the check", approved, model.StageCheck, "done", "", Facts{Prog: "task"}, model.StageCheck,
			[]string{"ready: build done — done; the check starts", "stage: build → check"}, []string{"relabel", "roles", "exit"},
			"build done: the check started (reviewer, then tester)"},
		{"check no goes to ship", model.State{Stage: model.StageBuild, PlanApproved: true, Check: "no"}, model.StageCheck, "", "", Facts{Prog: "task", Passing: 0, Total: 1}, model.StageShip,
			[]string{"ready: build done; check skipped (plan: check no) → straight to ship", "stage: build → ship", "ship with acceptance 0/1 passing"},
			[]string{"relabel", "roles", "exit"}, "build done: check skipped (check: no) — now in ship"},
		{"plan not approved: a proposal", model.State{Stage: model.StageBuild}, model.StageCheck, "", "", Facts{Prog: "task"}, model.StageBuild,
			[]string{"ready: next check (waiting for the user)"}, []string{"relabel", "notify-ready"},
			"ready for check — the user confirms it (y in its cycle panel or hub)"},
		{"failed test: back to build", model.State{Stage: model.StageCheck, CheckPhase: "test", PlanApproved: true}, model.StageBuild, "repro: x", "", Facts{Prog: "task"}, model.StageBuild,
			[]string{"ready: back to build — repro: x", "stage: check → build"}, []string{"relabel", "roles", "exit", "say-implementer"},
			"back to build (round 1)"},
		{"ship proposal warns on criteria", model.State{Stage: model.StageCheck, CheckPhase: "test"}, model.StageShip, "", "", Facts{Prog: "task", Passing: 1, Total: 2}, model.StageCheck,
			[]string{"ready: next ship (waiting for the user)"}, []string{"relabel", "notify-ready"},
			"ready for ship (warning: acceptance 1/2 passing) — the user confirms it (y in its cycle panel or hub)"},
		{"review done, no blocking: tester", model.State{Stage: model.StageCheck, CheckPhase: "review"}, model.StageCheck, "review done", "", Facts{Prog: "task"}, model.StageCheck,
			[]string{"check: review done — review done; the tester starts"}, []string{"park-role", "start-tester"}, "review done"},
		{"review done, blocking: back to build", model.State{Stage: model.StageCheck, CheckPhase: "review", PlanApproved: true}, model.StageCheck, "", "", Facts{Prog: "task", Blocking: "[f1] a.go:3 nil"}, model.StageBuild,
			[]string{"check: blocking findings open → back to build", "stage: check → build"}, []string{"relabel", "roles", "exit"}, "review done"},
		{"the implementer's new commits: a fresh review", model.State{Stage: model.StageCheck, CheckPhase: "test", PlanApproved: true}, model.StageCheck, "fixed x", "", Facts{Role: model.RoleImplementer}, model.StageCheck,
			[]string{"ready: new commits during check — fixed x; a fresh review starts"}, []string{"relabel", "roles", "exit"},
			"a fresh review of the new commits starts by itself"},
		{"new commits during the review too", model.State{Stage: model.StageCheck, CheckPhase: "review", PlanApproved: true}, model.StageCheck, "", "", Facts{Role: model.RoleImplementer, Blocking: "[f1]"}, model.StageCheck,
			[]string{"ready: new commits during check; a fresh review starts"}, []string{"relabel", "roles", "exit"},
			"a fresh review of the new commits starts by itself"},
		{"the old review ends: the fresh one follows", model.State{Stage: model.StageCheck, CheckPhase: "review"}, model.StageCheck, "", "", Facts{Role: model.RoleReviewer, ReviewWaits: true}, model.StageCheck,
			[]string{"check: review of older commits done; a fresh review follows"}, []string{"roles"},
			"the code changed during the review: a fresh reviewer starts when you stop"},
		{"the tester's ship waits for the fresh review", model.State{Stage: model.StageCheck, CheckPhase: "review"}, model.StageShip, "", "", Facts{Role: model.RoleTester}, model.StageCheck,
			nil, nil, "not proposed: the code changed, a fresh review runs first (then the tester)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			why := ""
			if tt.chk != "" {
				why = "small"
			}
			o := Ready(tt.st, "t1", tt.next, tt.note, tt.chk, why, tt.f, at)
			var kinds []string
			for _, e := range o.Effects {
				kinds = append(kinds, e[0])
			}
			if o.State.Stage != tt.stage || !reflect.DeepEqual(o.Log, tt.log) || !reflect.DeepEqual(kinds, tt.kinds) || o.Message != tt.message {
				t.Errorf("stage %q\nlog %q\neffects %q\nmessage %q", o.State.Stage, o.Log, o.Effects, o.Message)
			}
		})
	}
}

func TestReadySameProposal(t *testing.T) {
	st := model.State{Stage: model.StageCheck, CheckPhase: "test"}
	o := Ready(st, "t1", model.StageShip, "all pass", "", "", Facts{}, at)
	o = Ready(o.State, "t1", model.StageShip, "all pass", "", "", Facts{}, at)
	if len(o.Log) != 0 || len(o.Effects) != 1 || o.State.Ready.Next != model.StageShip {
		t.Errorf("a repeated proposal only refreshes: %+v", o)
	}
}

func TestPlanCheckDecision(t *testing.T) {
	st := model.State{Stage: model.StageBuild}
	o := Ready(st, "t1", model.StageBuild, "plan", "no", "", Facts{}, at)
	if r := o.State.Ready; r.Kind != "plan" || r.Check != "no" || r.CheckWhy != "" {
		t.Fatalf("plan proposal: %+v", r)
	}
	c := SetCheck(o.State, "yes", "", "user")
	if c.State.Check != "yes" || *c.State.CheckWhy != "set by the user" || c.State.Ready.Check != "yes" || c.Log[0] != "check: yes — set by the user" {
		t.Fatalf("set check: %+v %q", c.State, c.Log)
	}
	a, err := Approve(o.State, "t1", "", "")
	if err != nil || a.State.Check != "no" || a.State.CheckWhy == nil || *a.State.CheckWhy != "" || !a.State.PlanApproved || a.State.Ready != nil {
		t.Fatalf("approve takes the plan's decision: %+v %v", a.State, err)
	}
	if a.Log[0] != "plan approved by the user (check: no)" || !reflect.DeepEqual(a.Effects, eff([]string{"relabel"}, []string{"brief", "implementer", "plan-approved"})) {
		t.Fatalf("approve: %q %q", a.Log, a.Effects)
	}
	a, _ = Approve(model.State{Stage: model.StageBuild}, "t1", "", "")
	if a.State.Check != "yes" || a.State.CheckWhy != nil {
		t.Fatalf("no decision anywhere: yes, why null: %+v", a.State)
	}
	a, _ = Approve(o.State, "t1", "yes", "")
	if *a.State.CheckWhy != "set by the user" {
		t.Fatalf("--check without why: %+v", a.State)
	}
	if _, err := Approve(model.State{Stage: model.StageCheck}, "8880-x", "", ""); err == nil || err.Error() != "8880 · x is not in build" {
		t.Fatalf("approve outside build: %v", err)
	}
}

func TestParseCheck(t *testing.T) {
	tests := []struct{ in, v, why string }{
		{"yes", "yes", ""}, {"No", "no", ""}, {"no: small change", "no", "small change"}, {" N o :x: y", "no", "x: y"},
	}
	for _, tt := range tests {
		v, why, err := ParseCheck(tt.in)
		if err != nil || v != tt.v || why != tt.why {
			t.Errorf("ParseCheck(%q) = %q %q %v", tt.in, v, why, err)
		}
	}
	if _, _, err := ParseCheck("maybe"); err == nil {
		t.Error("maybe must fail")
	}
}

func TestLabel(t *testing.T) {
	for in, want := range map[string]string{"8880-migracao": "8880 · migracao", "task-v2-core": "task-v2-core", "12-a-b": "12 · a-b"} {
		if got := Label(in); got != want {
			t.Errorf("Label(%q) = %q", in, got)
		}
	}
}

func TestNormalizeState(t *testing.T) {
	st := NormalizeState(model.State{Stage: "dev", StageLog: []model.Transition{{Stage: "review", From: "plan"}},
		Ready: &model.Ready{Next: "pr", From: "test"}})
	if st.Stage != model.StageBuild || st.StageLog[0].Stage != model.StageCheck || st.StageLog[0].From != model.StageBuild ||
		st.Ready.Next != model.StageShip || st.Ready.From != model.StageCheck {
		t.Errorf("%+v", st)
	}
}

func TestStageText(t *testing.T) {
	if got := StageText(model.State{}, "t1", "task"); got != "stage not set (task open t1 starts it in build)" {
		t.Error(got)
	}
	got := StageText(model.State{Stage: model.StageCheck, Ready: &model.Ready{Next: model.StageShip}}, "t1", "task")
	if got != "check · ready for ship (y in its cycle panel or hub)" {
		t.Error(got)
	}
}

func TestAccept(t *testing.T) {
	acc, id := AddCriterion(nil, "works", []string{"run it"})
	acc, id2 := AddCriterion(acc, "fast", nil)
	if id != "a1" || id2 != "a2" || acc[1].Steps == nil {
		t.Fatalf("%q %q %+v", id, id2, acc)
	}
	acc, line, msg, err := Verdict(acc, "t1", "a1", true, "ran it", "2026-12-12T10:00:00-0300")
	if err != nil || line != "acceptance: a1 passes (1/2) — ran it" || msg != "a1 passes · 1/2 passing" {
		t.Fatalf("%q %q %v", line, msg, err)
	}
	acc, _, _, _ = Verdict(acc, "t1", "a2", false, "", "x")
	want := "a1  ✓ pass  works\n      - run it\n      note: ran it\na2  ✗ fail  fast\n1/2 passing\n"
	if got := CriteriaText(acc); got != want {
		t.Errorf("list:\n%s", got)
	}
	acc, _ = RemoveCriterion(acc, "t1", "a1")
	if _, id3 := AddCriterion(acc, "again", nil); id3 != "a3" {
		t.Errorf("next id after a2 is a3, got %s", id3)
	}
	if _, _, _, err := Verdict(acc, "t1", "a9", true, "", ""); err == nil || err.Error() != "no criterion a9 (task accept t1 list)" {
		t.Error(err)
	}
}

func TestFindings(t *testing.T) {
	rev, id, err := AddFinding(nil, "blocking", "src/x.go:3", "nil deref", "abc1234")
	if err != nil || id != "f1" || rev[0].File != "src/x.go" || rev[0].Line != 3 {
		t.Fatalf("%+v %v", rev, err)
	}
	rev, _, _ = AddFinding(rev, "minor", "README.md", "typo", "")
	if got := BlockingText(rev); got != "[f1] src/x.go:3 nil deref" {
		t.Error(got)
	}
	if got := FindingsText(rev); got != "f1  blocking  open  src/x.go:3  nil deref\nf2  minor  open  README.md  typo\n" {
		t.Error(got)
	}
	rev, _ = SetFinding(rev, "f1", "fixed")
	if BlockingText(rev) != "" {
		t.Error("a fixed finding is not open")
	}
	if _, err := SetFinding(rev, "f9", "fixed"); err == nil || err.Error() != "no finding f9" {
		t.Error(err)
	}
	if _, _, err := AddFinding(rev, "major", "x", "y", ""); err == nil {
		t.Error("severity must be checked")
	}
}

func TestSummary(t *testing.T) {
	s := Snapshot{
		State: model.State{Stage: model.StageCheck, Rounds: 1, CheckPhase: "test", EnvBlocked: []string{"vpn down"}},
		Acc: []model.Criterion{{ID: "a1", Description: "works", Passes: true}, {ID: "a2", Description: strings.Repeat("é", 120), At: "x"},
			{ID: "a3", Description: "todo"}},
		Rev: []model.Finding{{ID: "f1", Severity: "blocking", File: "src/x.go", Line: 3, Summary: "nil deref", Status: "open"},
			{ID: "f2", Severity: "minor", File: "a", Summary: "b", Status: "fixed"}},
		PR: model.PRs{PRs: []model.PR{{Repo: "baton", Number: 4, State: "OPEN"}, {Repo: "x", Number: 1, Merged: true}}, Stale: true},
	}
	line := "stage check (round 1) · check: test · blocked: env (vpn down) · acceptance 1/3 · 1 open finding (1 blocking) · PR baton#4 open, x#1 merged (stale)"
	if got := s.Line(); got != line {
		t.Errorf("line:\n%s\n%s", got, line)
	}
	block := BlockStart + "\n- " + line + "\n- FAIL a2: " + strings.Repeat("é", 99) + "…\n- todo a3: todo\n- finding f1 blocking src/x.go:3: nil deref\n" + BlockEnd + "\n"
	if got := s.Block(); got != block {
		t.Errorf("block:\n%s", got)
	}
	if got := s.Brief(); !strings.HasPrefix(got, "Cycle now: "+line+". Acceptance criteria: a1 pass: works; a2 FAIL: ") ||
		!strings.HasSuffix(got, "; a3 todo: todo. Open findings: f1 blocking src/x.go:3: nil deref.") {
		t.Errorf("brief: %s", got)
	}
	plan := Snapshot{State: model.State{Stage: model.StageBuild, Ready: &model.Ready{Next: "build", Kind: "plan"}}}
	if got := plan.Line(); got != "stage build · plan not approved yet · waiting for the plan approval" {
		t.Error(got)
	}
}

func TestChangeMap(t *testing.T) {
	m := Map{}
	var err error
	for _, n := range []Node{{ID: "api", Kind: "api", Label: "API"}, {ID: "db", Kind: "data", Label: `the "db"`, Link: "http://x"}, {ID: "ui", Kind: "service", Label: "UI"}} {
		if m, err = m.AddNode(n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.AddNode(Node{ID: "api", Kind: "api"}); err == nil {
		t.Error("duplicate node")
	}
	if _, err := m.AddNode(Node{ID: "-x", Kind: "api"}); err == nil {
		t.Error("bad id")
	}
	m, _, _ = m.AddEdge("ui", "api")
	m, _, _ = m.AddEdge("api", "db")
	if _, _, err := m.AddEdge("db", "ui"); err == nil || !strings.Contains(err.Error(), "would make a cycle") {
		t.Errorf("cycle: %v", err)
	}
	if _, changed, _ := m.AddEdge("ui", "api"); changed {
		t.Error("an existing edge changes nothing")
	}
	m, _ = m.Set("db", "falhou")
	if got := m.OrderText(); got != "1. db [failed] the \"db\"\n2. api [blocked] API\n3. ui [blocked] UI\n" {
		t.Errorf("order:\n%s", got)
	}
	mer := m.Mermaid()
	for _, want := range []string{"flowchart LR\n", `  db["✗ the #quot;db#quot;"]:::failed`, "  ui --> api\n", `  click db "http://x"`, "  classDef blocked fill:#c678dd"} {
		if !strings.Contains(mer, want) {
			t.Errorf("mermaid lacks %q:\n%s", want, mer)
		}
	}
}

// A finished review leaves its commits as reviewed, whichever way it ends; one that did not finish leaves the last.
func TestReviewedCommits(t *testing.T) {
	at := time.Unix(1797990000, 0)
	for _, c := range []struct {
		name  string
		phase string
		next  model.Stage
		f     Facts
		want  string
	}{
		{"done", model.PhaseReview, model.StageCheck, Facts{Role: model.RoleReviewer}, "api@new"},
		{"blocking findings", model.PhaseReview, model.StageCheck, Facts{Role: model.RoleReviewer, Blocking: "[f1]"}, "api@new"},
		{"older commits", model.PhaseReview, model.StageCheck, Facts{Role: model.RoleReviewer, ReviewWaits: true}, "api@new"},
		{"reviewer sends it back", model.PhaseReview, model.StageBuild, Facts{Role: model.RoleReviewer}, "api@new"},
		{"implementer cuts it short", model.PhaseReview, model.StageCheck, Facts{Role: model.RoleImplementer}, "api@old"},
		{"back to build unfinished", model.PhaseReview, model.StageBuild, Facts{Role: model.RoleImplementer}, "api@old"},
	} {
		st := model.State{Stage: model.StageCheck, CheckPhase: c.phase, PlanApproved: true, Reviewing: "api@new", Reviewed: "api@old"}
		if o := Ready(st, "x", c.next, "", "", "", c.f, at); o.State.Reviewed != c.want {
			t.Errorf("%s: reviewed %q, want %q", c.name, o.State.Reviewed, c.want)
		}
	}
}
