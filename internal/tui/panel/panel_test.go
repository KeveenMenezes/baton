package panel

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

func lines(cols, n int) string {
	var l []string
	for i := 1; i <= n; i++ {
		l = append(l, strings.Repeat("x", min(cols, i)))
	}
	return strings.Join(l, "\n")
}

// Ported from panel_watch (dotfiles task/cycle.sh): the frame cut to the pane less a line; the message under it.
func TestCompose(t *testing.T) {
	if got := Compose(lines, 3, 4, ""); got != "x\nxx\nxxx" {
		t.Errorf("no message: %q", got)
	}
	if got := Compose(lines, 3, 4, "hello"); got != "x\nxx\n"+tui.Amber+"he"+tui.Reset {
		t.Errorf("message: %q", got)
	}
	if got := Compose(lines, 3, 1, ""); got != "" {
		t.Errorf("one line: %q", got)
	}
}

// The loop: the clock redraws only when Sig changes; a resize redraws (not with a fixed size); keys reach Key.
func TestModel(t *testing.T) {
	sig, draws := "a", 0
	var keys []string
	m := &Model{Sig: func() string { return sig }, Cols: 10, Lines: 5,
		Frame: func(c, _ int) string { draws++; return strings.Repeat("y", c) },
		Key:   func(k string) tea.Cmd { keys = append(keys, k); return Say("got " + k) }}
	var tm tea.Model = m
	tm = tuitest.Drive(tm, m.Init())
	tm = tuitest.Send(tm, tickMsg{})
	if draws != 1 {
		t.Errorf("same sig redrew: %d", draws)
	}
	sig = "b"
	tm = tuitest.Send(tm, tickMsg{})
	tm = tuitest.Send(tm, tea.WindowSizeMsg{Width: 4, Height: 5})
	if draws != 3 || tm.View().Content != "yyyy" {
		t.Errorf("draws %d, view %q", draws, tm.View().Content)
	}
	tm = tuitest.Send(tm, tuitest.Key("x"))
	if strings.Join(keys, ",") != "x" || m.Message() != "got x" {
		t.Errorf("keys %v msg %q", keys, m.Message())
	}
	tm = tuitest.Send(tm, tuitest.Key("enter")) // not a one-character key: not the screen's
	if len(keys) != 1 {
		t.Errorf("enter reached Key: %v", keys)
	}
	m.Fixed = true
	tm = tuitest.Send(tm, tea.WindowSizeMsg{Width: 9, Height: 9})
	if m.Cols != 4 {
		t.Errorf("fixed size changed: %d", m.Cols)
	}
	if _, cmd := tm.Update(tuitest.Key("ctrl+c")); cmd == nil {
		t.Error("ctrl+c does not quit")
	}
}
