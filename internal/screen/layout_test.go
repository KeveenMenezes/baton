package screen

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/mux/none"
)

// desk is a fake Desk: the epic's tasks, what Exit was asked.
type desk struct {
	tasks   []Card
	maps    bool
	exits   []string
	loose   []string
	refresh []string
	logs    []string
}

func (d *desk) EpicLog(e Epic, text string) { d.logs = append(d.logs, e.ID+": "+text) }

func (d *desk) Tasks(Epic) []Card { return d.tasks }
func (d *desk) LooseEpic(t Task) (Epic, error) {
	d.loose = append(d.loose, t.ID)
	return Epic{ID: "0-loose", Label: "Loose · Tasks without an epic", Short: "Loose"}, nil
}
func (d *desk) Card(t Task) Card {
	for _, c := range d.tasks {
		if c.ID == t.ID {
			return c
		}
	}
	return Card{Task: t, Next: "go on"}
}
func (d *desk) Cmd(args ...string) string { return "baton " + strings.Join(args, " ") }
func (d *desk) HasMap(Task) bool          { return d.maps }
func (d *desk) Refresh(e Epic)            { d.refresh = append(d.refresh, e.ID) }
func (d *desk) Exit(_ context.Context, t Task, stage string, yes bool) error {
	d.exits = append(d.exits, t.ID+" "+stage+" "+map[bool]string{true: "yes", false: "ask"}[yes])
	return nil
}

var epic = Epic{ID: "261206-environment", Dir: "/e", Label: "ENV · Environment", Short: "ENV"}

func lifeService(m mux.Mux, d *desk, warns, infos *[]string) *Service {
	s := service(m, warns)
	s.Desk = d
	s.Env.Panels = true
	s.Env.WIPLimit = 2
	s.Env.ParkHours = 8
	s.Info = func(l string) { *infos = append(*infos, l) }
	s.Now = func() time.Time { return time.Date(2026, 12, 13, 15, 4, 0, 0, time.UTC) }
	return s
}

func task(n *notes) Task { return Task{ID: id, Dir: "/t", Notes: n, Epic: epic} }

func TestUpWorkspaces(t *testing.T) {
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "ENV"}}}
	var warns, infos []string
	d := &desk{maps: true}
	s := lifeService(m, d, &warns, &infos)
	n := newNotes(model.State{Stage: model.StageBuild})
	n.fields["parked"] = "2026-12-12 10:00"
	ws, tab, err := s.Up(context.Background(), task(n))
	if err != nil || ws == "" || tab == "" {
		t.Fatalf("Up = %q %q %v", ws, tab, err)
	}
	pn := panesOf(m, tab) // implementer, cycle, map
	if len(pn) != 3 {
		t.Fatalf("panes %v", pn)
	}
	want := []string{
		"workspace 8880 migracao-plataforma ENV", "rename-tab " + tab + " dev", "rename-pane " + pn[0] + " implementer",
		"split " + pn[0] + " right", "rename-pane " + pn[1] + " cycle", "run " + pn[1] + " baton cycle " + id + " --watch",
		"split " + pn[1] + " down", "rename-pane " + pn[2] + " map", "run " + pn[2] + " baton map " + id + " render --watch",
		"focus   " + pn[0], "report " + ws + " stage=build -needs_you", "report-group ENV wip=0/2 -wip_over",
	}
	if !reflect.DeepEqual(m.Calls, want) {
		t.Errorf("calls\n got %q\nwant %q", m.Calls, want)
	}
	if n.fields["parked"] != "" || !reflect.DeepEqual(n.logs, []string{"brought back up (unparked)"}) {
		t.Errorf("unpark: %v %v", n.fields, n.logs)
	}
	// on screen already: nothing is made
	m.Calls = nil
	if ws2, tab2, err := s.Up(context.Background(), task(n)); err != nil || ws2 != ws || tab2 != tab || len(m.Calls) != 0 {
		t.Errorf("second Up = %q %q %v %q", ws2, tab2, err, m.Calls)
	}
}

func TestPanelsUpSaysWhatItAdded(t *testing.T) {
	for _, maps := range []bool{true, false} {
		m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "ENV"}}}
		var warns, infos []string
		s := lifeService(m, &desk{maps: maps}, &warns, &infos)
		s.Env.Panels = false // Up brings no panels: PanelsUp adds them
		n := newNotes(model.State{Stage: model.StageBuild})
		_, tab, err := s.Up(context.Background(), task(n))
		if err != nil {
			t.Fatal(err)
		}
		msg, err := s.PanelsUp(context.Background(), task(n), false)
		want, panes := "8880 · migracao-plataforma: cycle panel added (no change map: the map panel comes with its first node)", 2
		if maps {
			want, panes = "8880 · migracao-plataforma: cycle and map panels added", 3
		}
		if err != nil || msg != want || len(panesOf(m, tab)) != panes {
			t.Errorf("maps %v: %q %v, panes %v", maps, msg, err, panesOf(m, tab))
		}
	}
}

func TestUpTabs(t *testing.T) {
	m := &fake.Mux{NoGroups: true}
	var warns, infos []string
	d := &desk{}
	s := lifeService(m, d, &warns, &infos)
	s.Env.Panels = false
	n := newNotes(model.State{Stage: model.StageBuild})
	ws, tab, err := s.Up(context.Background(), task(n))
	if err != nil || ws == "" || tab == "" {
		t.Fatalf("Up = %q %q %v", ws, tab, err)
	}
	ctl := m.TabList[0].ID
	want := []string{
		"workspace ENV · Environment ", "rename-tab " + ctl + " control", "rename-pane " + panesOf(m, ctl)[0] + " controller",
		"report " + ws + " role=epic", "tab " + ws + " 8880 · migracao-plataforma", "rename-pane " + panesOf(m, tab)[0] + " implementer",
	}
	if !reflect.DeepEqual(m.Calls, want) {
		t.Errorf("calls\n got %q\nwant %q", m.Calls, want)
	}
	// the reviewer's tab is the task's, in the epic's workspace
	p, err := s.place(context.Background(), task(n))
	if err != nil || p.own || p.main != tab {
		t.Fatalf("place = %+v %v", p, err)
	}
	if rt, err := s.roleTab(context.Background(), task(n), p, model.RoleReviewer); err != nil || rt == tab {
		t.Errorf("roleTab = %q %v", rt, err)
	}
	if !m.Has("tab " + ws + " 8880 · migracao-plataforma · review") {
		t.Errorf("review tab: %q", m.Calls)
	}
	// TASK_LAYOUT=tabs wins over groups
	s.Mux = &fake.Mux{}
	s.Env.Layout = "tabs"
	if s.Mode(context.Background()) != "tabs" {
		t.Error("TASK_LAYOUT=tabs")
	}
	// a task without epic goes to the loose epic's workspace, as task_up did (review f9)
	m = &fake.Mux{}
	s.Mux = m
	if _, _, err := s.Up(context.Background(), Task{ID: id, Notes: n}); err != nil || !reflect.DeepEqual(d.loose, []string{id}) ||
		!m.Has("workspace Loose · Tasks without an epic") || !m.Has("tab w101 8880 · migracao-plataforma") {
		t.Errorf("no epic: %v, loose %v, %q", err, d.loose, m.Calls)
	}
	// an epic: field whose note is gone (no Epic): moved to the loose epic too, as task_up
	gone := newNotes(model.State{})
	gone.fields["epic"] = "70-gone"
	m = &fake.Mux{}
	s.Mux = m
	if _, _, err := s.Up(context.Background(), Task{ID: "9-x", Notes: gone}); err != nil || len(d.loose) != 2 || d.loose[1] != "9-x" {
		t.Errorf("epic note gone: %v, loose %v, %q", err, d.loose, m.Calls)
	}
}

func TestWIPCheck(t *testing.T) {
	other := func(id string, idle time.Duration, sess string) Card {
		n := newNotes(model.State{})
		n.fields["session_implementer"] = sess
		return Card{Task: Task{ID: id, Notes: n, Epic: epic}, Idle: idle, Next: "x"}
	}
	m := &fake.Mux{
		Workspaces: []mux.Workspace{{ID: "w1", Label: "controller", Group: "ENV"}, {ID: "w2", Label: "1 a"}, {ID: "w3", Label: "2 b"}},
		Agents:     []mux.Agent{{PaneID: "w3:p1", Session: "s2", Status: "working"}},
	}
	d := &desk{tasks: []Card{other("1-a", 5*time.Hour, "s1"), other("2-b", 9*time.Hour, "s2"), other("3-c", time.Hour, ""), other(id, 0, "")}}
	var warns, infos []string
	s := lifeService(m, d, &warns, &infos)
	s.Env.Panels = false
	if _, _, err := s.Up(context.Background(), task(newNotes(model.State{}))); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ENV · Environment: 2 tasks already open (WIP limit 2: 1-a 2-b); opening " + id + " anyway",
		"  park one? baton park 1-a (idle 5h)",
	}
	if !reflect.DeepEqual(warns, want) {
		t.Errorf("warns\n got %q\nwant %q", warns, want)
	}
	if !m.Has("report-group ENV wip_over=3/2 -wip") {
		t.Errorf("wip over: %q", m.Calls)
	}
}

func TestBusyAndPark(t *testing.T) {
	mk := func() *fake.Mux {
		m := open()
		m.TabList = append(m.TabList, mux.Tab{ID: "w2:t2", Label: "bg", WorkspaceID: "w2"})
		m.PaneList = append(m.PaneList, mux.Pane{ID: "w2:p3", TabID: "w2:t2", WorkspaceID: "w2", Label: "bg"})
		return m
	}
	cases := []struct {
		name    string
		agents  []mux.Agent
		procs   map[string][]string
		force   bool
		refused string
	}{
		{"idle", []mux.Agent{{PaneID: "w2:p1", Session: "s1", Status: "idle"}}, nil, false, ""},
		{"working agent", []mux.Agent{{PaneID: "w2:p1", Session: "s1", Status: "working"}}, nil, true, "implementer is working"},
		{"blocked agent in a pane", []mux.Agent{{PaneID: "w2:p3", Name: "x", Status: "blocked"}}, nil, true, "pane w2:p3 (bg) is blocked"},
		{"process", nil, map[string][]string{"w2:p3": {"zsh", "npm", "node"}}, false, "pane w2:p3 (bg) runs node, npm"},
		{"process, forced", nil, map[string][]string{"w2:p3": {"npm"}}, true, ""},
		{"the cycle panel never counts", nil, map[string][]string{"w2:p2": {"baton"}}, false, ""},
		// fails closed, as shell_only did (review f3)
		{"process info fails", nil, map[string][]string{"fail": nil}, false, "pane w2:p3 (bg) runs unknown processes"},
		{"process info fails, forced", nil, map[string][]string{"fail": nil}, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := mk()
			m.Agents, m.Procs = c.agents, c.procs
			if _, ok := c.procs["fail"]; ok {
				m.Fail = map[string]error{"Foreground": errors.New("process-info: no such pane")}
			}
			var warns, infos []string
			d := &desk{}
			s := lifeService(m, d, &warns, &infos)
			n := newNotes(model.State{})
			n.fields["session_implementer"] = "s1"
			err := s.Park(context.Background(), task(n), "switching", c.force)
			if c.refused != "" {
				var r Refused
				if !errors.As(err, &r) || !strings.Contains(r.Msg, c.refused) {
					t.Fatalf("Park = %v, want refused with %q", err, c.refused)
				}
				if m.Has("close-workspace") || n.fields["parked"] != "" {
					t.Errorf("refused but closed: %q %v", m.Calls, n.fields)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !m.Has("close-workspace w2") || n.fields["parked"] != "2026-12-13 15:04" || n.logs[0] != "parked: switching" {
				t.Errorf("park: %q %v %q", m.Calls, n.fields, n.logs)
			}
			if !reflect.DeepEqual(d.refresh, []string{epic.ID}) || !strings.Contains(infos[len(infos)-1], "baton open "+id+" brings it back") {
				t.Errorf("refresh %q infos %q", d.refresh, infos)
			}
		})
	}
}

func TestAutopark(t *testing.T) {
	card := func(id string, idle time.Duration, done bool, next string) Card {
		return Card{Task: Task{ID: id, Notes: newNotes(model.State{}), Epic: epic}, Idle: idle, Done: done, Next: next}
	}
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "1 a"}, {ID: "w2", Label: "2 b"}, {ID: "w3", Label: "3 c"}, {ID: "w4", Label: "4 d"}},
		PaneList: []mux.Pane{{ID: "w4:p1", WorkspaceID: "w4", TabID: "w4:t1"}},
		TabList:  []mux.Tab{{ID: "w4:t1", WorkspaceID: "w4"}},
		Procs:    map[string][]string{"w4:p1": {"vim"}}}
	d := &desk{tasks: []Card{
		card("1-a", 9*time.Hour, false, "next"), // idle: parked
		card("2-b", time.Hour, true, ""),        // done upstream: parked
		card("3-c", 9*time.Hour, false, ""),     // no Next step: kept, warned
		card("4-d", 30*time.Hour, false, "x"),   // a process: kept
		card("5-e", 50*time.Hour, false, "x"),   // not on screen
	}}
	var warns, infos []string
	s := lifeService(m, d, &warns, &infos)
	lines, n := s.Autopark(context.Background(), epic, true)
	if n != 0 || !reflect.DeepEqual(lines, []string{"would park 1-a (idle 9h)", "would park 2-b (done upstream)"}) {
		t.Errorf("dry run = %q %d", lines, n)
	}
	if !reflect.DeepEqual(warns, []string{"3-c: idle 9h but its note has no Next step; not parked"}) {
		t.Errorf("warns %q", warns)
	}
	if !strings.HasPrefix(infos[0], "4-d kept (idle 30h): pane w4:p1") {
		t.Errorf("infos %q", infos)
	}
	if _, n := s.Autopark(context.Background(), epic, false); n != 2 || !m.Has("close-workspace w1") || !m.Has("close-workspace w2") || m.Has("close-workspace w4") {
		t.Errorf("autopark = %d %q", n, m.Calls)
	}
}

func TestExitAndMapPane(t *testing.T) {
	m := open()
	var warns, infos []string
	d := &desk{maps: true}
	s := lifeService(m, d, &warns, &infos)
	n := newNotes(model.State{})
	rest := s.Run(context.Background(), task(n), []cycle.Effect{eff("map-pane"), eff("exit", "done", "1"), eff("exit", "discarded", "0"), eff("exit", "ship", "0")})
	if rest != nil {
		t.Fatalf("rest = %q", rest)
	}
	if !m.Has("split w2:p2 down") || !m.Has("run "+panesOf(m, "w2:t1")[2]+" baton map "+id+" render --watch") {
		t.Errorf("map pane: %q", m.Calls)
	}
	if !reflect.DeepEqual(d.exits, []string{id + " done yes", id + " discarded ask"}) {
		t.Errorf("exits %q", d.exits)
	}
	// the map panel is there: nothing more
	m.Calls = nil
	s.Run(context.Background(), task(n), []cycle.Effect{eff("map-pane")})
	if len(m.Calls) != 0 {
		t.Errorf("second map-pane: %q", m.Calls)
	}
	// paused parks the task
	s.Run(context.Background(), task(n), []cycle.Effect{eff("exit", "paused", "0")})
	if !m.Has("close-workspace w2") || n.fields["parked"] == "" {
		t.Errorf("paused: %q %v", m.Calls, n.fields)
	}
	// without a Desk, they go back to the bash
	s.Desk = nil
	if rest := s.Run(context.Background(), task(n), []cycle.Effect{eff("exit", "done", "0"), eff("relabel")}); len(rest) != 2 {
		t.Errorf("no desk: rest = %q", rest)
	}
}

func TestBgRunTabClosePlaces(t *testing.T) {
	ctx := context.Background()
	var warns, infos []string
	m := open()
	s := lifeService(m, &desk{}, &warns, &infos)
	n := newNotes(model.State{})
	bg, err := s.Bg(ctx, task(n))
	if err != nil || !m.Has("tab w2 bg") || !m.Has("rename-pane "+bg+" bg") {
		t.Errorf("Bg = %q %v %q", bg, err, m.Calls)
	}
	if p, err := s.Bg(ctx, task(n)); err != nil || p != bg {
		t.Errorf("Bg again = %q %v", p, err)
	}
	if ws, l, err := s.RunTab(ctx, task(n)); ws != "w2" || l != "run" || err != nil {
		t.Errorf("RunTab = %q %q %v", ws, l, err)
	}
	if _, err := s.Bg(ctx, Task{ID: "9-x", Notes: n}); !errors.Is(err, ErrNotOpen) {
		t.Errorf("not open: %v", err)
	}
	// the place holding the self pane closes last
	m = &fake.Mux{
		Workspaces: []mux.Workspace{{ID: "w1", Label: "ENV · Environment"}},
		TabList:    []mux.Tab{{ID: "w1:t1", WorkspaceID: "w1", Label: "8880 · migracao-plataforma"}, {ID: "w1:t2", WorkspaceID: "w1", Label: "8880 · migracao-plataforma · bg"}},
		PaneList:   []mux.Pane{{ID: "w1:p1", WorkspaceID: "w1", TabID: "w1:t1"}, {ID: "w1:p2", WorkspaceID: "w1", TabID: "w1:t2"}},
	}
	s.Mux = m
	if ws, l, _ := s.RunTab(ctx, task(n)); ws != "w1" || l != "8880 · migracao-plataforma · run" {
		t.Errorf("RunTab tabs = %q %q", ws, l)
	}
	ps, _ := s.Places(ctx, task(n))
	// the place holding the self pane is returned, not closed: closing it would kill this process (review f8)
	own := s.ClosePlaces(ctx, ps, "w1:p1")
	if !reflect.DeepEqual(m.Calls, []string{"close-tab w1:t2"}) || own == nil || *own != (Place{"tab", "w1:t1"}) {
		t.Errorf("close: %q, own %v", m.Calls, own)
	}
	if own := s.ClosePlaces(ctx, []Place{{"tab", "w1:t1"}}, ""); own != nil || !m.Has("close-tab w1:t1") {
		t.Errorf("no self pane: own %v, %q", own, m.Calls)
	}
}

func TestOpenHeadless(t *testing.T) {
	var warns, infos []string
	s := lifeService(none.Mux{W: &strings.Builder{}}, &desk{}, &warns, &infos)
	n := newNotes(model.State{})
	n.fields["parked"] = "2026-12-12 10:00"
	name, err := s.Open(context.Background(), task(n), true, true)
	if err != nil || name == "" || n.fields["session_implementer"] == "" {
		t.Errorf("Open none = %q %v %v", name, err, n.fields)
	}
	// open takes a parked task back up with mux none too, its agent or not (--no-agent)
	if n.fields["parked"] != "" || !reflect.DeepEqual(n.logs, []string{"brought back up (unparked)"}) {
		t.Errorf("unpark: %v %v", n.fields, n.logs)
	}
	n = newNotes(model.State{})
	n.fields["parked"] = "2026-12-12 10:00"
	if name, err := s.Open(context.Background(), task(n), false, false); err != nil || name != "" || n.fields["parked"] != "" {
		t.Errorf("Open none --no-agent = %q %v %v", name, err, n.fields)
	}
}

// panesOf lists the panes of a tab of the fake, in order.
func panesOf(m *fake.Mux, tab string) []string {
	var out []string
	for _, p := range m.PaneList {
		if p.TabID == tab {
			out = append(out, p.ID)
		}
	}
	return out
}

func TestDur(t *testing.T) {
	for d, want := range map[time.Duration]string{5 * time.Minute: "5m", 3 * time.Hour: "3h", 47 * time.Hour: "47h", 49 * time.Hour: "2d"} {
		if got := Dur(d); got != want {
			t.Errorf("Dur(%v) = %q, want %q", d, got, want)
		}
	}
}
