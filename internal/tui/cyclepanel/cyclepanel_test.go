package cyclepanel

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

var (
	loc  = time.FixedZone("-03", -3*3600)
	base = time.Date(2026, 12, 13, 13, 49, 0, 0, loc)
)

func tr(from, to model.Stage, mins int) model.Transition {
	at := base.Add(time.Duration(mins) * time.Minute)
	return model.Transition{Stage: to, From: from, By: "user",
		Stamp: model.Stamp{At: at.Format("2006-01-02T15:04:05-0700"), TS: at.Unix()}}
}

// busy is a task in ship with everything waiting on the user.
func busy() Data {
	return Data{ID: "8880-migracao-fees", Account: "wiipo",
		State: model.State{Stage: model.StageShip, PlanApproved: true, Check: "yes", Rounds: 1,
			StageLog: []model.Transition{tr("", model.StageBuild, 0), tr(model.StageBuild, model.StageCheck, 30),
				tr(model.StageCheck, model.StageBuild, 50), tr(model.StageBuild, model.StageCheck, 70),
				tr(model.StageCheck, model.StageShip, 90)},
			Ready: &model.Ready{Next: model.StageDone, From: model.StageShip, Note: "merged"}},
		Acc: []model.Criterion{{ID: "a1", Passes: true}, {ID: "a2", Passes: true}},
		Rev: []model.Finding{{ID: "f1", Severity: "minor", Status: "open"}, {ID: "f2", Severity: "blocking",
			Status: "fixed"}},
		HasRev: true,
		Map: cycle.Map{Nodes: []cycle.Node{{ID: "api", Status: "done"}, {ID: "db", Status: "failed"},
			{ID: "ui", Status: "doing"}}},
		HasMap: true,
		PR:     PR{Present: true, NewComments: 2, Stale: true, StaleSince: base.Add(95 * time.Minute)},
		Drafts: []string{"reply 11: thanks, fixed in abc", "nudge (copied, not posted): ping"}, Replies: 1,
		Nudge: true,
		Next: "Shipping: PR #12 open, waiting for the review of a colleague; the fee calculation moved to the " +
			"service layer.\n- stage ship · acceptance 2/2",
	}
}

func TestFrame(t *testing.T) {
	o := Opts{Loc: loc, Now: base.Add(2 * time.Hour)}
	plan := Data{ID: "task-v2-tui", Account: "personal", State: model.State{Stage: model.StageBuild,
		StageLog: []model.Transition{tr("", model.StageBuild, 0)},
		Ready:    &model.Ready{Kind: "plan", Next: model.StageBuild, Check: "no", CheckWhy: "small"}},
		Next: "Plan written; waiting for gate 1."}
	check := Data{ID: "t-check", Account: "wiipo", State: model.State{Stage: model.StageCheck,
		CheckPhase: model.PhaseTest, PlanApproved: true, Rounds: 2, EnvBlocked: []string{"dev db down"},
		StageLog: []model.Transition{tr("", model.StageBuild, 0), tr(model.StageBuild, model.StageCheck, 10)}},
		Acc: []model.Criterion{{ID: "a1"}, {ID: "a2", Passes: true}}}
	for _, c := range []struct {
		name string
		d    Data
		cols int
	}{
		{"busy", busy(), 100},
		{"busy-narrow", busy(), 30},
		{"plan", plan, 80},
		{"check", check, 80},
		{"unset", Data{ID: "t-new", Account: "wiipo"}, 80},
	} {
		tuitest.Golden(t, c.name, Frame(c.d, c.cols, o))
	}
}

func TestNextStepAndFold(t *testing.T) {
	note := "# t\n\n## Context\nx\n\n## Next step\nFirst line.\n\n<!-- auto:next -->\n- stage build\n## Log\n- y\n"
	if got := NextStep(note); got != "First line.\n- stage build" {
		t.Errorf("NextStep = %q", got)
	}
	for _, c := range []struct {
		text string
		w    int
		want string
	}{
		{"one two three", 7, "one |two |three"},
		{"abcdefghij", 4, "abcd|efgh|ij"},
		{"ação é boa", 5, "ação |é boa"},
		{"a\nb", 10, "a|b"},
	} {
		if got := strings.Join(Fold(c.text, c.w), "|"); got != c.want {
			t.Errorf("Fold(%q, %d) = %q, want %q", c.text, c.w, got, c.want)
		}
	}
}

// keys runs a sequence of keys; it returns the messages and the commands the Fake got.
func keys(t *testing.T, d Data, out map[string]string, now func() time.Time, seq ...string) ([]string, []string) {
	t.Helper()
	f := &tui.Fake{Out: out}
	k := &Keys{ID: d.ID, Load: func() Data { return d }, Act: f, Now: now}
	var msgs []string
	for _, s := range seq {
		cmd := k.Key(s)
		if cmd == nil {
			msgs = append(msgs, "")
			continue
		}
		msg, ok := cmd().(panel.Msg)
		if !ok {
			t.Fatalf("key %s: not a panel message", s)
		}
		msgs = append(msgs, string(msg))
	}
	return msgs, f.Called()
}

// Ported from the cycle_key cases of task/tests/unit.sh: the same messages and the same task commands.
func TestKeys(t *testing.T) {
	clock := base
	now := func() time.Time { return clock }
	planGate := Data{ID: "t", State: model.State{Stage: model.StageBuild, Ready: &model.Ready{Kind: "plan",
		Check: "yes"}}}
	build := Data{ID: "t", State: model.State{Stage: model.StageBuild, PlanApproved: true, Check: "yes"}}
	menu := tui.StageMenu()
	out := map[string]string{"act advance t": "plan approved\n\n", "act stage t build": "t: build", "act park t": "parked",
		"act undo t": "undone", "act ask t": "asked"}
	for _, c := range []struct {
		name  string
		d     Data
		seq   []string
		msgs  string
		calls string
	}{
		{"y advances", planGate, []string{"y"}, "plan approved", "act advance t"},
		{"k at the plan gate flips the proposal", planGate, []string{"k"}, "check: no", "stage t --check no"},
		{"k later flips the approved check", Data{ID: "t", State: model.State{Check: "no"}}, []string{"k"},
			"check: yes", "stage t --check yes"},
		{"s then a letter", build, []string{"s", "b"}, menu + "|t: build", "act stage t build"},
		{"s then nothing", build, []string{"s", "z"}, menu + "|no stage picked", ""},
		{"p parks at once", build, []string{"p"}, "parked", "act park t"},
		{"z undoes", build, []string{"z"}, "undone", "act undo t"},
		{"a asks the implementer", build, []string{"a"}, "asked", "act ask t"},
		{"d shows, then posts", busy(), []string{"d", "d"},
			"press d again to post: reply 11: thanks, fixed in abc;nudge (copied, not posted): ping|posted 1",
			"pr 8880-migracao-fees drafts --post --yes"},
		{"another key drops the drafts' confirmation", busy(), []string{"d", "?", "d"},
			"press d again to post: reply 11: thanks, fixed in abc;nudge (copied, not posted): ping|" + Help +
				"|press d again to post: reply 11: thanks, fixed in abc;nudge (copied, not posted): ping", ""},
		{"d with none", build, []string{"d"}, "no drafts", ""},
		{"? helps", build, []string{"?"}, Help, ""},
		{"c sends the comments", build, []string{"c"}, "", "pr t comments --send"},
		{"g is gone", build, []string{"g"}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := out
			if c.d.ID != "t" {
				o = map[string]string{"pr 8880-migracao-fees drafts --post --yes": "posted 1"}
			}
			msgs, calls := keys(t, c.d, o, now, c.seq...)
			if got := strings.Join(msgs, "|"); got != c.msgs {
				t.Errorf("messages %q, want %q", got, c.msgs)
			}
			if got := strings.Join(calls, ";"); got != c.calls {
				t.Errorf("calls %q, want %q", got, c.calls)
			}
		})
	}
}

func TestKeysPendingExpires(t *testing.T) {
	clock := base
	f := &tui.Fake{}
	k := &Keys{ID: "t", Load: build, Act: f, Now: func() time.Time { return clock }}
	k.Key("s")
	clock = clock.Add(61 * time.Second)
	k.Key("p")() // the picker is over: p parks
	if c := f.Called(); len(c) != 1 || c[0] != "act park t" {
		t.Errorf("calls %v", c)
	}
}

// The panel: a key redraws with its message; r clears it; q does nothing, ctrl-c quits.
func TestPanelKeys(t *testing.T) {
	sig := "a"
	d := build()
	f := &tui.Fake{}
	k := &Keys{ID: "t", Load: func() Data { return d }, Act: f, Now: func() time.Time { return base }}
	var trace []string
	m := &panel.Model{Sig: func() string { return sig }, Cols: 60, Lines: 20, Fixed: true, Key: k.Key,
		Frame: func(cols, _ int) string { return Frame(d, cols, Opts{Loc: loc, Now: base}) },
		Trace: func(s string) { trace = append(trace, s) }}
	var tm tea.Model = m
	tm = tuitest.Drive(tm, m.Init())
	_ = tm.View()
	tm = tuitest.Send(tm, tuitest.Key("?"))
	if m.Message() != Help || !strings.Contains(tm.View().Content, Help[:20]) {
		t.Fatalf("? message: %q", m.Message())
	}
	tm = tuitest.Send(tm, tuitest.Key("r"))
	if m.Message() != "" {
		t.Errorf("r keeps %q", m.Message())
	}
	_ = tm.View()
	_ = tm.View() // no change: no write
	if got := strings.Join(trace, ","); got != "write,write,write" {
		t.Errorf("trace %s", got)
	}
	if _, cmd := tm.Update(tuitest.Key("q")); cmd != nil {
		t.Error("q does something")
	}
	if _, cmd := tm.Update(tuitest.Key("ctrl+c")); cmd == nil {
		t.Error("ctrl-c does not quit")
	}
}

// A pending key (the stage picker, the drafts) is only for the next key, whatever it is: q, esc and r cancel it, so the
// key after them is an action again.
func TestPanelPendingCancelled(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"s q p", "act park t"},
		{"s esc p", "act park t"},
		{"s r d", ""}, // the drafts are shown, nothing moves
		{"s r c", "pr t comments --send"},
		{"s enter y", "act advance t"},
		{"d esc d", ""}, // shown again, not posted
		{"d r d", ""},
		{"d q d", ""},
		{"s d", "act stage t done"},
		{"d d", "pr t drafts --post --yes"},
	} {
		d := build()
		d.Drafts = []string{"PR #1: hello"}
		f := &tui.Fake{}
		k := &Keys{ID: "t", Load: func() Data { return d }, Act: f, Now: func() time.Time { return base }}
		m := &panel.Model{Cols: 60, Lines: 20, Fixed: true, Key: k.Key, Pending: func() bool { return k.Pending() != "" },
			Frame: func(int, int) string { return "frame" }}
		var tm tea.Model = m
		for _, key := range strings.Fields(c.keys) {
			tm = tuitest.Send(tm, tuitest.Key(key))
		}
		if got := strings.Join(f.Called(), ","); got != c.want {
			t.Errorf("%s: calls %q, want %q", c.keys, got, c.want)
		}
	}
}

func build() Data {
	return Data{ID: "t", Account: "wiipo", State: model.State{Stage: model.StageBuild, PlanApproved: true}}
}
