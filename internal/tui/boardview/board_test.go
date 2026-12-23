package boardview

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

func sp(s string) *string { return &s }

// rows: the e2e fixture's shape (task/tests/e2e.sh): one card per column but done, roles in every state.
func rows() []board.StatusRow {
	return []board.StatusRow{
		{ID: "t-plan", Column: "planned", Next: "write the plan", IdleS: 120, Stage: sp("build"),
			Roles: board.Roles{Implementer: "working"}},
		{ID: "t-prog", Column: "in progress", Next: "", IdleS: 7200, Open: true, State: "Active", Stage: sp("check"),
			Rounds: 2, Roles: board.Roles{Implementer: "idle", Tester: "blocked", Reviewer: "done"}},
		{ID: "t-rev", Column: "review", Next: "address the review comments on the fee calculation", IdleS: 200000,
			Parked: "2026-12-01", PRs: []string{"baton#3: open · stale (gh failed)"}},
		{ID: "t-test", Column: "test", Next: "QA in dev", IdleS: 59, Open: true},
		{ID: "t-test2", Column: "test", Next: "second", Status: "done", Open: true},
	}
}

func TestPrepare(t *testing.T) {
	p := Prepare(rows(), true)
	if p.Open != 3 || p.Total != 5 || p.Stale != 1 {
		t.Fatalf("counts: open %d total %d stale %d", p.Open, p.Total, p.Stale)
	}
	cases := []struct {
		i                        int
		roles, idle, extra, next string
	}{
		{0, "impl:working", "idle 2m", "cycle build", "write the plan"},
		{1, "impl:idle test:blocked revi:done", "idle 2h", "open [Active] cycle check r2", "⚠ no Next step"},
		{2, "", "idle 2d", "parked cycle not set", "address the review comments on the fee calculation"},
		{4, "", "idle 0m", "done open cycle not set", "second"},
	}
	for _, c := range cases {
		k := p.Cards[c.i]
		if k.Roles != c.roles || k.Idle != c.idle || k.Extra != c.extra || k.Next != c.next {
			t.Errorf("card %d: %+v", c.i, k)
		}
	}
	if got := p.IDs(3); strings.Join(got, ",") != "t-test,t-test2" {
		t.Errorf("IDs(test) = %v", got)
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		s    string
		w    int
		want string
	}{{"abc", 5, "abc  "}, {"abcdef", 4, "abc…"}, {"ação", 4, "ação"}, {"x", 0, ""}, {"●●●", 2, "●…"}} {
		if got := tui.Cut(c.s, c.w); got != c.want {
			t.Errorf("Cut(%q,%d) = %q, want %q", c.s, c.w, got, c.want)
		}
	}
}

func TestFrameGolden(t *testing.T) {
	for _, c := range []struct {
		name string
		o    Opts
		cyc  bool
	}{
		{"wide", Opts{Title: "ENV · Environment", Account: "work", Sel: "t-prog", Clock: "09:41", WIP: 3, Cols: 150, Lines: 24}, false},
		{"narrow", Opts{Title: "ENV · Environment", Account: "personal", Clock: "09:41", WIP: 3, Cols: 60, Lines: 18}, false},
		{"tiny", Opts{Title: "all epics", Clock: "09:41", WIP: 3, Cols: 30, Lines: 12, Msg: "parked t-rev"}, true},
		{"cycle", Opts{Title: "ENV · Environment", Account: "work", Clock: "09:41", WIP: 3, Cols: 120, Lines: 14}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := Frame(Prepare(rows(), c.cyc), c.o)
			if n := strings.Count(f, "\n") + 1; n != c.o.Lines {
				t.Errorf("%d lines, want %d", n, c.o.Lines)
			}
			tuitest.Golden(t, c.name, f)
		})
	}
}

// The e2e checks of the bash board, on the frame: green impl:working wide, i● narrow, the cycle tag, counts, WIP.
func TestFrameCues(t *testing.T) {
	wide := Frame(Prepare(rows(), false), Opts{Title: "E", Account: "work", Clock: "09:41", WIP: 3, Cols: 150, Lines: 24})
	narrow := Frame(Prepare(rows(), true), Opts{Title: "E", Clock: "09:41", WIP: 3, Cols: 60, Lines: 24})
	for _, want := range []string{roleWorking + "impl:working", "review (1)", "test (2)", "WIP 3/3", "PRs stale for 1 (VPN?)",
		tui.Amber + "work" + tui.Reset} {
		if !strings.Contains(wide, want) {
			t.Errorf("wide frame lacks %q", want)
		}
	}
	if !strings.Contains(Frame(Prepare(rows(), true), Opts{Cols: 200, Lines: 24}), "cycle not set") {
		t.Error("no cycle tag")
	}
	for _, want := range []string{roleWorking + "i●", roleBlocked + "t!", "rev (1)"} {
		if !strings.Contains(narrow, want) {
			t.Errorf("narrow frame lacks %q", want)
		}
	}
}

func TestJSON(t *testing.T) {
	tuitest.Golden(t, "json", JSON(rows()))
}

func model(f *tui.Fake, data []board.StatusRow) *Model {
	now := time.Date(2026, 12, 13, 9, 41, 0, 0, time.UTC)
	return &Model{Load: func(context.Context, bool) ([]board.StatusRow, error) { return data, nil }, Act: f,
		Title: "E", WIP: 3, Interval: time.Hour, Every: time.Hour, LastAuto: now, Cols: 150, Lines: 24, Fixed: true,
		Now: func() time.Time { return now }}
}

func TestKeys(t *testing.T) {
	f := &tui.Fake{Out: map[string]string{"act park t-prog": "\x1b[1m→\x1b[0m parking\nparked t-prog\n"}}
	m := model(f, rows())
	tuitest.Drive(m, m.Init())
	if m.Selected() != "t-plan" {
		t.Fatalf("first selection %q", m.Selected())
	}
	steps := []struct{ key, sel, call string }{
		{"l", "t-prog", ""},
		{"right", "t-rev", ""},
		{"l", "t-test", ""},
		{"j", "t-test2", ""},
		{"down", "t-test2", ""}, // clamped
		{"k", "t-test", ""},
		{"up", "t-test", ""},
		{"j", "t-test2", ""},
		{"o", "t-test2", "open t-test2"},
		{"enter", "t-test2", "open t-test2"},
		{"u", "t-test2", "open t-test2 --no-focus"},
		{"p", "t-test2", "act park t-test2"},
		{"y", "t-test2", "act advance t-test2"},
		{"a", "t-test2", "act ask t-test2"},
		{"z", "t-test2", "act undo t-test2"},
		{"s", "t-test2", ""},
		{"d", "t-test2", "act stage t-test2 done"},
		{"s", "t-test2", ""},
		{"q", "t-test2", ""}, // no stage has q: nothing, and the board stays
		{"h", "t-rev", ""},
		{"left", "t-prog", ""},
	}
	for _, s := range steps {
		before := len(f.Called())
		tuitest.Send(m, tuitest.Key(s.key))
		if m.Selected() != s.sel {
			t.Errorf("%s: selected %q, want %q", s.key, m.Selected(), s.sel)
		}
		calls := f.Called()[before:]
		if s.call == "" && len(calls) > 0 || s.call != "" && (len(calls) != 1 || calls[0] != s.call) {
			t.Errorf("%s: calls %v, want %q", s.key, calls, s.call)
		}
	}
	tuitest.Send(m, tuitest.Key("p"))
	if !strings.Contains(m.Frame(), "parked t-prog") {
		t.Error("the action's last line is not in the footer")
	}
	tuitest.Send(m, tuitest.Key("?"))
	if !strings.Contains(m.Frame(), "y advance · s stage") {
		t.Error("? shows no help")
	}
	tuitest.Send(m, tuitest.Key("c"))
	if !strings.Contains(m.prep.Cards[1].Extra, "cycle check r2") {
		t.Error("c does not show the cycle tags")
	}
	_, cmd := m.Update(tuitest.Key("q"))
	if cmd == nil || cmd() == nil {
		t.Error("q does not quit")
	}
}

// The selection follows its task when a reload moves it to another column.
func TestSelectionFollows(t *testing.T) {
	data := rows()
	m := model(&tui.Fake{}, nil)
	m.Load = func(context.Context, bool) ([]board.StatusRow, error) { return data, nil }
	tuitest.Drive(m, m.Init())
	tuitest.Send(m, tuitest.Key("l"))
	if m.Selected() != "t-prog" {
		t.Fatalf("selected %q", m.Selected())
	}
	data = append([]board.StatusRow(nil), data...)
	data[1].Column = "test"
	tuitest.Send(m, tuitest.Key("r"))
	if m.Selected() != "t-prog" || m.col != 3 {
		t.Errorf("after the move: %q in column %d", m.Selected(), m.col)
	}
}

func TestAutoparkAndTrace(t *testing.T) {
	var trace []string
	var autos []bool
	m := model(&tui.Fake{}, rows())
	m.LastAuto = time.Time{} // due at once
	m.Autopark = func(_ context.Context, force bool) string {
		autos = append(autos, force)
		return "\x1b[2mparked t-rev (idle 55h)\x1b[0m"
	}
	m.Trace = func(s string) { trace = append(trace, s) }
	tuitest.Drive(m, m.Init())
	_ = m.View()
	_ = m.View() // unchanged: no second write
	if len(autos) != 1 || autos[0] {
		t.Fatalf("autoparks %v", autos)
	}
	if !strings.Contains(m.Frame(), "auto-park: parked t-rev (idle 55h)") {
		t.Error("no auto-park message")
	}
	tuitest.Send(m, tuitest.Key("A"))
	if len(autos) != 2 || !autos[1] {
		t.Errorf("A: autoparks %v", autos)
	}
	_ = m.View()
	if strings.Join(trace, ",") != "reload,reload,write,reload" {
		t.Errorf("trace %v", trace)
	}
	tuitest.Send(m, tuitest.Key("r"))
	if len(autos) != 2 {
		t.Errorf("r ran the auto-park before its time: %v", autos)
	}
}

func TestResize(t *testing.T) {
	m := model(&tui.Fake{}, rows())
	m.Fixed = false
	tuitest.Drive(m, m.Init())
	tuitest.Send(m, teaSize(70, 20))
	if f := m.Frame(); strings.Count(f, "\n") != 19 || !strings.Contains(f, "prog (1)") {
		t.Errorf("resize: %q", f)
	}
}

func teaSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }
