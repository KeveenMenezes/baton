package hub

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

func sp(s string) *string { return &s }

// data: two epics, one with a task that needs the user, a parked one and a done one; an epic with no task.
func data() []board.StatusRow {
	return []board.StatusRow{
		{ID: "t-a", Epic: "e1", Column: "in progress", Stage: sp("build"), Accept: sp("1/3"), Next: "write the code",
			Roles: board.Roles{Implementer: "working"}, Open: true},
		{ID: "t-b", Epic: "e1", Column: "review", Stage: sp("check"), Needs: "approve plan", State: "Active",
			PRs: []string{"baton#3: open"}, PRReview: true, Next: "wait"},
		{ID: "t-c", Epic: "e2", Column: "planned", Parked: "2026-12-01", Next: "later"},
		{ID: "t-d", Epic: "e2", Column: "done", Status: "done", Stage: sp("done"), Accept: sp("2/2")},
	}
}

func epics() []Epic {
	return []Epic{{ID: "e1", Label: "E1 · first", Workspace: true}, {ID: "e2", Label: "E2 · second"},
		{ID: "e3", Label: "E3 · empty"}}
}

func keys(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Kind+":"+r.Key)
	}
	return out
}

// Ported from hub_lines (task/hub.sh): the groups, needs-you first, done tasks only with ctrl-a, the columns.
func TestRows(t *testing.T) {
	cases := []struct {
		name string
		o    Opts
		want []string
	}{
		{"by epic", Opts{Epics: epics()},
			[]string{"epic:e1", "task:t-b", "task:t-a", "epic:e2", "task:t-c", "epic:e3"}},
		{"closed", Opts{Epics: epics(), Closed: true},
			[]string{"epic:e1", "task:t-b", "task:t-a", "epic:e2", "task:t-c", "task:t-d", "epic:e3"}},
		{"by column", Opts{Epics: epics(), Column: true},
			[]string{"col:planned", "task:t-c", "col:in progress", "task:t-a", "col:review", "task:t-b", "col:test", "col:done"}},
		{"one epic", Opts{Epics: epics(), Column: true, Only: "e1"},
			[]string{"col:planned", "col:in progress", "task:t-a", "col:review", "task:t-b", "col:test", "col:done"}},
	}
	for _, c := range cases {
		got := keys(Rows(data(), c.o))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	tuitest.Golden(t, "rows", Text(Rows(data(), Opts{Epics: epics(), Closed: true})))
	tuitest.Golden(t, "columns", Text(Rows(data(), Opts{Epics: epics(), Column: true})))
}

// Ported from pick_lines_dirs (bin/task): the new row, the projects, then zoxide's folders but home, the
// projects again and the tasks' roots (40 at most).
func TestDirs(t *testing.T) {
	got := keys(Dirs([]string{"/h/p/a", "/h/p/b"}, []string{"/h", "/h/p/a", "/h/tasks/x", "/h/other", "/h/tasksx"},
		[]string{"/h/tasks"}, "/h"))
	want := []string{"new:-", "dir:/h/p/a", "dir:/h/p/b", "dir:/h/other"} // a prefix, as the bash
	if !slices.Equal(got, want) {
		t.Errorf("dirs %v, want %v", got, want)
	}
	var z []string
	for i := 0; i < 50; i++ {
		z = append(z, "/z/"+string(rune('a'+i%26))+strings.Repeat("x", i/26))
	}
	if n := len(Dirs(nil, z, nil, "/h")); n != 41 {
		t.Errorf("zoxide rows %d, want 40 + new", n-1)
	}
	tuitest.Golden(t, "dirs", Text(Dirs([]string{"/h/p/a"}, []string{"/h/other"}, nil, "/h")))
}

func TestMatch(t *testing.T) {
	cases := []struct {
		q, s string
		want bool
	}{
		{"tv2", "task-v2-tui", true},
		{"v2tui", "task-v2-tui", true},
		{"iut", "task-v2-tui", false},
		{"TUI", "task-v2-tui", false}, // smart case
		{"TUI", "task-TUI", true},
		{"task tui", "task-v2-tui", true},
		{"task zz", "task-v2-tui", false},
	}
	for _, c := range cases {
		if got := Match(c.q, c.s); got != c.want {
			t.Errorf("Match(%q, %q) = %v", c.q, c.s, got)
		}
	}
}

// Ported from hub_help (task/hub.sh): one column when narrow, two from 80.
func TestHelp(t *testing.T) {
	tuitest.Golden(t, "help-narrow", Help(60))
	tuitest.Golden(t, "help-wide", Help(100))
}

func model(f *tui.Fake, pane string) *Model {
	all := append(data(), board.StatusRow{ID: "t-e", Epic: "e1", Column: "test", Next: "qa"})
	return &Model{
		Load: func(_ context.Context, column, closed bool, _ PRs) ([]Row, []Epic) {
			rows := Rows(all, Opts{Column: column, Closed: closed, Only: pane, Epics: epics()})
			if !column && pane == "" {
				rows = append(rows, Dirs([]string{"/h/p/a"}, nil, nil, "/h")...)
			}
			return rows, epics()
		},
		Preview: func(_ context.Context, kind, key string, _, _ int) string { return "preview of " + kind + " " + key },
		Act:     f,
		Edit:    func(id string) tea.ExecCommand { return f.Interactive("edit", id) },
		Pane:    pane, Cols: 120, Lines: 30, Fixed: true,
		exec: func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
			return func() tea.Msg { return fn(c.Run()) }
		},
	}
}

func sel(m *Model) string { r := m.Selected(); return r.Kind + ":" + r.Key }

func TestKeys(t *testing.T) {
	f := &tui.Fake{Out: map[string]string{
		"autopark --dry-run":      "would park t-c\n",
		"relink t-a 123 --rename": "t-a → 123-x\n",
		"act park t-b":            "parked t-b\n",
		"close t-b":               "  api: 1 commit not merged\nClose t-b? [y/N] \nbaton: cancelled (no terminal?)\n",
	}, Err: map[string]error{"close t-b": errors.New("exit status 1")}}
	m := model(f, "")
	tuitest.Drive(m, m.Init())
	if sel(m) != "epic:e1" || !strings.Contains(m.Frame(), "preview of epic e1") {
		t.Fatalf("start: %s\n%s", sel(m), m.Frame())
	}
	steps := []struct {
		key, sel string
		calls    []string
		ask      string
	}{
		{"down", "task:t-b", nil, ""},
		{"y", "task:t-b", []string{"act advance t-b"}, ""},
		{"h", "task:t-b", []string{"cycle t-b --history"}, ""},
		{"p", "task:t-b", []string{"act park t-b"}, ""}, // no question
		{"q", "task:t-b", nil, ""},                      // the output goes
		{"z", "task:t-b", []string{"act undo t-b"}, ""},
		{"a", "task:t-b", []string{"act ask t-b"}, ""},
		{"x", "task:t-b", []string{"close t-b"}, "close t-b anyway (worktrees go, branches stay)?"},
		{"esc", "task:t-b", nil, ""},
		{"x", "task:t-b", []string{"close t-b"}, "close t-b anyway (worktrees go, branches stay)?"},
		{"s", "task:t-b", []string{"close t-b --yes"}, ""}, // s(im) is a yes too
		{"s", "task:t-b", nil, "stage for t-b › "},
		{"down", "task:t-b", nil, "stage for t-b › "},
		{"enter", "task:t-b", []string{"act stage t-b check"}, ""},
		{"s", "task:t-b", nil, "stage for t-b › "},
		{"x", "task:t-b", []string{"act stage t-b discarded"}, ""},
		{"m", "task:t-b", nil, "move t-b to › "},
		{"down", "task:t-b", nil, "move t-b to › "},
		{"enter", "task:t-b", []string{"move t-b e2"}, ""},
		{"down", "task:t-a", nil, ""},
		{"e", "task:t-a", []string{"exec edit t-a"}, ""},
		{"L", "task:t-a", nil, "ticket for t-a (Azure number or owner/repo#n): "},
		{"1", "task:t-a", nil, "ticket for t-a (Azure number or owner/repo#n): "},
		{"2", "task:t-a", nil, "ticket for t-a (Azure number or owner/repo#n): "},
		{"3", "task:t-a", nil, "ticket for t-a (Azure number or owner/repo#n): "},
		{"enter", "task:t-a", []string{"relink t-a 123 --rename"}, "apply it?"},
		{"y", "task:t-a", []string{"relink t-a 123 --rename --yes"}, ""},
		{"A", "task:t-a", []string{"autopark --dry-run"}, "park these?"},
		{"y", "task:t-a", []string{"autopark"}, ""},
		{"up", "task:t-b", nil, ""},
		{"up", "epic:e1", nil, ""},
		{"S", "epic:e1", []string{"epic sync e1"}, ""},
		{"X", "epic:e1", nil, "close the epic e1 (archives it)?"},
		{"y", "epic:e1", []string{"epic close e1"}, ""},
		{"y", "epic:e1", nil, ""}, // nothing for y on an epic row
	}
	for i, s := range steps {
		before := len(f.Called())
		tuitest.Send(m, tuitest.Key(s.key))
		if sel(m) != s.sel {
			t.Errorf("%d %s: selected %s, want %s", i, s.key, sel(m), s.sel)
		}
		if calls := f.Called()[before:]; !slices.Equal(calls, s.calls) {
			t.Errorf("%d %s: calls %v, want %v", i, s.key, calls, s.calls)
		}
		if m.Ask() != s.ask {
			t.Errorf("%d %s: ask %q, want %q", i, s.key, m.Ask(), s.ask)
		}
	}
	if !strings.Contains(m.Frame(), "nothing for y on a epic row") {
		t.Errorf("no message for an unbound key:\n%s", m.Frame())
	}
}

// A task moved to done leaves the list and the selection falls on its neighbour: z still takes back that move.
func TestUndoAfterItLeft(t *testing.T) {
	f := &tui.Fake{}
	m := model(f, "")
	load, left := m.Load, false
	m.Load = func(ctx context.Context, column, closed bool, prs PRs) ([]Row, []Epic) {
		rows, eps := load(ctx, column, closed, prs)
		if left {
			rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Key == "t-b" })
		}
		return rows, eps
	}
	tuitest.Drive(m, m.Init())
	left = true
	for _, k := range []string{"down", "s", "d"} {
		tuitest.Send(m, tuitest.Key(k))
	}
	if sel(m) == "task:t-b" {
		t.Fatal("t-b did not leave")
	}
	left = false
	tuitest.Send(m, tuitest.Key("z"))
	if c := f.Called(); !slices.Equal(c, []string{"act stage t-b done", "act undo t-b"}) || sel(m) != "task:t-b" {
		t.Errorf("calls %q, selected %s", c, sel(m))
	}
}

// x on a merged and clean task closes it with no question.
func TestCloseMerged(t *testing.T) {
	f := &tui.Fake{Out: map[string]string{"close t-b": "t-b closed\n"}}
	m := model(f, "")
	tuitest.Drive(m, m.Init())
	tuitest.Send(m, tuitest.Key("down"))
	tuitest.Send(m, tuitest.Key("x"))
	if m.Ask() != "" || len(f.Called()) != 1 || !strings.Contains(m.Frame(), "t-b closed") {
		t.Errorf("ask %q, calls %v\n%s", m.Ask(), f.Called(), m.Frame())
	}
}

// enter, R, C, n, N leave the popup and run on the terminal (fzf's become).
func TestBecome(t *testing.T) {
	cases := []struct {
		keys []string
		want []string
	}{
		{[]string{"enter"}, []string{"epic", "open", "e1"}},
		{[]string{"down", "enter"}, []string{"open", "t-b"}},
		{[]string{"down", "R", "down", "enter"}, []string{"agent", "t-b", "reviewer", "--focus"}},
		{[]string{"C"}, []string{"agent", "e1", "controller", "--focus"}},
		{[]string{"n"}, []string{"new-wizard"}},
		{[]string{"N"}, []string{"epic", "new"}},
		{[]string{"/", "n", "e", "w", " ", "t", "a", "s", "k", "enter"}, []string{"new-wizard"}},
		{[]string{"/", "p", "/", "a", "enter"}, []string{"open", "/h/p/a"}},
	}
	for _, c := range cases {
		f := &tui.Fake{}
		m := model(f, "")
		tuitest.Drive(m, m.Init())
		for _, k := range c.keys {
			tuitest.Send(m, tuitest.Key(k))
		}
		if !slices.Equal(m.Become, c.want) || len(f.Called()) != 0 {
			t.Errorf("%v: become %v, calls %v; want %v", c.keys, m.Become, f.Called(), c.want)
		}
	}
}

// / searches (every key types, esc clears and gives the keys back); ctrl-a shows done tasks; ctrl-g does nothing:
// the popup stays by epic, the columns are the pane's (as the bash hub since the hub pane).
func TestSearchAndToggles(t *testing.T) {
	f := &tui.Fake{}
	m := model(f, "")
	parks := 0
	m.Autopark = func(context.Context, bool) string { parks++; return "" }
	tuitest.Drive(m, m.Init())
	if parks != 1 {
		t.Errorf("the popup's start auto-parks %d times, want 1", parks)
	}
	for _, k := range []string{"/", "q", "a"} { // q types after /
		tuitest.Send(m, tuitest.Key(k))
	}
	if m.Query() != "qa" || sel(m) != "task:t-e" || len(m.visible()) != 1 {
		t.Errorf("search: %q %s %d", m.Query(), sel(m), len(m.visible()))
	}
	tuitest.Send(m, tuitest.Key("backspace"))
	if m.Query() != "q" {
		t.Errorf("backspace: %q", m.Query())
	}
	tuitest.Send(m, tuitest.Key("esc"))
	if m.Query() != "" || len(f.Called()) != 0 {
		t.Errorf("esc: %q %v", m.Query(), f.Called())
	}
	tuitest.Send(m, tuitest.Key("ctrl+a"))
	if !strings.Contains(m.Frame(), "t-d") {
		t.Error("ctrl-a does not show done tasks")
	}
	tuitest.Send(m, tuitest.Key("ctrl+g"))
	if r := m.visible(); r[0].Kind == "col" {
		t.Errorf("ctrl-g regrouped the popup: first row %v", r[0])
	}
	tuitest.Send(m, tuitest.Key("?"))
	if !strings.Contains(m.Frame(), "start a role agent") {
		t.Error("? shows no help")
	}
	tuitest.Send(m, tuitest.Key("esc"))
	_, cmd := m.Update(tuitest.Key("q"))
	if cmd == nil || cmd() == nil {
		t.Error("q does not quit")
	}
}

// The pane: one epic by column, the preview hidden (ctrl-p), q and esc do not close it, become keys run in it,
// the refresher reloads and auto-parks.
func TestPane(t *testing.T) {
	f := &tui.Fake{}
	m := model(f, "e1")
	m.Label = "E1 · first"
	m.Refresh = 1
	parks := 0
	m.Autopark = func(context.Context, bool) string { parks++; return "" }
	m.Every = 1
	tuitest.Drive(m, m.Init())
	fr := m.Frame()
	if strings.Contains(fr, "preview of") || !strings.Contains(fr, "E1 · first · Azure/GitHub columns") ||
		strings.Contains(fr, "t-c") {
		t.Errorf("pane frame:\n%s", fr)
	}
	tuitest.Send(m, tuitest.Key("ctrl+p"))
	if !strings.Contains(m.Frame(), "preview of") {
		t.Error("ctrl-p does not show the preview")
	}
	for _, k := range []string{"q", "esc"} {
		if _, cmd := m.Update(tuitest.Key(k)); cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Errorf("%s closes the pane", k)
			}
		}
	}
	tuitest.Send(m, tuitest.Key("down"))
	tuitest.Send(m, tuitest.Key("down"))
	tuitest.Send(m, tuitest.Key("enter"))
	if c := f.Called(); len(c) != 1 || c[0] != "exec open t-a" || m.Become != nil {
		t.Errorf("enter in the pane: %v %v", c, m.Become)
	}
	tuitest.Send(m, refreshMsg{m.gen})
	if parks != 1 {
		t.Errorf("auto-park runs %d", parks)
	}
	_, cmd := m.Update(tuitest.Key("ctrl+c"))
	if cmd == nil || cmd() == nil {
		t.Error("ctrl-c does not end the pane")
	}
}

// The frame: list on the left, the selected row marked, the preview on the right; a resize redraws.
func TestFrame(t *testing.T) {
	m := model(&tui.Fake{}, "")
	m.Cols, m.Lines = 100, 16
	tuitest.Drive(m, m.Init())
	tuitest.Send(m, tuitest.Key("down"))
	tuitest.Golden(t, "frame", m.Frame())
	var lines []string
	m.Trace = func(s string) { lines = append(lines, s) }
	m.View()
	m.View()
	m.Fixed = false
	tuitest.Send(m, tea.WindowSizeMsg{Width: 60, Height: 10})
	m.View()
	if !slices.Equal(lines, []string{"write", "write"}) {
		t.Errorf("trace %v", lines)
	}
	for _, l := range strings.Split(m.Frame(), "\n") {
		if w := len([]rune(tui.Strip(l))); w > 60 {
			t.Errorf("line wider than 60: %d", w)
		}
	}
}

// A success is one line that goes by itself or with the next key, which still acts; a failure takes the full screen
// and its key only goes back; the history (asked for) is whole.
func TestStatusAndErrors(t *testing.T) {
	f := &tui.Fake{Out: map[string]string{"act advance t-b": "table\n▸ t-b: plan approved\n",
		"act advance t-a": "baton: t-a: nothing to confirm (no plan or stage proposed)\n", "act park t-b": "why\n! busy\n",
		"cycle t-b --history": "one\ntwo\n", "autopark --dry-run": ""},
		Err: map[string]error{"act park t-b": errors.New("exit status 1"), "act advance t-a": errors.New("exit status 1")}}
	m := model(f, "")
	tuitest.Drive(m, m.Init())
	press := func(ks ...string) {
		for _, k := range ks {
			tuitest.Send(m, tuitest.Key(k))
		}
	}
	has := func(what string, want, not []string) {
		t.Helper()
		fr := m.Frame()
		for _, s := range want {
			if !strings.Contains(fr, s) {
				t.Errorf("%s: lacks %q:\n%s", what, s, fr)
			}
		}
		for _, s := range not {
			if strings.Contains(fr, s) {
				t.Errorf("%s: has %q:\n%s", what, s, fr)
			}
		}
	}
	press("down", "y")
	has("success", []string{"t-b: plan approved", "preview of"}, []string{"enter to go back", "table"})
	old := m.statusN
	press("y")
	tuitest.Send(m, statusMsg{old}) // the first line's time is over: the second one stays
	has("a later line", []string{"t-b: plan approved"}, nil)
	tuitest.Send(m, statusMsg{m.statusN})
	has("time over", nil, []string{"plan approved"})
	press("y", "down")
	has("next key", nil, []string{"plan approved"})
	if sel(m) != "task:t-a" {
		t.Errorf("the key after a success did not act: %s", sel(m))
	}
	press("y")
	has("nothing proposed", []string{"t-a: nothing to confirm"}, []string{"enter to go back"})
	press("A")
	has("nothing to park", []string{"nothing to park"}, []string{"enter to go back"})
	press("up", "p")
	has("failure", []string{"why", "busy", "enter to go back"}, nil)
	press("down")
	has("after a failure", []string{"preview of task t-b"}, []string{"enter to go back"})
	press("h")
	has("history", []string{"one", "two", "enter to go back"}, nil)
	press("down")
	if sel(m) != "task:t-a" || m.out != "" {
		t.Errorf("the key after the history did not act: %s", sel(m))
	}
	tuitest.Send(m, execMsg{what: "edit t-a", err: errors.New("exit status 2")})
	has("a failed command on the terminal", []string{"edit t-a: exit status 2", "enter to go back"}, nil)
}

// A long failure is wrapped: its cause is at the end of the line.
func TestErrorWraps(t *testing.T) {
	long := "task: 1 worktree(s) not removed; the task stays open (fix them and run task close again) · " +
		"git worktree remove /a/long/path/to/the/worktree/of/the/task: exit status 128: fatal: cannot remove a locked working tree"
	f := &tui.Fake{Out: map[string]string{"close t-b": "task: cancelled (no terminal?)\n", "close t-b --yes": long + "\n"},
		Err: map[string]error{"close t-b": errors.New("exit status 1"), "close t-b --yes": errors.New("exit status 1")}}
	m := model(f, "")
	m.Cols = 100
	tuitest.Drive(m, m.Init())
	for _, k := range []string{"down", "x", "y"} {
		tuitest.Send(m, tuitest.Key(k))
	}
	fr := m.Frame()
	if got := strings.Join(strings.Fields(tui.Strip(fr)), " "); !strings.Contains(got, "cannot remove a locked working tree enter to go back") {
		t.Errorf("the cause is not shown:\n%s", fr)
	}
	for _, l := range strings.Split(fr, "\n") {
		if n := len([]rune(tui.Strip(l))); n > 100 {
			t.Errorf("a line of %d columns: %q", n, l)
		}
	}
}

// failing is a command on the terminal that prints its error there.
type failing struct{ errw io.Writer }

func (f *failing) SetStdin(io.Reader)    {}
func (f *failing) SetStdout(io.Writer)   {}
func (f *failing) SetStderr(w io.Writer) { f.errw = w }
func (f *failing) Run() error {
	_, _ = io.WriteString(f.errw, "task: the real cause\n")
	return errors.New("exit status 1")
}

// The pane: a failed command waits on the terminal, where its message is; back in the hub, one line.
func TestHeldFailure(t *testing.T) {
	var errw strings.Builder
	in := strings.NewReader("\nq")
	h := &held{ExecCommand: &failing{}}
	h.SetStdin(in)
	h.SetStderr(&errw)
	if err := h.Run(); err == nil || errw.String() != "task: the real cause\n\nenter to go back " || in.Len() != 1 {
		t.Errorf("held: %v %q, %d bytes left", err, errw.String(), in.Len())
	}
	m := model(&tui.Fake{}, "e1")
	tuitest.Drive(m, m.Init())
	tuitest.Send(m, execMsg{what: "open t1", err: errors.New("exit status 1"), read: h.read})
	if fr := m.Frame(); !strings.Contains(fr, "open t1: exit status 1") || strings.Contains(fr, "enter to go back") {
		t.Errorf("frame:\n%s", fr)
	}
}
