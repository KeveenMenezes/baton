package screen

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent/claude"
	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/config"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/mux/none"
)

type notes struct {
	fields   map[string]string
	logs     []string
	sessions map[string]bool
	snap     cycle.Snapshot
	blocked  []string
	waits    bool
	giving   string
}

func (n *notes) Field(k string) string { return n.fields[k] }
func (n *notes) SetField(k, v string) error {
	n.fields[k] = v
	return nil
}
func (n *notes) DelField(k string) error {
	delete(n.fields, k)
	return nil
}
func (n *notes) Log(l string)                { n.logs = append(n.logs, l) }
func (n *notes) SessionExists(u string) bool { return n.sessions[u] }
func (n *notes) Cycle() cycle.Snapshot       { return n.snap }
func (n *notes) ReviewWaits(on bool) bool {
	first := on && !n.waits
	n.waits = on
	return first
}
func (n *notes) SetEnvBlocked(p []string) error {
	n.blocked = append([]string{}, p...)
	return nil
}
func (n *notes) Heads() string { return "api@abc1234" }
func (n *notes) SetReviewing(h string) error {
	n.giving = h
	return nil
}
func newNotes(st model.State) *notes {
	return &notes{fields: map[string]string{}, sessions: map[string]bool{}, snap: cycle.Snapshot{State: st}}
}
func eff(kind string, a ...string) cycle.Effect { return append(cycle.Effect{kind}, a...) }

const id = "8880-migracao-plataforma"

// open is a task already on screen (its own workspace "8880 migracao-plataforma", tab dev, the implementer's pane).
func open() *fake.Mux {
	return &fake.Mux{
		Workspaces: []mux.Workspace{{ID: "w1", Label: "other"}, {ID: "w2", Label: "8880 migracao-plataforma"}},
		TabList:    []mux.Tab{{ID: "w2:t1", Label: "dev", WorkspaceID: "w2"}},
		PaneList:   []mux.Pane{{ID: "w2:p1", TabID: "w2:t1", WorkspaceID: "w2", Label: "implementer"}, {ID: "w2:p2", TabID: "w2:t1", WorkspaceID: "w2", Label: "cycle"}},
	}
}

func service(m mux.Mux, warns *[]string) *Service {
	n := 0
	return &Service{
		Mux: m, Runtime: claude.Runtime{}, Roles: true,
		Env:   config.Screen{Notify: true, Visual: true, RolesDir: "/r", AgentKind: "claude", Model: map[string]string{}, Effort: map[string]string{}, Window1M: map[string]bool{}},
		Warn:  func(s string) { *warns = append(*warns, s) },
		NewID: func() string { n++; return "uuid-" + string(rune('0'+n)) },
		Sleep: func(time.Duration) {},
	}
}

func TestSimpleEffects(t *testing.T) {
	m, warns := open(), []string{}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageCheck, Ready: &model.Ready{Next: "ship"}})
	m.Agents = []mux.Agent{{PaneID: "w2:p1", Name: "t8880-migracao-plataforma-impl", Status: "idle"}}
	rest := s.Run(context.Background(), Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{
		eff("relabel"), eff("notify-ready", "check", "plan"), eff("notify-ready", "ship", "stage"), eff("say-implementer", "hello"),
	})
	want := []string{
		"report w2 stage=check needs_you=ready",
		"notify 8880 ready: plan | 8880 migracao-plataforma — y in its cycle panel or hub | request",
		"notify 8880 ready: ship | 8880 migracao-plataforma — y in its cycle panel or hub | request",
		"prompt t8880-migracao-plataforma-impl | hello",
	}
	if rest != nil || !reflect.DeepEqual(m.Calls, want) || len(warns) != 0 {
		t.Errorf("rest %v warns %v calls\n%s", rest, warns, strings.Join(m.Calls, "\n"))
	}
}

func TestRelabelWithoutWorkspaceOrVisual(t *testing.T) {
	m, warns := &fake.Mux{}, []string{}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageBuild})
	if rest := s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{eff("relabel")}); rest != nil || len(m.Calls) != 0 {
		t.Errorf("no workspace: rest %v calls %v", rest, m.Calls)
	}
	m = open()
	s = service(m, &warns)
	s.Env.Visual, s.Env.Notify = false, false
	s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{eff("relabel"), eff("notify-ready", "check", "stage")})
	if len(m.Calls) != 0 {
		t.Errorf("TASK_VISUAL=0 TASK_NOTIFY=0: %v", m.Calls)
	}
	m = open()
	s = service(m, &warns)
	s.Run(context.Background(), Task{ID: id, Notes: newNotes(model.State{Stage: "discarded"})}, []cycle.Effect{eff("relabel")})
	if !reflect.DeepEqual(m.Calls, []string{"report w2 stage=none -needs_you"}) {
		t.Errorf("an exit: %v", m.Calls)
	}
}

func TestHandBack(t *testing.T) {
	m, warns := open(), []string{}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageDone})
	if rest := s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{eff("exit", "build", "0")}); rest != nil {
		t.Errorf("exit to a working stage does nothing: %v", rest)
	}
	effs := []cycle.Effect{eff("relabel"), eff("exit", "done", "0"), eff("notify-ready", "x", "stage")}
	if rest := s.Run(context.Background(), Task{ID: id, Notes: n}, effs); !reflect.DeepEqual(rest, effs[1:]) {
		t.Errorf("exit and after: %v", rest)
	}
	if len(m.Calls) != 1 {
		t.Errorf("only the relabel ran: %v", m.Calls)
	}
	s.Env.Record = true
	if rest := s.Run(context.Background(), Task{ID: id, Notes: n}, effs); !reflect.DeepEqual(rest, effs) {
		t.Errorf("Record (BATON_EFFECTS_ONLY=1): %v", rest)
	}
	// no Desk: the role effect goes back to the caller
	s = service(&fake.Mux{}, &warns)
	effs = []cycle.Effect{eff("roles", "build", "check"), eff("relabel")}
	if rest := s.Run(context.Background(), Task{ID: id, Notes: newNotes(model.State{Stage: "check"})}, effs); !reflect.DeepEqual(rest, effs) {
		t.Errorf("not open: %v", rest)
	}
}

func TestStartTester(t *testing.T) {
	ctx := context.Background()
	// blocked: env — the problems are kept and logged, the tester waits
	m, warns := open(), []string{}
	s := service(m, &warns)
	s.Prog = "task"
	s.Preflight = func(context.Context, Task) []string { return []string{"VPN off", "tunnel down"} }
	n := newNotes(model.State{Stage: model.StageCheck, CheckPhase: "test"})
	if rest := s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("start-tester"), eff("relabel")}); rest != nil {
		t.Fatalf("rest %v", rest)
	}
	if !reflect.DeepEqual(n.blocked, []string{"VPN off", "tunnel down"}) ||
		!reflect.DeepEqual(n.logs, []string{"check: blocked: env — VPN off;tunnel down (the tester starts when it is fixed)"}) ||
		len(m.Calls) != 1 || !strings.HasPrefix(m.Calls[0], "report ") {
		t.Errorf("blocked %v logs %v calls %v", n.blocked, n.logs, m.Calls)
	}
	// all good: env_blocked emptied, the tester briefed for the test
	s.Preflight = nil
	n = newNotes(model.State{Stage: model.StageCheck, CheckPhase: "test", EnvBlocked: []string{"VPN off"}})
	m.Calls = nil
	s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("start-tester")})
	if n.blocked == nil || len(n.blocked) != 0 || len(m.Calls) == 0 || !strings.Contains(strings.Join(m.Calls, "\n"), "| Task "+id+", test. Your part: run every acceptance criterion") {
		t.Errorf("blocked %v calls\n%s", n.blocked, strings.Join(m.Calls, "\n"))
	}
	// not on screen: the preflight ran here, the briefing goes back (not the preflight again)
	s = service(&fake.Mux{}, &warns)
	n = newNotes(model.State{Stage: model.StageCheck, CheckPhase: "test"})
	rest := s.Run(ctx, Task{ID: id, Notes: n}, []cycle.Effect{eff("start-tester"), eff("relabel")})
	if !reflect.DeepEqual(rest, []cycle.Effect{eff("brief", "tester", "test"), eff("relabel")}) || n.blocked == nil {
		t.Errorf("rest %v blocked %v", rest, n.blocked)
	}
	// roles off: the preflight still runs, no briefing
	s.Roles = false
	if rest := s.Run(ctx, Task{ID: id, Notes: n}, []cycle.Effect{eff("start-tester")}); rest != nil {
		t.Errorf("roles off: %v", rest)
	}
}

func TestBriefStartsTheImplementer(t *testing.T) {
	m, warns := &fake.Mux{
		Workspaces: []mux.Workspace{{ID: "w2", Label: "8880 migracao-plataforma"}},
		TabList:    []mux.Tab{{ID: "w2:t1", Label: "dev", WorkspaceID: "w2"}},
		PaneList:   []mux.Pane{{ID: "w2:p1", TabID: "w2:t1", WorkspaceID: "w2", Label: "cycle"}},
	}, []string{}
	s := service(m, &warns)
	s.Env.BriefSuffix = " reply only OK"
	n := newNotes(model.State{Stage: model.StageBuild, PlanApproved: true})
	n.fields["ticket"] = "Org/repo#12"
	if rest := s.Run(context.Background(), Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("brief", "implementer", "plan-approved")}); rest != nil {
		t.Fatalf("rest %v", rest)
	}
	// the root pane belongs to the cycle panel: a split to its left becomes the implementer's
	want := []string{
		"split w2:p1 right", "swap w2:p101 w2:p1", "rename-pane w2:p101 implementer",
		"start trepo-12-impl w2:p101 --append-system-prompt-file /r/implementer.md -n 8880 · migracao-plataforma · implementer --settings /r/settings-200k.json --session-id uuid-1",
	}
	if !reflect.DeepEqual(m.Calls[:4], want) || !strings.HasPrefix(m.Calls[4], "prompt trepo-12-impl | Task "+id+", plan-approved. Your part: the user approved the plan.") || !strings.HasSuffix(m.Calls[4], " reply only OK") {
		t.Errorf("calls\n%s", strings.Join(m.Calls, "\n"))
	}
	if n.fields["session_implementer"] != "uuid-1" || !reflect.DeepEqual(n.logs, []string{"cycle: plan-approved → implementer (trepo-12-impl) briefed"}) || len(warns) != 0 {
		t.Errorf("fields %v logs %v warns %v", n.fields, n.logs, warns)
	}
	// again: the live agent of the session is found, nothing starts
	m.Calls = nil
	s.Run(context.Background(), Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("brief", "implementer", "build")})
	if len(m.Calls) != 1 || !strings.HasPrefix(m.Calls[0], "prompt trepo-12-impl | ") {
		t.Errorf("found: %v", m.Calls)
	}
}

func TestRoleUpSessions(t *testing.T) {
	ctx := context.Background()
	// a known session with a transcript resumes; a live agent under another name is renamed and focused
	m, warns := open(), []string{}
	s := service(m, &warns)
	n := newNotes(model.State{})
	n.fields["session_tester"] = "u-old"
	n.sessions["u-old"] = true
	p, _ := s.place(ctx, Task{ID: id, Notes: n})
	if name, err := s.roleUp(ctx, Task{ID: id, Dir: "/t", Notes: n}, p, model.RoleTester, true); err != nil || name != "t8880-migracao-plataforma-test" {
		t.Fatalf("start: %q %v", name, err)
	}
	if !m.Has("tab w2 test") || !m.Has("rename-pane w2:p102 tester") || !m.Has("focus w2 w2:t101 ") || !m.Has("start t8880-migracao-plataforma-test w2:p102 ") || !strings.HasSuffix(m.Calls[len(m.Calls)-1], "--resume u-old") {
		t.Errorf("calls\n%s", strings.Join(m.Calls, "\n"))
	}
	m.Agents[0].Name = "elsewhere"
	m.Calls = nil
	if _, err := s.roleUp(ctx, Task{ID: id, Notes: n}, p, model.RoleTester, true); err != nil || !reflect.DeepEqual(m.Calls, []string{"rename-agent w2:p102 t8880-migracao-plataforma-test", "focus w2 w2:t101 w2:p102"}) {
		t.Errorf("live: %v %v", err, m.Calls)
	}
	// /clear: the agent holding the name runs a new session; it is adopted, the old one kept
	m.Agents[0].Session = "u-new"
	m.Calls = nil
	n.fields["previous_tester"] = "u-0"
	if _, err := s.roleUp(ctx, Task{ID: id, Notes: n}, p, model.RoleTester, false); err != nil || len(m.Calls) != 0 {
		t.Errorf("adopt: %v %v", err, m.Calls)
	}
	if n.fields["session_tester"] != "u-new" || n.fields["previous_tester"] != "u-old,u-0" {
		t.Errorf("adopt fields %v", n.fields)
	}
}

func TestStartRetriesAndFailures(t *testing.T) {
	ctx := context.Background()
	m, warns := open(), []string{}
	m.StartErrs = []error{mux.ErrShellLoading, mux.ErrShellLoading, mux.ErrAgentNotReady}
	s := service(m, &warns)
	sleeps := 0
	s.Sleep = func(time.Duration) { sleeps++ }
	n := newNotes(model.State{})
	p, _ := s.place(ctx, Task{ID: id, Notes: n})
	if name, err := s.roleUp(ctx, Task{ID: id, Notes: n}, p, model.RoleReviewer, false); err != nil || name == "" || sleeps != 2 {
		t.Errorf("not ready still names it: %q %v sleeps %d", name, err, sleeps)
	}
	if !reflect.DeepEqual(warns, []string{"t8880-migracao-plataforma-rev is waiting in pane w2:p102 (first time in this folder tree: accept the trust prompt once)"}) {
		t.Errorf("not ready warns as role_up: %v", warns)
	}
	warns = nil
	m = open()
	m.Fail = map[string]error{"StartAgent": errors.New("boom")}
	s = service(m, &warns)
	n = newNotes(model.State{Stage: model.StageCheck})
	s.Run(ctx, Task{ID: id, Notes: n}, []cycle.Effect{eff("brief", "tester", "test")})
	if !reflect.DeepEqual(warns, []string{"could not start the tester of " + id}) || len(n.logs) != 0 {
		t.Errorf("start fails: warns %v logs %v", warns, n.logs)
	}
	m.Fail = map[string]error{"Prompt": errors.New("boom")}
	warns = nil
	s.Run(ctx, Task{ID: id, Notes: n}, []cycle.Effect{eff("brief", "tester", "test")})
	if !reflect.DeepEqual(warns, []string{"could not brief t8880-migracao-plataforma-test"}) || len(n.logs) != 0 {
		t.Errorf("prompt fails: warns %v logs %v", warns, n.logs)
	}
}

func TestReviewerEffortHigh(t *testing.T) {
	m, warns := open(), []string{}
	s := service(m, &warns)
	n := newNotes(model.State{})
	p, _ := s.place(context.Background(), Task{ID: id, Notes: n})
	_, _ = s.roleUp(context.Background(), Task{ID: id, Notes: n}, p, model.RoleReviewer, false)
	if c := m.Calls[len(m.Calls)-1]; !strings.Contains(c, "--effort high") {
		t.Errorf("reviewer effort: %s", c)
	}
	s.Env.Effort["reviewer"] = "max"
	n.fields = map[string]string{}
	m.Agents = nil
	_, _ = s.roleUp(context.Background(), Task{ID: id, Notes: n}, p, model.RoleReviewer, false)
	if c := m.Calls[len(m.Calls)-1]; !strings.Contains(c, "--effort max") {
		t.Errorf("TASK_EFFORT_reviewer: %s", c)
	}
}

func TestVaultNoteFolderAdded(t *testing.T) { // ADR 0007: the note's folder on the command line, not in settings.json
	for _, c := range []struct {
		name, noteDir string
		want          bool
	}{{"old layout", "/t", false}, {"no note folder", "", false}, {"vault", "/v/tasks/x", true}} {
		m, warns := open(), []string{}
		s := service(m, &warns)
		n := newNotes(model.State{})
		task := Task{ID: id, Dir: "/t", NoteDir: c.noteDir, Notes: n}
		p, _ := s.place(context.Background(), task)
		_, _ = s.roleUp(context.Background(), task, p, model.RoleImplementer, false)
		if got := strings.Contains(m.Calls[len(m.Calls)-1], "--add-dir /v/tasks/x"); got != c.want {
			t.Errorf("%s: %s", c.name, m.Calls[len(m.Calls)-1])
		}
	}
}

// Ported cases from cycle_roles / cycle_fresh_reviewer (dotfiles task/cycle.sh).
func TestRolesFreshReviewer(t *testing.T) {
	ctx := context.Background()
	m, warns := open(), []string{}
	m.TabList = append(m.TabList, mux.Tab{ID: "w2:t2", Label: "review", WorkspaceID: "w2"})
	m.PaneList = append(m.PaneList, mux.Pane{ID: "w2:p9", TabID: "w2:t2", WorkspaceID: "w2", Label: "reviewer"})
	m.Agents = []mux.Agent{{PaneID: "w2:p9", Name: "t8880-migracao-plataforma-rev", Session: "rev-1", Status: "idle"}}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageCheck, StageLog: []model.Transition{{Stage: "check", By: "agent"}}})
	n.fields["session_reviewer"] = "rev-1"
	n.fields["previous_reviewer"] = "rev-0"
	if rest := s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "build", "check")}); rest != nil {
		t.Fatalf("rest %v", rest)
	}
	want := []string{"split w2:p9 down", "close w2:p9", "rename-pane w2:p101 reviewer"}
	if !reflect.DeepEqual(m.Calls[:3], want) || !strings.HasPrefix(m.Calls[3], "start t8880-migracao-plataforma-rev w2:p101 ") || !strings.HasSuffix(m.Calls[3], "--session-id uuid-1") ||
		!strings.HasPrefix(m.Calls[4], "prompt t8880-migracao-plataforma-rev | Task "+id+", check. Your part: fresh review") {
		t.Errorf("calls (no focus: the agent moved it)\n%s", strings.Join(m.Calls, "\n"))
	}
	if n.fields["previous_reviewer"] != "rev-1,rev-0" || n.fields["session_reviewer"] != "uuid-1" {
		t.Errorf("fields %v", n.fields)
	}
	// a busy reviewer: the fresh review waits
	m.Agents[0].Status = "working"
	m.Calls, n.logs = nil, nil
	s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "build", "check")})
	if len(m.Calls) != 0 || !reflect.DeepEqual(warns, []string{"the reviewer of " + id + " is still at work: the fresh review waits"}) ||
		!reflect.DeepEqual(n.logs, []string{"check: the previous reviewer is still busy; the fresh review starts when it stops"}) || !n.waits {
		t.Errorf("busy: calls %v warns %v logs %v", m.Calls, warns, n.logs)
	}
	// asked again (baton watch): said once
	s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "check", "check")})
	if len(m.Calls) != 0 || len(warns) != 1 || len(n.logs) != 1 {
		t.Errorf("busy again: calls %v warns %v logs %v", m.Calls, warns, n.logs)
	}
	// it stopped: check → check starts the fresh one
	m.Agents[0].Status = "idle"
	n.fields["session_reviewer"] = "rev-1"
	s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "check", "check")})
	if n.waits || !strings.Contains(strings.Join(m.Calls, "\n"), ", check. Your part: fresh review") {
		t.Errorf("fresh review: waits %v calls %v", n.waits, m.Calls)
	}
}

// After a /clear the reviewer's agent runs a session the notes do not know: it is found by name and makes way.
func TestRolesFreshReviewerAfterClear(t *testing.T) {
	ctx := context.Background()
	m, warns := open(), []string{}
	m.TabList = append(m.TabList, mux.Tab{ID: "w2:t2", Label: "review", WorkspaceID: "w2"})
	m.PaneList = append(m.PaneList, mux.Pane{ID: "w2:p9", TabID: "w2:t2", WorkspaceID: "w2", Label: "reviewer"})
	m.Agents = []mux.Agent{{PaneID: "w2:p9", Name: "t8880-migracao-plataforma-rev", Session: "rev-cleared", Status: "idle"}}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageCheck, StageLog: []model.Transition{{Stage: "check", By: "agent"}}})
	n.fields["session_reviewer"] = "rev-1"
	s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "build", "check")})
	if !reflect.DeepEqual(m.Calls[:3], []string{"split w2:p9 down", "close w2:p9", "rename-pane w2:p101 reviewer"}) ||
		!strings.HasSuffix(m.Calls[3], "--session-id uuid-1") {
		t.Errorf("the cleared reviewer makes way for a fresh one\n%s", strings.Join(m.Calls, "\n"))
	}
	// both sessions made way: the one the notes knew and the cleared reviewer's own (task stats attributes it)
	if n.fields["previous_reviewer"] != "rev-1,rev-cleared" || n.fields["session_reviewer"] != "uuid-1" {
		t.Errorf("fields %v", n.fields)
	}
	// busy after a /clear: it waits, as with its own session
	m, warns = open(), nil
	m.TabList = append(m.TabList, mux.Tab{ID: "w2:t2", Label: "review", WorkspaceID: "w2"})
	m.PaneList = append(m.PaneList, mux.Pane{ID: "w2:p9", TabID: "w2:t2", WorkspaceID: "w2", Label: "reviewer"})
	m.Agents = []mux.Agent{{PaneID: "w2:p9", Name: "t8880-migracao-plataforma-rev", Session: "rev-cleared", Status: "working"}}
	s = service(m, &warns)
	n.fields = map[string]string{"session_reviewer": "rev-1"}
	s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "build", "check")})
	if len(m.Calls) != 0 || n.fields["session_reviewer"] != "rev-1" {
		t.Errorf("busy after /clear: calls %v fields %v", m.Calls, n.fields)
	}
}

func TestRolesLeavingCheckParks(t *testing.T) {
	m, warns := open(), []string{}
	m.TabList = append(m.TabList, mux.Tab{ID: "w2:t2", Label: "review", WorkspaceID: "w2"}, mux.Tab{ID: "w2:t3", Label: "test", WorkspaceID: "w2"})
	m.PaneList = append(m.PaneList, mux.Pane{ID: "w2:p9", TabID: "w2:t2", WorkspaceID: "w2"}, mux.Pane{ID: "w2:p8", TabID: "w2:t3", WorkspaceID: "w2"})
	m.Agents = []mux.Agent{
		{PaneID: "w2:p9", Session: "rev-1", Status: "done"},
		{PaneID: "w2:p8", Session: "test-1", Status: "blocked"},
		{PaneID: "w2:p1", Name: "t8880-migracao-plataforma-impl", Session: "impl-1", Status: "idle"},
	}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageShip})
	n.fields["session_reviewer"], n.fields["session_tester"], n.fields["session_implementer"] = "rev-1", "test-1", "impl-1"
	s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{eff("roles", "check", "ship")})
	if m.Calls[0] != "close w2:p9" || !strings.HasPrefix(m.Calls[1], "prompt t8880-migracao-plataforma-impl | Task "+id+", ship.") {
		t.Errorf("calls\n%s", strings.Join(m.Calls, "\n"))
	}
	if !reflect.DeepEqual(warns, []string{"the tester of " + id + " is blocked: left as it is"}) || n.logs[0] != "cycle: reviewer parked (session kept)" {
		t.Errorf("warns %v logs %v", warns, n.logs)
	}
	// TASK_CYCLE_ROLES=0: nothing
	m.Calls = nil
	s.Roles = false
	if rest := s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{eff("roles", "check", "ship"), eff("brief", "tester", "test"), eff("say-implementer", "x")}); rest != nil || len(m.Calls) != 0 {
		t.Errorf("roles off: %v %v", rest, m.Calls)
	}
}

func TestHerdrDown(t *testing.T) {
	m, warns := open(), []string{}
	m.Fail = map[string]error{"*": errors.New("herdr: connection refused")}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageCheck})
	rest := s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{
		eff("relabel"), eff("notify-ready", "check", "stage"), eff("say-implementer", "x"), eff("park-role", "reviewer"), eff("roles", "build", "check"),
	})
	if rest != nil || !reflect.DeepEqual(warns, []string{"could not start the reviewer of " + id}) || len(n.logs) != 0 {
		t.Errorf("rest %v warns %v logs %v", rest, warns, n.logs)
	}
}

func TestFocusWhenTheUserMoved(t *testing.T) {
	m, warns := open(), []string{}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageCheck, StageLog: []model.Transition{{Stage: "check", By: "user"}}})
	s.Run(context.Background(), Task{ID: id, Notes: n}, []cycle.Effect{eff("roles", "build", "check")})
	if !m.Has("focus w2 ") {
		t.Errorf("no focus: %v", m.Calls)
	}
}

func TestPreviousReviewers(t *testing.T) {
	for _, c := range []struct{ prevs, old, closed, want string }{
		{"", "rev-1", "", "rev-1"},      // no agent ran
		{"", "rev-1", "rev-1", "rev-1"}, // its own session made way
		{"rev-0", "rev-1", "rev-1", "rev-1,rev-0"},
		{"", "rev-1", "rev-cleared", "rev-1,rev-cleared"}, // after a /clear
		{"rev-0", "rev-1", "rev-cleared", "rev-1,rev-cleared,rev-0"},
	} {
		if got := previousReviewers(c.prevs, c.old, c.closed); got != c.want {
			t.Errorf("previousReviewers(%q, %q, %q) = %q, want %q", c.prevs, c.old, c.closed, got, c.want)
		}
	}
}

// none: no screen; the role's command and its briefing are printed, the live agents come from the registry.
func TestHeadless(t *testing.T) {
	ctx := context.Background()
	var b strings.Builder
	var live []agentstate.Entry
	m := none.Mux{W: &b, Agents: func() []agentstate.Entry { return live }}
	warns := []string{}
	s := service(m, &warns)
	n := newNotes(model.State{Stage: model.StageBuild})
	if rest := s.Run(ctx, Task{ID: id, Dir: "/t/x", Notes: n}, []cycle.Effect{eff("relabel"), eff("roles", "", "build"), eff("notify-ready", "check", "")}); rest != nil {
		t.Fatalf("rest %v", rest)
	}
	out := b.String()
	if !strings.Contains(out, "# start t8880-migracao-plataforma-impl in a terminal:\nsh -c 'cd \"$1\" && shift && export BATON_AGENT=\"$1\" && shift && exec \"$@\"' sh /t/x t8880-migracao-plataforma-impl claude --append-system-prompt-file /r/implementer.md -n '8880 · migracao-plataforma · implementer'") ||
		!strings.Contains(out, "--session-id uuid-1\n# paste into t8880-migracao-plataforma-impl:\nTask "+id+", build. Your part: write the plan") ||
		!strings.Contains(out, "8880 ready: check: 8880 migracao-plataforma") {
		t.Errorf("output\n%s", out)
	}
	if n.fields["session_implementer"] != "uuid-1" || len(warns) != 0 ||
		!reflect.DeepEqual(n.logs, []string{"cycle: build → implementer (t8880-migracao-plataforma-impl): briefing printed (no multiplexer)"}) {
		t.Errorf("fields %v logs %v warns %v", n.fields, n.logs, warns)
	}
	// the implementer runs (its hooks filled the registry): only the text to paste
	live = []agentstate.Entry{{Session: "uuid-1", Name: "t8880-migracao-plataforma-impl", Status: "idle"}}
	b.Reset()
	n.logs = nil
	s.Run(ctx, Task{ID: id, Dir: "/t/x", Notes: n}, []cycle.Effect{eff("brief", "implementer", "plan-approved")})
	if out := b.String(); strings.Contains(out, "# start") || !strings.HasPrefix(out, "# paste into t8880-migracao-plataforma-impl:\nTask "+id+", plan-approved.") {
		t.Errorf("live agent\n%s", out)
	}
	// leaving the check: a busy reviewer (by the registry) is left alone
	live = []agentstate.Entry{{Session: "r1", Name: "t8880-migracao-plataforma-review", Status: "working"}}
	n = newNotes(model.State{Stage: model.StageShip})
	n.fields["session_reviewer"] = "r1"
	s.Run(ctx, Task{ID: id, Dir: "/t/x", Notes: n}, []cycle.Effect{eff("park-role", "reviewer")})
	if len(warns) != 1 || !strings.Contains(warns[0], "is working: left as it is") {
		t.Errorf("warns %v", warns)
	}
}

// A fresh review that could not start stays pending, without a reviewer to make way for the next time.
func TestRolesReviewerNotStarted(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		fail  string
		keeps bool // nothing was touched: the old session stays
	}{{"down", "*", true}, {"start", "StartAgent", false}, {"prompt", "Prompt", false}} {
		m, warns := open(), []string{}
		m.Fail = map[string]error{c.fail: errors.New("connection refused")}
		s := service(m, &warns)
		n := newNotes(model.State{Stage: model.StageCheck})
		n.fields["session_reviewer"], n.waits = "rev-1", true
		run := func() {
			s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("roles", "check", "check")})
		}
		run()
		run()
		if !n.waits || n.giving != "" || (n.fields["session_reviewer"] == "rev-1") != c.keeps || len(warns) == 0 {
			t.Errorf("%s: waits %v fields %v warns %v", c.name, n.waits, n.fields, warns)
		}
		m.Fail = nil
		run()
		if n.waits || n.giving != "api@abc1234" || n.fields["previous_reviewer"] != "rev-1" || n.fields["session_reviewer"] == "" ||
			!strings.Contains(strings.Join(m.Calls, "\n"), ", check. Your part: fresh review") {
			t.Errorf("%s, up again: waits %v fields %v\n%s", c.name, n.waits, n.fields, strings.Join(m.Calls, "\n"))
		}
	}
}

// A tester that could not start keeps waiting, and its briefing does not call the environment blocked.
func TestStartTesterFails(t *testing.T) {
	ctx := context.Background()
	for _, fail := range []string{"*", "StartAgent", "Prompt"} {
		m, warns := open(), []string{}
		m.Fail = map[string]error{fail: errors.New("connection refused")}
		s := service(m, &warns)
		n := newNotes(model.State{Stage: model.StageCheck, CheckPhase: "test", EnvBlocked: []string{"VPN off"}})
		s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("start-tester")})
		if len(n.blocked) != 1 || !strings.HasPrefix(n.blocked[0], "could not ") {
			t.Errorf("%s: blocked %v", fail, n.blocked)
		}
		m.Fail = nil
		s.Run(ctx, Task{ID: id, Dir: "/t", Notes: n}, []cycle.Effect{eff("start-tester")})
		calls := strings.Join(m.Calls, "\n")
		if len(n.blocked) != 0 || !strings.Contains(calls, ", test. Your part:") || strings.Contains(calls, "blocked: env") {
			t.Errorf("%s, up again: blocked %v\n%s", fail, n.blocked, calls)
		}
	}
}
