package board

import (
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

func fm(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// Ported from LABEL_JQ / task_label / task_wslabel (dotfiles task/lib.sh, bin/task).
func TestLabels(t *testing.T) {
	cases := []struct{ id, label, ws string }{
		{"218-bug-x", "218 · bug-x", "218 bug-x"},
		{"task-v2-core", "task-v2-core", "task-v2 core"},
		{"DuckStore.AWS-226-protecao", "DuckStore.AWS-226-protecao", "DuckStore.AWS-226 protecao"},
		{"loose", "loose", "loose"},
	}
	for _, c := range cases {
		if got := Label(c.id); got != c.label {
			t.Errorf("Label(%q) = %q, want %q", c.id, got, c.label)
		}
		if got := WSLabel(c.id); got != c.ws {
			t.Errorf("WSLabel(%q) = %q, want %q", c.id, got, c.ws)
		}
	}
}

// Ported from TASK_WS_JQ (dotfiles task/lib.sh): the old label, maybe with a stage suffix, or the new one.
func TestLabeled(t *testing.T) {
	cases := []struct {
		s, l string
		want bool
	}{
		{"218 · x", "218 · x", true},
		{"218 · x · build r2", "218 · x", true},
		{"218 · x · stage not set", "218 · x", true},
		{"218 · x · paused", "218 · x", true},
		{"218 · x · other", "218 · x", false},
		{"218 · xy", "218 · x", false},
	}
	for _, c := range cases {
		if got := Labeled(c.s, c.l); got != c.want {
			t.Errorf("Labeled(%q, %q) = %v", c.s, c.l, got)
		}
	}
}

// Ported from the needs part of cmd_status (dotfiles task/epic.sh).
func TestNeeds(t *testing.T) {
	cases := []struct {
		name   string
		st     model.State
		accept string
		want   string
	}{
		{"nothing", model.State{}, "", ""},
		{"plan", model.State{Ready: &model.Ready{Kind: "plan", Next: "build"}}, "", "approve plan"},
		{"plan check no", model.State{Ready: &model.Ready{Kind: "plan", Check: "no"}}, "", "approve plan (check no)"},
		{"ship all passing", model.State{Ready: &model.Ready{Next: "ship"}}, "3/3", "ship?"},
		{"ship pending", model.State{Ready: &model.Ready{Next: "ship"}}, "2/3", "ship? (acceptance 2/3)"},
		{"confirm", model.State{Ready: &model.Ready{Next: "check"}}, "", "confirm check"},
		{"confirm null", model.State{Ready: &model.Ready{}}, "", "confirm null"},
		{"env", model.State{EnvBlocked: []string{"vpn"}}, "", "blocked env"},
		{"merged", model.State{Stage: model.StageShip}, "", "PR merged → done"},
		{"not closed", model.State{Stage: model.StageDone}, "", "done but not closed"},
		{"both", model.State{Ready: &model.Ready{Next: "check"}, EnvBlocked: []string{"vpn"}}, "", "confirm check, blocked env"},
	}
	for _, c := range cases {
		if got := needs(Task{State: c.st, Accept: c.accept, Merged: c.name == "merged", NotClosed: c.name == "not closed"}); got != c.want {
			t.Errorf("%s: needs = %q, want %q", c.name, got, c.want)
		}
	}
}

// Ported from STATUS_COLUMN_JQ (dotfiles task/epic.sh).
func TestColumn(t *testing.T) {
	cases := []struct {
		name string
		r    StatusRow
		want string
	}{
		{"done status", StatusRow{Status: "done", Source: "azure", State: "Active"}, "done"},
		{"az closed", StatusRow{Source: "azure", State: "Closed"}, "done"},
		{"az removed", StatusRow{Source: "azure", State: "removed"}, "done"},
		{"az test", StatusRow{Source: "azure", State: "Test"}, "test"},
		{"az validating", StatusRow{Source: "azure", State: "Validating"}, "test"},
		{"az review", StatusRow{Source: "azure", State: "Code Review"}, "review"},
		{"az pr awaiting", StatusRow{Source: "azure", State: "Ready", PRs: []string{"#1 open · awaiting review"}}, "review"},
		{"az active", StatusRow{Source: "azure", State: "Active"}, "in progress"},
		{"az new", StatusRow{Source: "azure", State: "New"}, "planned"},
		{"gh closed", StatusRow{Source: "github", State: "CLOSED"}, "done"},
		{"gh merged", StatusRow{Source: "github", State: "OPEN", PRs: []string{"#2 merged"}}, "done"},
		{"gh qa", StatusRow{Source: "github", Labels: "bug,qa"}, "test"},
		{"gh not qa", StatusRow{Source: "github", Labels: "quality", Assignees: ""}, "planned"},
		{"gh review", StatusRow{Source: "github", PRs: []string{"#3 awaiting review"}}, "review"},
		{"gh draft", StatusRow{Source: "github", PRs: []string{"#3 open draft"}}, "in progress"},
		{"gh assignee", StatusRow{Source: "github", Assignees: "me"}, "in progress"},
	}
	for _, c := range cases {
		r := c.r
		r.Flags()
		if r.Column != c.want {
			t.Errorf("%s: column = %q, want %q", c.name, r.Column, c.want)
		}
	}
}

// Columns behaves as macOS `column -t -s $'\t'`: empty fields vanish, widths in characters.
func TestColumns(t *testing.T) {
	got := Columns([][]string{{"●", "", "id1", "-", "Title one"}, {"○", "ep", "longid2", "impl:idle", "T2"}})
	want := "●  id1  -        Title one\n○  ep   longid2  impl:idle  T2\n" // checked against macOS column
	if got != want {
		t.Errorf("Columns:\n%q\nwant\n%q", got, want)
	}
}

func snap() mux.Snapshot {
	return mux.Snapshot{
		Workspaces: []mux.Workspace{{ID: "w1", Label: "218 · bug-x · build r2"}, {ID: "w2", Label: "task-v2 core"}},
		Tabs:       []mux.Tab{{ID: "t9", Label: "task-v2-core", WorkspaceID: "w2", AgentStatus: "working"}},
		Agents:     []mux.Agent{{Session: "s-impl", Status: "idle"}, {Session: "s-test", Status: "working"}},
	}
}

func TestListRows(t *testing.T) {
	tasks := []Task{
		{ID: "task-v2-core", Space: "work", FM: fm(map[string]string{"epic": "env", "status": "active", "session_implementer": "s-impl", "session_tester": "s-test"}), Repos: []string{"baton"}},
		{ID: "218-bug-x", Space: "personal", FM: fm(map[string]string{"epic": "0-loose", "title": "Bug"})},
		{ID: "9-y", Space: "work", FM: fm(map[string]string{"epic": "env", "parked": "2026-12-01"})},
	}
	rows := List(tasks, snap())
	if rows[0].ID != "218-bug-x" || rows[1].ID != "9-y" || rows[2].ID != "task-v2-core" {
		t.Fatalf("order: %s %s %s", rows[0].ID, rows[1].ID, rows[2].ID)
	}
	if !rows[0].Open || *rows[0].Workspace != "w1" || rows[0].Tab != nil || rows[0].Repos == nil {
		t.Errorf("218 row: %+v", rows[0])
	}
	if c := rows[2]; !c.Open || *c.Tab != "t9" || *c.Workspace != "w2" || *c.Agents != "working" {
		t.Errorf("core row: %+v", c)
	}
	js, err := JSON(rows[2:])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, "\"roles\": {\n      \"implementer\": \"idle\",\n      \"tester\": \"working\",\n      \"reviewer\": null\n    },") {
		t.Errorf("roles JSON:\n%s", js)
	}
	txt := ListText(rows)
	want := "●  0-loose  218-bug-x     -                       Bug\n◌  env      9-y           -\n●  env      task-v2-core  impl:idle test:working\n"
	if txt != want {
		t.Errorf("ListText:\n%q\nwant\n%q", txt, want)
	}
}

func TestStatusRows(t *testing.T) {
	tasks := []Task{
		{ID: "218-bug-x", Space: "personal", Next: "fix it", Accept: "1/2", IdleS: 5,
			FM:    fm(map[string]string{"epic": "0-loose", "title": "Bug", "upstream_title": "Upstream bug", "ticket": "o/r#218", "status": "active"}),
			State: model.State{Stage: "build", Rounds: 2, Ready: &model.Ready{Next: "ship"}}},
		{ID: "task-v2-core", Space: "work", FM: fm(map[string]string{"epic": "env", "status": "ativa", "session_implementer": "s-impl"})},
	}
	rows := Status(tasks, snap())
	r := rows[0]
	if r.Title != "Upstream bug" || r.Source != "github" || *r.Stage != "build" || *r.Accept != "1/2" || r.Needs != "ship? (acceptance 1/2)" || !r.Open || r.Column != "planned" {
		t.Errorf("218 row: %+v", r)
	}
	c := rows[1]
	if c.Status != "active" || c.Stage != nil || c.Accept != nil || c.Source != "azure" {
		t.Errorf("core row: %+v", c)
	}
	js, _ := JSON(rows[1:])
	if !strings.Contains(js, "\"roles\": {\n      \"implementer\": \"idle\"\n    },") || strings.Contains(js, "wts") {
		t.Errorf("status JSON:\n%s", js)
	}
	g := Group(rows)
	if len(g) != 2 || g[0][0].Epic != "0-loose" {
		t.Fatalf("groups: %v", g)
	}
	if h := Header(g[0]); h != "\n"+cC+"▸ 0-loose"+cR+cD+"  (1 open)"+cR {
		t.Errorf("header %q", h)
	}
	l := r.Lines()
	if l[0] != "  "+cC+"●"+cR+" 218-bug-x  "+cD+"cycle build r2 · acceptance 1/2 passing"+cR {
		t.Errorf("line 0 %q", l[0])
	}
	if l[2] != "     next: fix it" {
		t.Errorf("line 2 %q", l[2])
	}
	if e := c.Lines(); e[0] != "  "+cC+"●"+cR+" task-v2-core  "+cD+"cycle not set"+cR+" "+cD+"impl:idle"+cR || e[2] != "     "+cY+"next: (empty — the note has no Next step)"+cR {
		t.Errorf("core lines %q", e)
	}
}
