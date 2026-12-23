package hub

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// PRs is how fresh the PR badges of a load are.
type PRs int

// The loads: the first from the cache as it is (instant), then the cache for 5 min (start), then gh (ctrl-r).
const (
	CacheOnly PRs = iota
	Cached
	Fresh
)

// Header is the popup hub's header line; the pane's starts with the epic's label.
const Header = "enter open · " + tui.ActionHelp + " · x close · R role · L link ticket · n new task · / search · ? keys · q quit"

// PaneHeader is the pane's header after the epic's label.
const PaneHeader = " · Azure/GitHub columns · enter open · " + tui.ActionHelp + " · ? keys"

// Model is the hub. Ported from cmd_hub and hub_pane (task/hub.sh): fzf's list, search and preview, the actions of
// hub_act with their confirmations, selectors and prompt inside the screen.
type Model struct {
	// Load reads the rows (column: by Azure/GitHub column; closed: done tasks too) and the epics (the m selector).
	Load func(ctx context.Context, column, closed bool, prs PRs) ([]Row, []Epic)
	// Preview is the preview of a row at a size.
	Preview func(ctx context.Context, kind, key string, cols, lines int) string
	Act     tui.Actions
	// Edit is the editor on a task's note (e).
	Edit func(id string) tea.ExecCommand
	// Autopark runs the auto-park when its period is over: once on the popup's start, on the pane's timer.
	Autopark func(ctx context.Context, force bool) string
	Pane     string        // the pane's epic ("" : the popup hub)
	Label    string        // the pane's epic label (its header)
	Refresh  time.Duration // the pane's reloads (TASK_HUB_REFRESH)
	Every    time.Duration // the pane's auto-park (TASK_AUTOPARK_EVERY)
	Cols     int
	Lines    int
	Fixed    bool
	Trace    func(string)
	// Become is what the popup runs on the terminal after it quits (enter, R, C, n, N: fzf's become): the words of
	// a task command.
	Become []string

	exec func(tea.ExecCommand, tea.ExecCallback) tea.Cmd // tea.Exec; the tests run the command in place

	rows     []Row
	epics    []Epic
	column   bool
	closed   bool
	loaded   bool
	query    string
	search   bool // after /: every key types
	cur      int  // index in the visible rows
	sel      Row  // the selected row (kept across reloads)
	preview  string
	prevKey  string
	showPrev bool
	help     bool
	out      string // full screen: a failed action's output, or the history, shown until a key
	outErr   bool   // out is a failure: the key that leaves it does nothing else
	status   string // one line about the last action, shown until a key or statusFor
	statusN  int
	ask      *ask
	moved    string // the task of the last act done here, and when: z reaches it after it left the list
	movedAt  time.Time
	back     string // the task an undo brings back: the next load selects it
	gen      int
	lastAuto time.Time
	shown    string
	quitting bool
}

// ask is a question inside the screen: y/N (options nil, input false), a pick from options, or a line of text.
type ask struct {
	q       string
	pre     string // what came before the question (a dry run)
	options []string
	labels  []string
	keys    string // a letter per option picks it at once
	input   bool
	text    string
	cur     int
	then    func(answer string) tea.Cmd
}

type loadedMsg struct {
	rows  []Row
	epics []Epic
	gen   int
	prs   PRs
}
type previewMsg struct{ key, text string }
type refreshMsg struct{ gen int }
type statusMsg struct{ n int }
type actedMsg struct {
	args []string
	out  string
	err  error
	full bool // show the output whole (the history)
}
type execMsg struct {
	what string
	err  error
	read bool // its message was read on the terminal (held)
}

// statusFor is how long the line of a successful action stays.
const statusFor = 3 * time.Second

// say puts one line in the info line; the command takes it away later.
func (m *Model) say(s string) tea.Cmd {
	m.statusN++
	m.status = s
	n := m.statusN
	return tui.Tick(statusFor, func(time.Time) tea.Msg { return statusMsg{n} })
}

func (m *Model) fail(out string, err error) {
	if strings.TrimSpace(out) == "" {
		out = err.Error()
	}
	m.out, m.outErr = out, true
}

func (m *Model) trace(s string) {
	if m.Trace != nil {
		m.Trace(s)
	}
}

// Init loads the rows from the cache, then the PR state (fzf's start:reload).
func (m *Model) Init() tea.Cmd {
	m.column = m.Pane != ""
	m.showPrev = m.Pane == ""
	m.lastAuto = time.Now()
	if m.Pane == "" && m.Autopark != nil { // the popup: the auto-park timer on start (it skips inside its period)
		ap := m.Autopark
		return tea.Batch(m.load(CacheOnly), func() tea.Msg { ap(context.Background(), false); return nil })
	}
	return m.load(CacheOnly)
}

func (m *Model) load(prs PRs) tea.Cmd {
	m.gen++
	gen, column, closed := m.gen, m.column, m.closed
	return func() tea.Msg {
		rows, epics := m.Load(context.Background(), column, closed, prs)
		return loadedMsg{rows, epics, gen, prs}
	}
}

// visible is the rows the query keeps (fzf's fuzzy match on what a row shows, order kept: --no-sort).
func (m *Model) visible() []Row {
	if m.query == "" {
		return m.rows
	}
	var out []Row
	for _, r := range m.rows {
		if Match(m.query, ansi.Strip(r.Display)) {
			out = append(out, r)
		}
	}
	return out
}

// Match is fzf's fuzzy match: the query's characters in order, case-insensitive unless the query has a capital
// (smart case); spaces separate terms that must all match.
func Match(query, s string) bool {
	for _, term := range strings.Fields(query) {
		hay := s
		if strings.ToLower(term) == term {
			hay = strings.ToLower(s)
		}
		i := 0
		r := []rune(term)
		for _, c := range hay {
			if i < len(r) && c == r[i] {
				i++
			}
		}
		if i < len(r) {
			return false
		}
	}
	return true
}

func (m *Model) fix() {
	v := m.visible()
	if len(v) == 0 {
		m.cur, m.sel = 0, Row{}
		return
	}
	for i, r := range v {
		if r.Kind == m.sel.Kind && r.Key == m.sel.Key {
			m.cur = i
		}
	}
	m.cur = max(0, min(m.cur, len(v)-1))
	m.sel = v[m.cur]
}

func (m *Model) previewWidth() int {
	if m.Pane != "" {
		return m.Cols * 50 / 100
	}
	return m.Cols * 55 / 100
}

// wantPreview asks for the selected row's preview when it changed.
func (m *Model) wantPreview() tea.Cmd {
	if !m.showPrev || m.help || m.sel.Kind == "" || m.Preview == nil {
		return nil
	}
	k := m.sel.Kind + "\t" + m.sel.Key
	if k == m.prevKey {
		return nil
	}
	m.prevKey, m.preview = k, ""
	kind, key, w, h := m.sel.Kind, m.sel.Key, m.previewWidth()-2, m.Lines
	return func() tea.Msg { return previewMsg{k, m.Preview(context.Background(), kind, key, w, h)} }
}

func (m *Model) tick() tea.Cmd {
	if m.Pane == "" || m.Refresh <= 0 {
		return nil
	}
	gen := m.gen
	return tui.Tick(m.Refresh, func(time.Time) tea.Msg { return refreshMsg{gen} })
}

// Update handles the data, the size and the keys.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case loadedMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.rows, m.epics = msg.rows, msg.epics
		first := !m.loaded
		m.loaded = true
		m.trace("reload")
		if m.back != "" {
			m.sel, m.back = Row{Kind: "task", Key: m.back}, ""
		}
		m.fix()
		m.prevKey = "" // the preview follows the new data
		cmds := []tea.Cmd{m.wantPreview()}
		if first && msg.prs == CacheOnly {
			cmds = append(cmds, m.load(Cached))
		} else {
			cmds = append(cmds, m.tick())
		}
		return m, tea.Batch(cmds...)
	case previewMsg:
		if msg.key == m.prevKey {
			m.preview = msg.text
		}
		return m, nil
	case refreshMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		var cmds []tea.Cmd
		if m.Autopark != nil && m.Every > 0 && time.Since(m.lastAuto) >= m.Every {
			m.lastAuto = time.Now()
			ap := m.Autopark
			cmds = append(cmds, func() tea.Msg { ap(context.Background(), false); return nil })
		}
		return m, tea.Batch(append(cmds, m.load(Cached))...)
	case actedMsg:
		switch {
		case msg.err != nil && msg.args[0] == "act" && strings.Contains(msg.out, "nothing to "): // nothing proposed or to undo: no failure
			return m, m.say(tui.LastLine(msg.out))
		case msg.err != nil:
			m.fail(msg.out, msg.err)
		case msg.full && strings.TrimSpace(msg.out) != "":
			m.out, m.outErr = msg.out, false
			return m, nil
		default:
			m.remember(msg.args)
			s := tui.LastLine(msg.out)
			if s == "" {
				s = "done: " + strings.Join(msg.args, " ")
			}
			return m, tea.Batch(m.say(s), m.load(Cached))
		}
		return m, m.load(Cached)
	case statusMsg:
		if msg.n == m.statusN {
			m.status = ""
		}
		return m, nil
	case sayMsg:
		return m, m.say(string(msg))
	case execMsg:
		if msg.err != nil && msg.read {
			return m, tea.Batch(m.say("! "+msg.what+": "+msg.err.Error()), m.load(Cached))
		}
		if msg.err != nil {
			m.fail("", fmt.Errorf("%s: %w", msg.what, msg.err))
		}
		return m, m.load(Cached)
	case askMsg:
		then := msg.then
		m.ask = &ask{q: msg.q, pre: strings.TrimRight(msg.out, "\n"), then: func(string) tea.Cmd { return m.run(then...) }}
		return m, nil
	case tea.WindowSizeMsg:
		if !m.Fixed {
			m.Cols, m.Lines = msg.Width, msg.Height
			m.prevKey = ""
		}
		return m, m.wantPreview()
	case tea.KeyPressMsg:
		mm, cmd := m.key(msg)
		return mm, tea.Batch(cmd, m.wantPreview())
	}
	return m, nil
}

func (m *Model) quit() (tea.Model, tea.Cmd) {
	m.quitting = true
	return m, tea.Quit
}

// keys the hub binds (fzf: HUB_ALL_KEYS); the others type into the query.
const bound = "yspazhxeRmLSCXnNAq?"

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m.quit()
	}
	m.status = "" // the key goes on to its own work
	if m.out != "" {
		m.out = ""
		if m.outErr || m.ask != nil || k == "enter" || k == "esc" || k == "q" { // these only go back
			return m, nil
		}
	}
	if m.ask != nil {
		return m.answer(msg)
	}
	if k == "ctrl+p" && m.Pane != "" { // the pane's preview starts hidden
		m.showPrev = !m.showPrev
		m.help = false
		return m, nil
	}
	switch k {
	case "up", "ctrl+k", "ctrl+p":
		m.move(-1)
		return m, nil
	case "down", "ctrl+j", "ctrl+n":
		m.move(1)
		return m, nil
	case "pgup":
		m.move(-m.listHeight())
		return m, nil
	case "pgdown":
		m.move(m.listHeight())
		return m, nil
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			m.fix()
		}
		return m, nil
	case "esc":
		if m.search {
			m.search, m.query = false, ""
			m.fix()
			return m, nil
		}
		if m.help {
			m.help = false
			return m, nil
		}
		if m.Pane != "" { // the pane stays open: esc clears
			m.query = ""
			m.fix()
			return m, nil
		}
		return m.quit()
	case "enter":
		return m.enter()
	case "ctrl+a":
		if m.Pane == "" {
			m.closed = !m.closed
			return m, m.load(Cached)
		}
		return m, nil
	case "ctrl+r":
		return m, m.load(Fresh)
	}
	r := []rune(msg.Text)
	if len(r) != 1 || !unicode.IsPrint(r[0]) {
		return m, nil
	}
	if !m.search && strings.ContainsRune(bound, r[0]) {
		return m.action(k)
	}
	if !m.search && k == "/" {
		m.search = true
		return m, nil
	}
	m.query += string(r)
	m.cur = 0
	m.sel = Row{}
	m.fix()
	return m, nil
}

func (m *Model) move(d int) {
	v := m.visible()
	if len(v) == 0 {
		return
	}
	n := m.cur + d
	switch { // --cycle
	case n < 0 && d == -1:
		n = len(v) - 1
	case n >= len(v) && d == 1:
		n = 0
	}
	m.cur = max(0, min(n, len(v)-1))
	m.sel = v[m.cur]
}

func (m *Model) listHeight() int { return max(1, m.Lines-3) }

// run is an action off screen, then the rows reload (fzf: execute + reload): a line when it worked, its whole
// output when it failed.
func (m *Model) run(args ...string) tea.Cmd {
	return func() tea.Msg {
		out, err := m.Act.Run(context.Background(), args...)
		return actedMsg{args: args, out: out, err: err}
	}
}

// term is a command on the terminal (an editor, a wizard, a role's agent in the pane), then a reload.
func (m *Model) term(what string, c tea.ExecCommand) tea.Cmd {
	run := m.exec
	if run == nil {
		run = tea.Exec
	}
	h, ok := c.(*held)
	return run(c, func(err error) tea.Msg { return execMsg{what, err, ok && h.read} })
}

// held is a command on the pane's terminal that waits for enter when it fails: its message is there, and the hub is
// about to cover it.
type held struct {
	tea.ExecCommand
	in   io.Reader
	errw io.Writer
	read bool
}

func (h *held) SetStdin(r io.Reader)  { h.in = r; h.ExecCommand.SetStdin(r) }
func (h *held) SetStderr(w io.Writer) { h.errw = w; h.ExecCommand.SetStderr(w) }

func (h *held) Run() error {
	err := h.ExecCommand.Run()
	if err == nil || h.in == nil || h.errw == nil {
		return err
	}
	_, _ = io.WriteString(h.errw, "\nenter to go back ")
	h.read = true
	for b := make([]byte, 1); ; { // a byte at a time: what comes after the enter is the hub's
		n, rerr := h.in.Read(b)
		if rerr != nil || n > 0 && (b[0] == '\n' || b[0] == '\r') {
			return err
		}
	}
}

// become leaves the popup for a command on the terminal (fzf's become); the pane runs it and stays.
func (m *Model) become(args ...string) (tea.Model, tea.Cmd) {
	if m.Pane != "" {
		return m, m.term(strings.Join(args, " "), &held{ExecCommand: m.Act.Interactive(args...)})
	}
	m.Become = args
	return m.quit()
}

func (m *Model) confirm(q string, then func() tea.Cmd) (tea.Model, tea.Cmd) {
	m.ask = &ask{q: q, then: func(string) tea.Cmd { return then() }}
	return m, nil
}

func (m *Model) pick(q string, options, labels []string, then func(string) tea.Cmd) (tea.Model, tea.Cmd) {
	m.ask = &ask{q: q, options: options, labels: labels, then: then}
	return m, nil
}

func (m *Model) answer(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	a := m.ask
	k := msg.String()
	switch {
	case a.input:
		switch k {
		case "enter":
			m.ask = nil
			return m, a.then(strings.TrimSpace(a.text))
		case "esc":
			m.ask = nil
		case "backspace":
			if r := []rune(a.text); len(r) > 0 {
				a.text = string(r[:len(r)-1])
			}
		default:
			if r := []rune(msg.Text); len(r) == 1 && unicode.IsPrint(r[0]) {
				a.text += msg.Text
			}
		}
	case a.options != nil:
		switch k {
		case "up", "ctrl+k", "ctrl+p":
			a.cur = (a.cur + len(a.options) - 1) % len(a.options)
		case "down", "ctrl+j", "ctrl+n", "tab":
			a.cur = (a.cur + 1) % len(a.options)
		case "enter":
			m.ask = nil
			return m, a.then(a.options[a.cur])
		case "esc", "q":
			m.ask = nil
		default:
			if i := strings.Index(a.keys, k); i >= 0 && len(k) == 1 {
				m.ask = nil
				return m, a.then(a.options[i])
			}
		}
	default:
		m.ask = nil
		switch k { // any other key is a no
		case "y", "Y", "s", "S":
			return m, a.then("y")
		}
	}
	return m, nil
}

func (m *Model) enter() (tea.Model, tea.Cmd) {
	r := m.sel
	switch r.Kind {
	case "task":
		return m.become("open", r.Key)
	case "epic":
		return m.become("epic", "open", r.Key)
	case "dir":
		return m.become("open", r.Key)
	case "new":
		return m.become("new-wizard")
	}
	return m, nil
}

// action is one key of hub_act on the selected row.
func (m *Model) action(k string) (tea.Model, tea.Cmd) {
	kind, id := m.sel.Kind, m.sel.Key
	switch k {
	case "q":
		if m.Pane != "" { // the pane stays open (ctrl-c ends it)
			return m, nil
		}
		return m.quit()
	case "?":
		m.help = !m.help
		if m.help {
			m.showPrev = true
		}
		return m, nil
	case "n":
		return m.become("new-wizard")
	case "N":
		return m.become("epic", "new")
	case "A":
		return m, func() tea.Msg {
			args := []string{"autopark", "--dry-run"}
			out, err := m.Act.Run(context.Background(), args...)
			if err != nil {
				return actedMsg{args: args, out: out, err: err}
			}
			if !strings.Contains(out, "would park") { // at most why some are kept
				if out = tui.LastLine(out); out == "" {
					out = "nothing to park"
				}
				return sayMsg(out)
			}
			return askMsg{out: out, q: "park these?", then: []string{"autopark"}}
		}
	}
	if k == tui.KeyUndo && m.gone() {
		return m, m.run(tui.Act(m.moved, k)...)
	}
	if args := tui.Act(id, k); args != nil && kind == "task" {
		return m, m.run(args...)
	}
	switch k + ":" + kind {
	case "s:task":
		a := &ask{q: "stage for " + id + " › ", then: func(key string) tea.Cmd { return m.run(tui.ActStage(id, key)...) }}
		for _, s := range tui.Stages {
			a.keys += s.Key
			a.options, a.labels = append(a.options, s.Key), append(a.labels, s.Key+"  "+s.Stage)
		}
		m.ask = a
		return m, nil
	case "h:task":
		return m, func() tea.Msg {
			args := []string{"cycle", id, "--history"}
			out, err := m.Act.Run(context.Background(), args...)
			return actedMsg{args: args, out: out, err: err, full: true}
		}
	case "x:task":
		return m, m.closeTask(id)
	case "e:task":
		if m.Edit != nil {
			return m, m.term("edit "+id, m.Edit(id))
		}
		return m, nil
	case "R:task":
		return m.pick("role for "+id+" › ", []string{"implementer", "reviewer", "tester"}, nil,
			func(r string) tea.Cmd {
				_, c := m.become("agent", id, r, "--focus")
				return c
			})
	case "m:task":
		var ids, labels []string
		for _, e := range m.epics {
			ids, labels = append(ids, e.ID), append(labels, e.Label)
		}
		if len(ids) == 0 {
			return m, nil
		}
		return m.pick("move "+id+" to › ", ids, labels, func(e string) tea.Cmd { return m.run("move", id, e) })
	case "L:task":
		m.ask = &ask{q: "ticket for " + id + " (Azure number or owner/repo#n): ", input: true, then: func(t string) tea.Cmd {
			if t == "" {
				return nil
			}
			return func() tea.Msg {
				out, err := m.Act.Run(context.Background(), "relink", id, t, "--rename")
				if err != nil {
					return actedMsg{args: []string{"relink", id, t}, out: out, err: err}
				}
				return askMsg{out: out, q: "apply it?", then: []string{"relink", id, t, "--rename", "--yes"}}
			}
		}}
		return m, nil
	case "S:epic":
		return m, m.run("epic", "sync", id)
	case "C:epic":
		return m.become("agent", id, "controller", "--focus")
	case "X:epic":
		return m.confirm("close the epic "+id+" (archives it)?", func() tea.Cmd { return m.run("epic", "close", id) })
	}
	if kind == "" {
		return m, nil
	}
	return m, m.say("nothing for " + k + " on a " + kind + " row")
}

// remember keeps the task a move was made on; its undo forgets it.
func (m *Model) remember(args []string) {
	if len(args) < 3 || args[0] != "act" || args[1] == "ask" {
		return
	}
	if args[1] == "undo" {
		if args[2] == m.moved { // it may be back in the list: selected again
			m.back = m.moved
		}
		m.moved = ""
		return
	}
	m.moved, m.movedAt = args[2], time.Now()
}

// gone says the task just moved is no longer in the list (done and discarded leave it): the row now selected is
// another task, and z still means the move.
func (m *Model) gone() bool {
	return m.moved != "" && time.Since(m.movedAt) < cycle.UndoWindow &&
		!slices.ContainsFunc(m.rows, func(r Row) bool { return r.Kind == "task" && r.Key == m.moved })
}

// sayMsg is a line to show with nothing else done.
type sayMsg string

// closeTask closes the task; the question comes only when the command stops for one (a branch not merged: with no
// terminal its answer is no).
func (m *Model) closeTask(id string) tea.Cmd {
	return func() tea.Msg {
		args := []string{"close", id}
		out, err := m.Act.Run(context.Background(), args...)
		i := strings.Index(out, "cancelled (")
		if err == nil || i < 0 {
			return actedMsg{args: args, out: out, err: err}
		}
		out = out[:strings.LastIndex(out[:i], "\n")+1] // the branches, without the answer nobody gave
		if j := strings.Index(out, "Close "+id+"?"); j >= 0 {
			out = out[:j]
		}
		return askMsg{out: out, q: "close " + id + " anyway (worktrees go, branches stay)?", then: append(args, "--yes")}
	}
}

// askMsg is a command's output followed by a y/N question (A, L, x).
type askMsg struct {
	out  string
	q    string
	then []string
}

// Ask is the question on screen ("" for none).
func (m *Model) Ask() string {
	if m.ask == nil {
		return ""
	}
	return m.ask.q
}
