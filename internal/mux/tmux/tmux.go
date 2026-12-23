// Package tmux is the mux adapter for tmux (3.1 or newer): a workspace is a tmux session, a tab a window, a pane a
// pane. tmux does not know about agents, so the labels live in user options (@baton_label on the session: the
// task's workspace label; @baton_pane on a pane: its role; @baton_agent on a pane: the agent's name) and the agents'
// status and session come from the agent registry that Claude Code's hooks fill (ADR 0009). Every call is one tmux
// command line ("a ; b" sequences included).
package tmux

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux drives one tmux server.
type Mux struct {
	Bin    string // the tmux binary ("tmux")
	Socket string // -L name, or -S path when it has a "/"; "" is the default server (or $TMUX's)
	// Agents lists the agent registry (nil: no agent is known); Forget drops an entry whose pane is gone or back at
	// its shell (nil: kept).
	Agents func() []agentstate.Entry
	Forget func(session string)
	// Notifier shows a desktop notification as well as tmux's message (nil: tmux's only).
	Notifier func(ctx context.Context, title, body string) error
	// Wait is how long StartAgent and Prompt wait for the agent's first hook (0: 30 s); Sleep waits between looks.
	Wait  time.Duration
	Sleep func(time.Duration)
	// ScriptDir holds the start scripts StartAgent writes ("": the system's temporary folder).
	ScriptDir string

	run func(ctx context.Context, stdin string, args []string) (string, error)
}

// New is the adapter for the tmux on the PATH (bin "") and a socket ("" for the default server).
func New(bin, socket string) Mux {
	if bin == "" {
		bin = "tmux"
	}
	return Mux{Bin: bin, Socket: socket}
}

// Name implements mux.Mux.
func (Mux) Name() string { return "tmux" }

func (m Mux) cmd(ctx context.Context, stdin string, args ...string) (string, error) {
	if m.Socket != "" {
		flag := "-L"
		if strings.Contains(m.Socket, "/") {
			flag = "-S"
		}
		args = append([]string{flag, m.Socket}, args...)
	}
	if m.run != nil {
		return m.run(ctx, stdin, args)
	}
	var out, errOut bytes.Buffer
	c := exec.CommandContext(ctx, m.Bin, args...)
	c.Stdout, c.Stderr = &out, &errOut
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if errors.Is(err, exec.ErrNotFound) || strings.HasPrefix(msg, "no server running on") ||
			strings.HasPrefix(msg, "error connecting to") && strings.Contains(msg, "No such file") {
			return "", fmt.Errorf("tmux %s: %w (%s)", args[0], mux.ErrNotRunning, cmp.Or(msg, err.Error()))
		}
		if msg != "" {
			return "", fmt.Errorf("tmux %s: %s", args[0], msg)
		}
		return "", fmt.Errorf("tmux %s: %w", args[0], err)
	}
	return out.String(), nil
}

// The fields of a pane line, in the order of paneFormat.
const (
	fSession = iota
	fSessionName
	fLabel
	fGroup
	fWindow
	fWindowName
	fPane
	fPaneLabel
	fAgent
	fCommand
	fPath
	fServer
	nFields
)

// paneFormat is one line per pane, its fields parted by sep. #{@baton_label} in a pane's line is its session's (tmux looks an
// option up in the pane, then the window, then the session); only sessions set it.
// sep parts the fields of a -F format: printable ASCII, since tmux before 3.4 prints a tab (any control character)
// as "_".
const sep = "|~|"

var paneFormat = strings.Join([]string{
	"#{session_id}", "#{session_name}", "#{@baton_label}", "#{@baton_group}", "#{window_id}", "#{window_name}",
	"#{pane_id}", "#{@baton_pane}", "#{@baton_agent}", "#{pane_current_command}", "#{pane_current_path}",
	"#{socket_path},#{pid}",
}, sep)

type row [nFields]string

// rows lists every pane of the server, in tmux's order (session, window, pane).
func (m Mux) rows(ctx context.Context) ([]row, error) {
	out, err := m.cmd(ctx, "", "list-panes", "-a", "-F", paneFormat)
	if err != nil {
		return nil, err
	}
	var rs []row
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.Split(line, sep)
		if len(f) != nFields {
			continue
		}
		var r row
		copy(r[:], f)
		rs = append(rs, r)
	}
	return rs, nil
}

// atShell says whether a pane's command is a shell at its prompt: no agent runs there.
func atShell(command string) bool { return mux.Shell(command) }

// view is the server as baton sees it: the rows and the agents found in them.
type view struct {
	rows   []row
	agents map[string]mux.Agent // by pane id
}

// look reads the panes and joins the registry to them: a pane runs an agent when its foreground command is not a
// shell and the registry has an entry for it (this server, this pane) or baton started one there (@baton_agent).
// An entry of this server whose pane is gone or back at its shell is dropped from the registry.
func (m Mux) look(ctx context.Context) (view, error) {
	rs, err := m.rows(ctx)
	if err != nil {
		return view{}, err
	}
	v := view{rows: rs, agents: map[string]mux.Agent{}}
	var entries []agentstate.Entry
	if m.Agents != nil {
		entries = m.Agents()
	}
	byPane := map[string]row{}
	server := ""
	for _, r := range rs {
		byPane[r[fPane]] = r
		server = r[fServer]
	}
	seen := map[string]bool{}
	for _, e := range entries { // newest first: the first entry of a pane is its agent
		r, ok := byPane[e.Pane]
		if e.Tmux != server || server == "" {
			continue
		}
		if !ok || atShell(r[fCommand]) {
			if m.Forget != nil {
				m.Forget(e.Session)
			}
			continue
		}
		if seen[e.Pane] { // an older session of this pane: a newer one runs there now
			if m.Forget != nil {
				m.Forget(e.Session)
			}
			continue
		}
		seen[e.Pane] = true
		a := agentOf(r)
		a.Session, a.Status = e.Session, e.Status
		if a.Name == "" {
			a.Name = e.Name
		}
		if e.Cwd != "" {
			a.Cwd = e.Cwd
		}
		v.agents[e.Pane] = a
	}
	for _, r := range rs {
		if !seen[r[fPane]] && r[fAgent] != "" && !atShell(r[fCommand]) {
			a := agentOf(r)
			a.Status = "unknown" // started by baton, its first hook not in yet
			v.agents[r[fPane]] = a
		}
	}
	return v, nil
}

func agentOf(r row) mux.Agent {
	return mux.Agent{PaneID: r[fPane], TabID: r[fWindow], WorkspaceID: r[fSession], Name: r[fAgent], Cwd: r[fPath]}
}

// worst is the status a tab or workspace shows for its agents: blocked, then working, then idle.
func worst(a, b string) string {
	rank := map[string]int{string(mux.StatusIdle): 1, string(mux.StatusWorking): 2, string(mux.StatusBlocked): 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// label is a session's workspace label: its @baton_label only. A session baton did not make has none, so a user's
// own session named after a task (tmux-sessionizer on the task folder) is never taken for the task's workspace:
// open would reuse it and park/close kill it.
func label(r row) string { return r[fLabel] }

func (v view) pane(r row) mux.Pane {
	return mux.Pane{ID: r[fPane], TabID: r[fWindow], WorkspaceID: r[fSession], Label: r[fPaneLabel],
		AgentStatus: v.agents[r[fPane]].Status, Cwd: r[fPath]}
}

// Snapshot implements mux.Mux.
func (m Mux) Snapshot(ctx context.Context) (mux.Snapshot, error) {
	v, err := m.look(ctx)
	if err != nil {
		return mux.Snapshot{}, err
	}
	var snap mux.Snapshot
	ws, tabs := map[string]int{}, map[string]int{}
	for _, r := range v.rows {
		st := v.agents[r[fPane]].Status
		if i, ok := ws[r[fSession]]; ok {
			snap.Workspaces[i].AgentStatus = worst(snap.Workspaces[i].AgentStatus, st)
		} else {
			ws[r[fSession]] = len(snap.Workspaces)
			snap.Workspaces = append(snap.Workspaces, mux.Workspace{ID: r[fSession], Label: label(r), Group: r[fGroup],
				AgentStatus: worst("", st)})
		}
		if i, ok := tabs[r[fWindow]]; ok {
			snap.Tabs[i].AgentStatus = worst(snap.Tabs[i].AgentStatus, st)
		} else {
			tabs[r[fWindow]] = len(snap.Tabs)
			snap.Tabs = append(snap.Tabs, mux.Tab{ID: r[fWindow], Label: r[fWindowName], WorkspaceID: r[fSession],
				AgentStatus: worst("", st)})
		}
		if a, ok := v.agents[r[fPane]]; ok {
			snap.Agents = append(snap.Agents, a)
		}
	}
	return snap, nil
}

// Tabs implements mux.Mux.
func (m Mux) Tabs(ctx context.Context, ws string) ([]mux.Tab, error) {
	snap, err := m.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var out []mux.Tab
	for _, t := range snap.Tabs {
		if t.WorkspaceID == ws {
			out = append(out, t)
		}
	}
	if out == nil {
		return nil, fmt.Errorf("tmux: no session %s", ws)
	}
	return out, nil
}

// Panes implements mux.Mux.
func (m Mux) Panes(ctx context.Context, ws string) ([]mux.Pane, error) {
	v, err := m.look(ctx)
	if err != nil {
		return nil, err
	}
	var out []mux.Pane
	for _, r := range v.rows {
		if r[fSession] == ws {
			out = append(out, v.pane(r))
		}
	}
	if out == nil {
		return nil, fmt.Errorf("tmux: no session %s", ws)
	}
	return out, nil
}

// Pane implements mux.Mux.
func (m Mux) Pane(ctx context.Context, id string) (mux.Pane, error) {
	v, err := m.look(ctx)
	if err != nil {
		return mux.Pane{}, err
	}
	for _, r := range v.rows {
		if r[fPane] == id {
			return v.pane(r), nil
		}
	}
	return mux.Pane{}, fmt.Errorf("tmux: no pane %s", id)
}

func fields(out string, n int) ([]string, error) {
	f := strings.Split(strings.TrimSpace(out), sep)
	if len(f) != n || f[0] == "" {
		return nil, fmt.Errorf("tmux: unexpected output %q", out)
	}
	return f, nil
}

// CreateTab implements mux.Mux: a new window, in the background, named label (tmux stops renaming it).
func (m Mux) CreateTab(ctx context.Context, ws, dir, label string) (string, string, error) {
	out, err := m.cmd(ctx, "", "new-window", "-d", "-t", ws+":", "-c", dir, "-n", label, "-P", "-F", "#{window_id}"+sep+"#{pane_id}")
	if err != nil {
		return "", "", err
	}
	f, err := fields(out, 2)
	if err != nil {
		return "", "", err
	}
	return f[0], f[1], nil
}

// Split implements mux.Mux: ratio is the share the original pane keeps, as herdr's (-l gives the new pane's).
func (m Mux) Split(ctx context.Context, pane, direction, dir string, ratio float64) (string, error) {
	flag := "-v"
	if direction == "right" {
		flag = "-h"
	}
	args := []string{"split-window", "-d", "-t", pane, flag, "-c", dir}
	if ratio > 0 && ratio < 1 {
		args = append(args, "-l", fmt.Sprintf("%d%%", int(math.Round((1-ratio)*100))))
	}
	out, err := m.cmd(ctx, "", append(args, "-P", "-F", "#{pane_id}")...)
	if err != nil {
		return "", err
	}
	f, err := fields(out, 1)
	if err != nil {
		return "", err
	}
	return f[0], nil
}

// Swap implements mux.Mux.
func (m Mux) Swap(ctx context.Context, a, b string) error {
	_, err := m.cmd(ctx, "", "swap-pane", "-d", "-s", a, "-t", b)
	return err
}

// ClosePane implements mux.Mux.
func (m Mux) ClosePane(ctx context.Context, id string) error {
	_, err := m.cmd(ctx, "", "kill-pane", "-t", id)
	return err
}

// RenamePane implements mux.Mux: the role in @baton_pane, and as the pane's title (pane-border-format shows it).
func (m Mux) RenamePane(ctx context.Context, id, label string) error {
	_, err := m.cmd(ctx, "", "set-option", "-p", "-t", id, "@baton_pane", label, ";", "select-pane", "-t", id, "-T", label)
	return err
}

// optionKey is a sidebar token's user option: @baton_<source>_<key>, in letters, digits and "_".
func optionKey(source, key string) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
				return r
			}
			return '_'
		}, s)
	}
	return "@baton_" + clean(source) + "_" + clean(key)
}

// Report implements mux.Mux: the tokens are session options (@baton_task_stage=build), for the status line to show
// (#{@baton_task_stage}).
func (m Mux) Report(ctx context.Context, ws string, md mux.Metadata) error {
	var args []string
	add := func(a ...string) {
		if len(args) > 0 {
			args = append(args, ";")
		}
		args = append(args, a...)
	}
	for _, kv := range md.Set {
		add("set-option", "-t", ws, optionKey(md.Source, kv[0]), kv[1])
	}
	for _, k := range md.Clear {
		add("set-option", "-u", "-t", ws, optionKey(md.Source, k))
	}
	if args == nil {
		return nil
	}
	_, err := m.cmd(ctx, "", args...)
	return err
}

// Notify implements mux.Mux: tmux's message on its clients, and the desktop's notification when there is a
// Notifier; it fails only when neither showed it.
func (m Mux) Notify(ctx context.Context, title, body, _ string) error {
	_, err := m.cmd(ctx, "", "display-message", "-d", "5000", title+": "+body)
	if m.Notifier != nil && m.Notifier(ctx, title, body) == nil {
		return nil
	}
	return err
}

// Focus implements mux.Mux: the session on the client (when one is attached), the window, the pane.
func (m Mux) Focus(ctx context.Context, f mux.Focus) error {
	if f.Workspace != "" {
		_, _ = m.cmd(ctx, "", "switch-client", "-t", f.Workspace) // no client attached: nothing to switch
	}
	var err error
	if f.Tab != "" {
		_, err = m.cmd(ctx, "", "select-window", "-t", f.Tab)
	}
	if f.Agent != "" {
		if _, perr := m.cmd(ctx, "", "select-pane", "-t", f.Agent); err == nil {
			err = perr
		}
	}
	return err
}

// Agent implements mux.Mux.
func (m Mux) Agent(ctx context.Context, name string) (mux.Agent, bool, error) {
	if name == "" {
		return mux.Agent{}, false, nil
	}
	v, err := m.look(ctx)
	if err != nil {
		return mux.Agent{}, false, err
	}
	for _, r := range v.rows { // tmux's order: the same agent every time when two share a name
		if a, ok := v.agents[r[fPane]]; ok && a.Name == name {
			return a, true, nil
		}
	}
	return mux.Agent{}, false, nil
}

func (m Mux) wait() time.Duration {
	if m.Wait > 0 {
		return m.Wait
	}
	return 30 * time.Second
}

func (m Mux) sleep(d time.Duration) {
	if m.Sleep != nil {
		m.Sleep(d)
		return
	}
	time.Sleep(d)
}

// hooked waits until the registry has the agent of pane (its SessionStart hook ran): the agent reads its input.
func (m Mux) hooked(ctx context.Context, pane string) bool {
	for start := time.Now(); ; {
		if v, err := m.look(ctx); err == nil && v.agents[pane].Session != "" {
			return true
		}
		if time.Since(start) >= m.wait() || ctx.Err() != nil {
			return false
		}
		m.sleep(250 * time.Millisecond)
	}
}

// StartAgent implements mux.Mux: a start script (mux.Script: its folder, BATON_AGENT, the runtime's arguments) in a
// file, and only `sh <file>` typed into the pane's shell, which any shell runs alike (the user's may be nu or fish,
// which do not read POSIX's `cd … && VAR=… cmd`) and which hands the agent the shell's environment (direnv's too);
// the agent's name in @baton_agent; then a wait for its first hook. A pane whose
// foreground is not a shell yet (an rc file still running) gives mux.ErrShellLoading; an agent whose hook does not
// come (the folder's trust prompt, the first time) gives mux.ErrAgentNotReady.
func (m Mux) StartAgent(ctx context.Context, s mux.Start) error {
	p, err := m.paneRow(ctx, s.Pane)
	if err != nil {
		return err
	}
	if !atShell(p[fCommand]) {
		if p[fAgent] != "" {
			return fmt.Errorf("tmux: pane %s already runs %s", s.Pane, p[fAgent])
		}
		return mux.ErrShellLoading
	}
	f, err := m.script(s)
	if err != nil {
		return err
	}
	if _, err := m.cmd(ctx, "", "set-option", "-p", "-t", s.Pane, "@baton_agent", s.Name, ";",
		"send-keys", "-t", s.Pane, "-l", "sh "+mux.Quote(f), ";", "send-keys", "-t", s.Pane, "Enter"); err != nil {
		_ = os.Remove(f)
		return err
	}
	if !m.hooked(ctx, s.Pane) {
		return mux.ErrAgentNotReady
	}
	return nil
}

// script writes the start script (it removes itself when it runs). Its path must read the same in every shell: no
// quote, no backslash.
func (m Mux) script(s mux.Start) (string, error) {
	f, err := os.CreateTemp(m.ScriptDir, "baton-start-*.sh")
	if err != nil {
		return "", fmt.Errorf("tmux: start script: %w", err)
	}
	_, werr := f.WriteString(mux.Script(s))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil && strings.ContainsAny(f.Name(), `'\`) {
		werr = fmt.Errorf("its folder %s has a quote or a backslash (set TMPDIR)", filepath.Dir(f.Name()))
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("tmux: start script: %w", werr)
	}
	return f.Name(), nil
}

func (m Mux) paneRow(ctx context.Context, id string) (row, error) {
	rs, err := m.rows(ctx)
	if err != nil {
		return row{}, err
	}
	for _, r := range rs {
		if r[fPane] == id {
			return r, nil
		}
	}
	return row{}, fmt.Errorf("tmux: no pane %s", id)
}

// ErrNoAgent is the error of a Prompt to a name no pane runs.
var ErrNoAgent = errors.New("tmux: no agent of that name")

// Prompt implements mux.Mux: the text pasted into the agent's pane as one bracketed paste (its newlines do not
// submit it), then Enter. It waits for the agent's first hook when it has just started.
func (m Mux) Prompt(ctx context.Context, name, text string) error {
	a, ok, err := m.Agent(ctx, name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoAgent, name)
	}
	if a.Session == "" && !m.hooked(ctx, a.PaneID) {
		return mux.ErrAgentNotReady
	}
	buf := "baton-" + strings.TrimPrefix(a.PaneID, "%")
	if _, err := m.cmd(ctx, text, "load-buffer", "-b", buf, "-", ";", "paste-buffer", "-d", "-p", "-b", buf, "-t", a.PaneID); err != nil {
		return err
	}
	m.sleep(150 * time.Millisecond) // the agent takes the paste in before the Enter that submits it
	_, err = m.cmd(ctx, "", "send-keys", "-t", a.PaneID, "Enter")
	return err
}

// RenameAgent implements mux.Mux.
func (m Mux) RenameAgent(ctx context.Context, pane, name string) error {
	_, err := m.cmd(ctx, "", "set-option", "-p", "-t", pane, "@baton_agent", name)
	return err
}

// Groups implements mux.Mux: tmux has no groups, so a session keeps its group in @baton_group (always available).
func (Mux) Groups(context.Context) bool { return true }

// sessionName is a tmux session name for a label: tmux does not take "." or ":" in one.
func sessionName(label string) string { return strings.NewReplacer(".", "_", ":", "_").Replace(label) }

// CreateWorkspace implements mux.Mux: a detached session named after the label (tmux's own name when that one is
// taken), the label in @baton_label and the group in @baton_group.
func (m Mux) CreateWorkspace(ctx context.Context, dir, label, group string) (string, string, string, error) {
	format := "#{session_id}" + sep + "#{window_id}" + sep + "#{pane_id}"
	out, err := m.cmd(ctx, "", "new-session", "-d", "-s", sessionName(label), "-c", dir, "-P", "-F", format)
	if err != nil && strings.Contains(err.Error(), "duplicate session") {
		out, err = m.cmd(ctx, "", "new-session", "-d", "-c", dir, "-P", "-F", format)
	}
	if err != nil {
		return "", "", "", err
	}
	f, err := fields(out, 3)
	if err != nil {
		return "", "", "", err
	}
	args := []string{"set-option", "-t", f[0], "@baton_label", label}
	if group != "" {
		args = append(args, ";", "set-option", "-t", f[0], "@baton_group", group)
	}
	if _, err := m.cmd(ctx, "", args...); err != nil {
		return f[0], f[1], f[2], err
	}
	return f[0], f[1], f[2], nil
}

// CloseWorkspace implements mux.Mux.
func (m Mux) CloseWorkspace(ctx context.Context, id string) error {
	_, err := m.cmd(ctx, "", "kill-session", "-t", id)
	return err
}

// RenameWorkspace implements mux.Mux: the label in @baton_label (the session's name stays).
func (m Mux) RenameWorkspace(ctx context.Context, id, label string) error {
	_, err := m.cmd(ctx, "", "set-option", "-t", id, "@baton_label", label)
	return err
}

// SetGroup implements mux.Mux.
func (m Mux) SetGroup(ctx context.Context, ws, group string) error {
	args := []string{"set-option", "-t", ws, "@baton_group", group}
	if group == "" {
		args = []string{"set-option", "-u", "-t", ws, "@baton_group"}
	}
	_, err := m.cmd(ctx, "", args...)
	return err
}

// ReportGroup implements mux.Mux: global options @baton_group_<group>_<key>, for a status line to show.
func (m Mux) ReportGroup(ctx context.Context, group string, md mux.Metadata) error {
	var args []string
	add := func(a ...string) {
		if len(args) > 0 {
			args = append(args, ";")
		}
		args = append(args, a...)
	}
	for _, kv := range md.Set {
		add("set-option", "-g", optionKey("group_"+group, kv[0]), kv[1])
	}
	for _, k := range md.Clear {
		add("set-option", "-g", "-u", optionKey("group_"+group, k))
	}
	if args == nil {
		return nil
	}
	_, err := m.cmd(ctx, "", args...)
	return err
}

// CloseTab implements mux.Mux.
func (m Mux) CloseTab(ctx context.Context, id string) error {
	_, err := m.cmd(ctx, "", "kill-window", "-t", id)
	return err
}

// RenameTab implements mux.Mux.
func (m Mux) RenameTab(ctx context.Context, id, label string) error {
	_, err := m.cmd(ctx, "", "rename-window", "-t", id, label)
	return err
}

// Run implements mux.Mux: the line typed into the pane, then Enter.
func (m Mux) Run(ctx context.Context, pane, line string) error {
	_, err := m.cmd(ctx, "", "send-keys", "-t", pane, "-l", line, ";", "send-keys", "-t", pane, "Enter")
	return err
}

// MovePane implements mux.Mux: join-pane, the process keeps running.
func (m Mux) MovePane(ctx context.Context, pane, beside, direction string) error {
	flag := "-v"
	if direction == "right" {
		flag = "-h"
	}
	_, err := m.cmd(ctx, "", "join-pane", "-d", "-s", pane, "-t", beside, flag)
	return err
}

// Foreground implements mux.Mux: tmux knows the foreground command only.
func (m Mux) Foreground(ctx context.Context, pane string) ([]string, error) {
	out, err := m.cmd(ctx, "", "display-message", "-p", "-t", pane, "#{pane_current_command}")
	if err != nil {
		return nil, err
	}
	if c := strings.TrimPrefix(strings.TrimSpace(out), "-"); c != "" {
		return []string{c}, nil
	}
	return nil, nil
}

var _ mux.Mux = Mux{}
