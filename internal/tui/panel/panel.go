// Package panel is the loop the cycle and map panels share: a full-pane frame redrawn only when its inputs, the
// size or the message line change, r redraws, ctrl-c quits, any other key goes to the screen. q does nothing: these
// panes stay open, and a stray q would kill them.
// Ported from panel_watch (dotfiles task/cycle.sh).
package panel

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui"
)

// Msg sets the message line (PANEL_MSG): what a key says, or the last line of the action it ran.
type Msg string

// Say is a command that sets the message line.
func Say(s string) tea.Cmd { return func() tea.Msg { return Msg(s) } }

// Model is a panel. Sig changes when the frame can change (its files; read every second); Frame draws it for a
// size; Key handles every key but r and q (nil: none).
type Model struct {
	Sig   func() string
	Frame func(cols, lines int) string
	Key   func(key string) tea.Cmd
	// Pending says Key waits for a second key (the stage picker, a confirmation): then the next key goes there
	// whatever it is, q, r and esc too, so that nothing stays armed behind a message line that is gone.
	Pending func() bool

	Cols  int
	Lines int
	Fixed bool          // the size from BOARD_COLS/BOARD_LINES: resizes are ignored
	Every time.Duration // how often Sig is read (1 s)
	Trace func(string)  // PANEL_TRACE: "write" for every frame written

	msg, last, frame, shown string
	quitting                bool
}

type tickMsg struct{}

func (m *Model) tick() tea.Cmd {
	every := m.Every
	if every <= 0 {
		every = time.Second
	}
	return tui.Tick(every, func(time.Time) tea.Msg { return tickMsg{} })
}

// Init draws the first frame and starts the clock.
func (m *Model) Init() tea.Cmd {
	m.redraw(false)
	return m.tick()
}

// redraw rebuilds the frame when the signature (inputs, size, message) changed, or always when forced.
func (m *Model) redraw(force bool) {
	sig := ""
	if m.Sig != nil {
		sig = m.Sig()
	}
	sig = sig + " " + strconv.Itoa(m.Cols) + "x" + strconv.Itoa(m.Lines) + " " + m.msg
	if !force && sig == m.last {
		return
	}
	m.last = sig
	m.frame = Compose(m.Frame, m.Cols, m.Lines, m.msg)
}

// Compose is the panel's frame: the screen's frame cut to the pane (one line less, the shell's prompt line in the
// bash), and with a message the frame one line shorter still and the message in amber under it.
func Compose(frame func(cols, lines int) string, cols, lines int, msg string) string {
	if msg != "" {
		f := head(frame(cols, lines-1), lines-2)
		r := []rune(msg)
		if len(r) > cols-1 {
			r = r[:max(cols-1, 0)]
		}
		return f + "\n" + tui.Amber + string(r) + tui.Reset
	}
	return head(frame(cols, lines), lines-1)
}

func head(s string, n int) string {
	if n < 1 {
		return ""
	}
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(l) > n {
		l = l[:n]
	}
	return strings.Join(l, "\n")
}

// Update handles the clock, the size, the message line and the keys.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.redraw(false)
		return m, m.tick()
	case tea.WindowSizeMsg:
		if !m.Fixed {
			m.Cols, m.Lines = msg.Width, msg.Height
			m.redraw(false)
		}
	case Msg:
		m.msg = string(msg)
		m.redraw(true)
	case tea.KeyPressMsg:
		k := msg.String()
		if k != "ctrl+c" && m.Pending != nil && m.Pending() {
			cmd := m.Key(k)
			if cmd == nil {
				m.msg = ""
			}
			m.redraw(true)
			return m, cmd
		}
		switch k {
		case "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		case "q":
		case "r":
			m.msg = ""
			m.redraw(true)
		default:
			if m.Key != nil {
				if len([]rune(k)) == 1 || k == "?" {
					cmd := m.Key(k)
					m.redraw(true)
					return m, cmd
				}
			}
		}
	}
	return m, nil
}

// Message is the message line now.
func (m *Model) Message() string { return m.msg }

// Current is the frame now (with the bash's line ends: no EL; the live view and --once print it as is).
func (m *Model) Current() string { return m.frame }

// View is the frame on the alternate screen; "write" goes to the trace when it changed.
func (m *Model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	if m.frame != m.shown {
		m.shown = m.frame
		if m.Trace != nil {
			m.Trace("write")
		}
	}
	v := tea.NewView(m.frame)
	v.AltScreen = true
	return v
}
