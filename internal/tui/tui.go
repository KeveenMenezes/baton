// Package tui is what the screens share: the palette of the bash task's panels, text cutting by characters (the
// bash ${#s}), the Actions port the screens act through and the program runner. Each screen is a subpackage with a
// pure frame function (golden-tested) and a Bubble Tea model; the data comes from loaders the cli injects, the
// actions from Actions (baton itself for the commands it runs, the bash task for the rest: ADR 0010, 0011).
package tui

import (
	"context"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// The palette of the bash panels (task/visual.sh, task/board.sh): one color per stage, the same everywhere.
const (
	Reset   = "\033[0m"
	Bold    = "\033[1m"
	Inverse = "\033[7m"
	EL      = "\033[K"                 // erase to end of line: the bash frames end every line with it
	Cyan    = "\033[38;2;41;184;219m"  // build, the board's accent
	Amber   = "\033[38;2;255;192;102m" // check, the work account
	Green   = "\033[38;2;152;195;121m" // ship
	Teal    = "\033[38;2;86;182;194m"  // done, the personal account
	Red     = "\033[38;2;244;71;71m"   // blocked, failed
	Dim     = "\033[38;2;107;107;107m" // idle, paused, hints
)

// StageColor is a stage's color ("" for an exit or none).
func StageColor(stage string) string {
	switch stage {
	case "build":
		return Cyan
	case "check":
		return Amber
	case "ship":
		return Green
	}
	return ""
}

// Cut cuts s to w characters (… when cut) and pads it with spaces to w. Ported from board_cut (dotfiles
// task/board.sh): characters, not cells, as bash counts them.
func Cut(s string, w int) string {
	if w < 1 {
		return ""
	}
	n := utf8.RuneCountInString(s)
	if n > w {
		r := []rune(s)
		s = string(r[:w-1]) + "…"
		n = w
	}
	return s + strings.Repeat(" ", w-n)
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Strip drops the color codes (the bash sed 's/\x1b\[[0-9;]*m//g').
func Strip(s string) string { return sgr.ReplaceAllString(s, "") }

// LastLine is the last non-blank line of a command's output without colors: what the bash panels showed of an
// action ($(task … 2>&1 | sed 's/\x1b…//g' | grep -v '^$' | tail -1)).
func LastLine(out string) string {
	lines := strings.Split(Strip(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return lines[i]
		}
	}
	return ""
}

// Actions is how a screen acts on tasks: open, park, approve, stage… The cli's adapter runs baton itself for the
// commands it has (Phase 5a), the bash task (adapter bashtask) for the rest; tests use Fake.
type Actions interface {
	// Run runs one command and returns what it printed (stdout and stderr together).
	Run(ctx context.Context, args ...string) (string, error)
	// Interactive is a command that takes the terminal (an editor, a wizard); the screen runs it with tea.Exec.
	Interactive(args ...string) tea.ExecCommand
}

// Program runs a screen on the terminal: alternate screen (the View asks for it), raw input, restored on exit,
// ctrl-c and kill (Bubble Tea does it). in and out are the terminal (nil: the process's).
func Program(m tea.Model, in io.Reader, out io.Writer, opts ...tea.ProgramOption) *tea.Program {
	if in != nil {
		opts = append(opts, tea.WithInput(in))
	}
	if out != nil {
		opts = append(opts, tea.WithOutput(out))
	}
	return tea.NewProgram(m, opts...)
}

// Lines joins frame lines with \n.
func Lines(l []string) string { return strings.Join(l, "\n") }

// Timers off makes Tick and Every return a TimerMsg at once instead of waiting: the tests (tuitest) drive the
// screens and send the timers' messages themselves.
var timersOff bool

// TimerMsg is what a timer returns while timers are off.
type TimerMsg struct{}

// TimersOff is called by tuitest.
func TimersOff() { timersOff = true }

// Tick is tea.Tick, unless timers are off.
func Tick(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	if timersOff {
		return func() tea.Msg { return TimerMsg{} }
	}
	return tea.Tick(d, fn)
}

// Every is tea.Every, unless timers are off.
func Every(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	if timersOff {
		return func() tea.Msg { return TimerMsg{} }
	}
	return tea.Every(d, fn)
}
