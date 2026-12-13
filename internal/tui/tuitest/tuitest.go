// Package tuitest helps the screens' tests: golden frames (go test -update rewrites them) and keys as messages.
package tuitest

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// Golden compares got with testdata/<name>.golden (colors kept, visible as \x1b).
func Golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name+".golden")
	if *update {
		_ = os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs:\n%s\nwant\n%s", name, got, want)
	}
}

// Key is a key press as Bubble Tea delivers it: one character, or a name (enter, esc, up, down, left, right,
// tab, backspace) or ctrl+<letter>.
func Key(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	if len(k) > 5 && k[:5] == "ctrl+" {
		return tea.KeyPressMsg{Code: rune(k[5]), Mod: tea.ModCtrl}
	}
	r := []rune(k)
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// Drive runs cmd (and the commands it returns, depth-first, Batch included) into m: what the program would do,
// without the timers (tui.Tick / tui.Every: their messages are sent by the test).
func Drive(m tea.Model, cmd tea.Cmd) tea.Model {
	for _, msg := range run(cmd) {
		var next tea.Cmd
		m, next = m.Update(msg)
		m = Drive(m, next)
	}
	return m
}

// Send delivers msg and runs what it returns.
func Send(m tea.Model, msg tea.Msg) tea.Model {
	m, cmd := m.Update(msg)
	return Drive(m, cmd)
}

func init() { tui.TimersOff() }

func run(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	switch m := msg.(type) {
	case tui.TimerMsg:
		return nil // a timer: left to the test
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range m {
			out = append(out, run(c)...)
		}
		return out
	case tea.QuitMsg:
		return nil
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}
