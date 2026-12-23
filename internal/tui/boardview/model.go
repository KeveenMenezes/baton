package boardview

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// Help is the message ? shows.
const Help = "o/enter open · u up · " + tui.ActionHelp + " · c stage tags · A auto-park · r refresh · q quit"

// Model is the live board. Ported from cmd_board's loop (task/board.sh): data off screen, the frame rebuilt only
// when something changed (Bubble Tea writes only the cells that changed), alternate screen restored on q, ctrl-c
// and kill, resize redraws.
type Model struct {
	// Load reads the rows (with prs, the PR state too: the first load skips it, gh can be slow).
	Load func(ctx context.Context, prs bool) ([]board.StatusRow, error)
	Act  tui.Actions
	// Autopark runs the epic's auto-park and returns its last parked/kept line ("" for none); force is the A key
	// (it runs even when baton watch keeps the stamp fresh). nil: no auto-park.
	Autopark func(ctx context.Context, force bool) string
	Title    string
	Account  string
	WIP      int
	Interval time.Duration // between reloads (TASK_BOARD_INTERVAL)
	Every    time.Duration // between auto-parks (TASK_AUTOPARK_EVERY)
	LastAuto time.Time     // the last auto-park (--defer-autopark: now)
	Cols     int           // the size; Fixed keeps it (BOARD_COLS / BOARD_LINES, tests)
	Lines    int
	Fixed    bool
	Cycle    bool // the cycle stage tags (BOARD_CYCLE_TAG=1)
	Now      func() time.Time
	Trace    func(string) // BOARD_TRACE: "reload" per data load, "write" per changed frame

	rows      []board.StatusRow
	prep      Prepared
	loaded    bool
	sel       string
	col, row  int
	msg       string
	gen       int
	shown     string
	quitting  bool
	autoForce bool
	picking   string // s: the task whose stage the next key picks
}

type loadedMsg struct {
	rows []board.StatusRow
	auto string
	gen  int
}
type reloadMsg struct{ gen int }
type clockMsg struct{}
type actedMsg struct{ msg string }

func (m *Model) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Model) trace(s string) {
	if m.Trace != nil {
		m.Trace(s)
	}
}

// Init loads the data and starts the clock.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.load(), m.clock())
}

func (m *Model) clock() tea.Cmd {
	return tui.Every(time.Minute, func(time.Time) tea.Msg { return clockMsg{} })
}

// load reads the data off screen, after the auto-park when it is due.
func (m *Model) load() tea.Cmd {
	m.gen++
	gen, prs, force := m.gen, m.loaded, m.autoForce
	auto := m.Autopark != nil && (force || m.now().Sub(m.LastAuto) >= m.Every)
	if auto {
		m.LastAuto = m.now()
	}
	m.autoForce = false
	return func() tea.Msg {
		ctx := context.Background()
		msg := ""
		if auto {
			if out := m.Autopark(ctx, force); out != "" {
				msg = "auto-park: " + tui.Strip(out)
			}
		}
		rows, _ := m.Load(ctx, prs) // a failed read is an empty board, as the bash ${rows:-[]}
		return loadedMsg{rows: rows, auto: msg, gen: gen}
	}
}

func (m *Model) act(args ...string) tea.Cmd {
	return func() tea.Msg {
		out, _ := m.Act.Run(context.Background(), args...)
		return actedMsg{tui.LastLine(out)}
	}
}

// Update handles the data, the clock, the size and the keys.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case loadedMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.rows = msg.rows
		m.prep = Prepare(m.rows, m.Cycle)
		if msg.auto != "" {
			m.msg = msg.auto
		}
		first := !m.loaded
		m.loaded = true
		m.trace("reload")
		gen := m.gen
		next := tui.Tick(m.Interval, func(time.Time) tea.Msg { return reloadMsg{gen} })
		if first { // the PR state follows at once
			return m, m.load()
		}
		return m, next
	case reloadMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		return m, m.load()
	case clockMsg:
		return m, m.clock()
	case actedMsg:
		m.msg = msg.msg
		return m, m.load()
	case tea.WindowSizeMsg:
		if !m.Fixed {
			m.Cols, m.Lines = msg.Width, msg.Height
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(k string) (tea.Model, tea.Cmd) {
	m.fix()
	ids := m.prep.IDs(m.col)
	m.msg = ""
	if id := m.picking; id != "" && k != "ctrl+c" {
		m.picking = ""
		if args := tui.ActStage(id, k); args != nil {
			return m, m.act(args...)
		}
		m.msg = "no stage picked"
		return m, nil
	}
	if args := tui.Act(m.sel, k); args != nil {
		if m.sel == "" {
			return m, m.load()
		}
		return m, m.act(args...)
	}
	switch k {
	case "q", "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "j", "down":
		if m.row < len(ids)-1 {
			m.row++
		}
		m.sel = at(ids, m.row)
	case "k", "up":
		if m.row > 0 {
			m.row--
		}
		m.sel = at(ids, m.row)
	case "h", "left":
		if m.col > 0 {
			m.col--
		}
		m.sel, m.row = "", 0
	case "l", "right":
		if m.col < len(Columns)-1 {
			m.col++
		}
		m.sel, m.row = "", 0
	case "enter", "o":
		if m.sel != "" {
			return m, m.act("open", m.sel)
		}
		return m, m.load()
	case "u":
		if m.sel != "" {
			return m, m.act("open", m.sel, "--no-focus")
		}
		return m, m.load()
	case tui.KeyStage:
		if m.sel != "" {
			m.picking, m.msg = m.sel, m.sel+" "+tui.StageMenu()
		}
	case "A":
		m.autoForce = true
		return m, m.load()
	case "r":
		return m, m.load()
	case "c":
		m.Cycle = !m.Cycle
		m.prep = Prepare(m.rows, m.Cycle)
	case "?":
		m.msg = Help
	}
	return m, nil
}

func at(ids []string, i int) string {
	if i >= 0 && i < len(ids) {
		return ids[i]
	}
	return ""
}

// fix makes the selection follow its task across columns, else clamps it to the column.
func (m *Model) fix() {
	if m.sel != "" {
		if c := m.prep.ColumnOf(m.sel); c >= 0 {
			m.col = c
		}
	}
	ids := m.prep.IDs(m.col)
	if len(ids) == 0 {
		m.sel = ""
		return
	}
	if m.sel != "" {
		for i, id := range ids {
			if id == m.sel {
				m.row = i
			}
		}
	}
	m.row = max(0, min(m.row, len(ids)-1))
	m.sel = ids[m.row]
}

// Frame is the board as it is now.
func (m *Model) Frame() string {
	m.fix()
	return Frame(m.prep, Opts{Title: m.Title, Account: m.Account, Sel: m.sel, Msg: m.msg,
		Clock: m.now().Format("15:04"), WIP: m.WIP, Cols: m.Cols, Lines: m.Lines})
}

// View is the frame on the alternate screen.
func (m *Model) View() tea.View {
	if m.quitting {
		return tea.View{}
	}
	f := m.Frame()
	if f != m.shown {
		m.shown = f
		m.trace("write")
	}
	v := tea.NewView(strings.ReplaceAll(f, tui.EL, ""))
	v.AltScreen = true
	return v
}

// Selected is the selected task ("" for none).
func (m *Model) Selected() string { m.fix(); return m.sel }
