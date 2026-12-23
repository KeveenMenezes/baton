// Package fake is an in-memory mux for tests: it keeps workspaces, tabs, panes and agents, records every call
// that changes the screen, and fails the calls a test names.
package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux is the fake multiplexer. Fill the lists before the test, read Calls after it. Use it through a pointer.
type Mux struct {
	mu         sync.Mutex
	Workspaces []mux.Workspace
	TabList    []mux.Tab
	PaneList   []mux.Pane
	Agents     []mux.Agent
	// Calls records each change and notification, one line each: "notify <title> | <body> | <sound>",
	// "report <ws> stage=build needs_you=ready -needs_you", "prompt <name> | <text>", "start <name> <pane> <args…>",
	// "split <pane> <direction>", "close <pane>", "rename-pane <pane> <label>", "rename-agent <pane> <name>",
	// "tab <ws> <label>", "swap <a> <b>", "focus <ws> <tab> <agent>", "workspace <label> <group>",
	// "close-workspace <ws>", "rename-workspace <ws> <label>", "group <ws> <group>", "report-group <group> wip=1/3",
	// "close-tab <tab>", "rename-tab <tab> <label>", "run <pane> <line>", "move <pane> <beside> <direction>".
	Calls []string
	// Fail makes a method (by name: "Notify", "StartAgent", …) return its error; "*" fails every call.
	Fail map[string]error
	// StartErrs are returned by the next StartAgent calls, in order, before they succeed.
	StartErrs []error
	// NoGroups makes Groups false (a herdr without workspace groups: the tabs layout).
	NoGroups bool
	// Procs is each pane's foreground processes (a pane missing here runs only its shell, "zsh").
	Procs map[string][]string
	n     int
}

// Name implements mux.Mux.
func (*Mux) Name() string { return "fake" }

func (m *Mux) fail(method string) error {
	if err := m.Fail[method]; err != nil {
		return err
	}
	return m.Fail["*"]
}

func (m *Mux) record(format string, a ...any) { m.Calls = append(m.Calls, fmt.Sprintf(format, a...)) }

func (m *Mux) id(ws, kind string) string {
	m.n++
	return fmt.Sprintf("%s:%s%d", ws, kind, 100+m.n)
}

// Snapshot implements mux.Mux.
func (m *Mux) Snapshot(context.Context) (mux.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Snapshot"); err != nil {
		return mux.Snapshot{}, err
	}
	return mux.Snapshot{
		Workspaces: append([]mux.Workspace(nil), m.Workspaces...),
		Tabs:       append([]mux.Tab(nil), m.TabList...),
		Agents:     append([]mux.Agent(nil), m.Agents...),
	}, nil
}

// Tabs implements mux.Mux.
func (m *Mux) Tabs(_ context.Context, ws string) ([]mux.Tab, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Tabs"); err != nil {
		return nil, err
	}
	var out []mux.Tab
	for _, t := range m.TabList {
		if t.WorkspaceID == ws {
			out = append(out, t)
		}
	}
	return out, nil
}

// Panes implements mux.Mux: a pane's status is its agent's.
func (m *Mux) Panes(_ context.Context, ws string) ([]mux.Pane, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Panes"); err != nil {
		return nil, err
	}
	var out []mux.Pane
	for _, p := range m.PaneList {
		if p.WorkspaceID == ws {
			out = append(out, m.withStatus(p))
		}
	}
	return out, nil
}

func (m *Mux) withStatus(p mux.Pane) mux.Pane {
	for _, a := range m.Agents {
		if a.PaneID == p.ID {
			p.AgentStatus = a.Status
		}
	}
	return p
}

// Pane implements mux.Mux.
func (m *Mux) Pane(_ context.Context, id string) (mux.Pane, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Pane"); err != nil {
		return mux.Pane{}, err
	}
	for _, p := range m.PaneList {
		if p.ID == id {
			return m.withStatus(p), nil
		}
	}
	return mux.Pane{}, fmt.Errorf("pane %s not found", id)
}

// CreateTab implements mux.Mux.
func (m *Mux) CreateTab(_ context.Context, ws, _, label string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("CreateTab"); err != nil {
		return "", "", err
	}
	t, p := m.id(ws, "t"), m.id(ws, "p")
	m.TabList = append(m.TabList, mux.Tab{ID: t, Label: label, WorkspaceID: ws})
	m.PaneList = append(m.PaneList, mux.Pane{ID: p, TabID: t, WorkspaceID: ws})
	m.record("tab %s %s", ws, label)
	return t, p, nil
}

// Split implements mux.Mux: the new pane follows pane in its tab.
func (m *Mux) Split(_ context.Context, pane, direction, _ string, _ float64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Split"); err != nil {
		return "", err
	}
	for i, p := range m.PaneList {
		if p.ID == pane {
			n := mux.Pane{ID: m.id(p.WorkspaceID, "p"), TabID: p.TabID, WorkspaceID: p.WorkspaceID}
			m.PaneList = append(m.PaneList[:i+1], append([]mux.Pane{n}, m.PaneList[i+1:]...)...)
			m.record("split %s %s", pane, direction)
			return n.ID, nil
		}
	}
	return "", fmt.Errorf("pane %s not found", pane)
}

// Swap implements mux.Mux.
func (m *Mux) Swap(_ context.Context, a, b string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Swap"); err != nil {
		return err
	}
	ia, ib := -1, -1
	for i, p := range m.PaneList {
		switch p.ID {
		case a:
			ia = i
		case b:
			ib = i
		}
	}
	if ia >= 0 && ib >= 0 {
		m.PaneList[ia], m.PaneList[ib] = m.PaneList[ib], m.PaneList[ia]
	}
	m.record("swap %s %s", a, b)
	return nil
}

// ClosePane implements mux.Mux: the pane's agent goes with it.
func (m *Mux) ClosePane(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("ClosePane"); err != nil {
		return err
	}
	var ps []mux.Pane
	tab, left := "", map[string]bool{}
	for _, p := range m.PaneList {
		if p.ID != id {
			ps = append(ps, p)
			left[p.TabID] = true
		} else {
			tab = p.TabID
		}
	}
	if tab != "" && !left[tab] { // a tab goes with its last pane, as in herdr and tmux
		m.TabList = slices.DeleteFunc(slices.Clone(m.TabList), func(t mux.Tab) bool { return t.ID == tab })
	}
	var as []mux.Agent
	for _, a := range m.Agents {
		if a.PaneID != id {
			as = append(as, a)
		}
	}
	m.PaneList, m.Agents = ps, as
	m.record("close %s", id)
	return nil
}

// RenamePane implements mux.Mux.
func (m *Mux) RenamePane(_ context.Context, id, label string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("RenamePane"); err != nil {
		return err
	}
	for i := range m.PaneList {
		if m.PaneList[i].ID == id {
			m.PaneList[i].Label = label
		}
	}
	m.record("rename-pane %s %s", id, label)
	return nil
}

// Report implements mux.Mux.
func (m *Mux) Report(_ context.Context, ws string, md mux.Metadata) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Report"); err != nil {
		return err
	}
	parts := []string{"report", ws}
	for _, t := range md.Set {
		parts = append(parts, t[0]+"="+t[1])
	}
	for _, k := range md.Clear {
		parts = append(parts, "-"+k)
	}
	m.record("%s", strings.Join(parts, " "))
	return nil
}

// Notify implements mux.Mux.
func (m *Mux) Notify(_ context.Context, title, body, sound string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Notify"); err != nil {
		return err
	}
	m.record("notify %s | %s | %s", title, body, sound)
	return nil
}

// Focus implements mux.Mux.
func (m *Mux) Focus(_ context.Context, f mux.Focus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Focus"); err != nil {
		return err
	}
	m.record("focus %s %s %s", f.Workspace, f.Tab, f.Agent)
	return nil
}

// Agent implements mux.Mux.
func (m *Mux) Agent(_ context.Context, name string) (mux.Agent, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Agent"); err != nil {
		return mux.Agent{}, false, err
	}
	for _, a := range m.Agents {
		if a.Name == name {
			return a, true, nil
		}
	}
	return mux.Agent{}, false, nil
}

// StartAgent implements mux.Mux: the agent appears idle in its pane, its session the --session-id or --resume
// argument.
func (m *Mux) StartAgent(_ context.Context, s mux.Start) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("StartAgent"); err != nil {
		return err
	}
	if len(m.StartErrs) > 0 {
		err := m.StartErrs[0]
		m.StartErrs = m.StartErrs[1:]
		return err
	}
	a := mux.Agent{PaneID: s.Pane, Name: s.Name, Status: "idle", Cwd: s.Dir}
	for i, x := range s.Args {
		if (x == "--session-id" || x == "--resume") && i+1 < len(s.Args) {
			a.Session = s.Args[i+1]
		}
	}
	for _, p := range m.PaneList {
		if p.ID == s.Pane {
			a.TabID, a.WorkspaceID = p.TabID, p.WorkspaceID
		}
	}
	m.Agents = append(m.Agents, a)
	m.record("start %s %s %s", s.Name, s.Pane, strings.Join(s.Args, " "))
	return nil
}

// Prompt implements mux.Mux.
func (m *Mux) Prompt(_ context.Context, name, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Prompt"); err != nil {
		return err
	}
	m.record("prompt %s | %s", name, text)
	return nil
}

// RenameAgent implements mux.Mux.
func (m *Mux) RenameAgent(_ context.Context, pane, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("RenameAgent"); err != nil {
		return err
	}
	for i := range m.Agents {
		if m.Agents[i].PaneID == pane {
			m.Agents[i].Name = name
		}
	}
	m.record("rename-agent %s %s", pane, name)
	return nil
}

// Has says whether a recorded call starts with prefix.
func (m *Mux) Has(prefix string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.Calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// Groups implements mux.Mux.
func (m *Mux) Groups(context.Context) bool { return !m.NoGroups }

// CreateWorkspace implements mux.Mux: a workspace with one tab and one pane.
func (m *Mux) CreateWorkspace(_ context.Context, dir, label, group string) (string, string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("CreateWorkspace"); err != nil {
		return "", "", "", err
	}
	m.n++
	ws := fmt.Sprintf("w%d", 100+m.n)
	t, p := m.id(ws, "t"), m.id(ws, "p")
	m.Workspaces = append(m.Workspaces, mux.Workspace{ID: ws, Label: label, Group: group})
	m.TabList = append(m.TabList, mux.Tab{ID: t, Label: label, WorkspaceID: ws})
	m.PaneList = append(m.PaneList, mux.Pane{ID: p, TabID: t, WorkspaceID: ws, Cwd: dir})
	m.record("workspace %s %s", label, group)
	return ws, t, p, nil
}

func (m *Mux) drop(keep func(ws, tab, pane string) bool) {
	var ws []mux.Workspace
	for _, w := range m.Workspaces {
		if keep(w.ID, "", "") {
			ws = append(ws, w)
		}
	}
	var ts []mux.Tab
	for _, t := range m.TabList {
		if keep(t.WorkspaceID, t.ID, "") {
			ts = append(ts, t)
		}
	}
	var ps []mux.Pane
	for _, p := range m.PaneList {
		if keep(p.WorkspaceID, p.TabID, p.ID) {
			ps = append(ps, p)
		}
	}
	var as []mux.Agent
	for _, a := range m.Agents {
		if keep(a.WorkspaceID, a.TabID, a.PaneID) {
			as = append(as, a)
		}
	}
	m.Workspaces, m.TabList, m.PaneList, m.Agents = ws, ts, ps, as
}

// CloseWorkspace implements mux.Mux: its tabs, panes and agents go with it.
func (m *Mux) CloseWorkspace(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("CloseWorkspace"); err != nil {
		return err
	}
	m.drop(func(ws, _, _ string) bool { return ws != id })
	m.record("close-workspace %s", id)
	return nil
}

// RenameWorkspace implements mux.Mux.
func (m *Mux) RenameWorkspace(_ context.Context, id, label string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("RenameWorkspace"); err != nil {
		return err
	}
	for i := range m.Workspaces {
		if m.Workspaces[i].ID == id {
			m.Workspaces[i].Label = label
		}
	}
	m.record("rename-workspace %s %s", id, label)
	return nil
}

// SetGroup implements mux.Mux.
func (m *Mux) SetGroup(_ context.Context, id, group string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("SetGroup"); err != nil {
		return err
	}
	for i := range m.Workspaces {
		if m.Workspaces[i].ID == id {
			m.Workspaces[i].Group = group
		}
	}
	m.record("group %s %s", id, group)
	return nil
}

// ReportGroup implements mux.Mux.
func (m *Mux) ReportGroup(_ context.Context, group string, md mux.Metadata) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("ReportGroup"); err != nil {
		return err
	}
	parts := []string{"report-group", group}
	for _, t := range md.Set {
		parts = append(parts, t[0]+"="+t[1])
	}
	for _, k := range md.Clear {
		parts = append(parts, "-"+k)
	}
	m.record("%s", strings.Join(parts, " "))
	return nil
}

// CloseTab implements mux.Mux: its panes and agents go with it.
func (m *Mux) CloseTab(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("CloseTab"); err != nil {
		return err
	}
	m.drop(func(_, tab, _ string) bool { return tab != id })
	m.record("close-tab %s", id)
	return nil
}

// RenameTab implements mux.Mux.
func (m *Mux) RenameTab(_ context.Context, id, label string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("RenameTab"); err != nil {
		return err
	}
	for i := range m.TabList {
		if m.TabList[i].ID == id {
			m.TabList[i].Label = label
		}
	}
	m.record("rename-tab %s %s", id, label)
	return nil
}

// Run implements mux.Mux.
func (m *Mux) Run(_ context.Context, pane, line string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Run"); err != nil {
		return err
	}
	m.record("run %s %s", pane, line)
	return nil
}

// MovePane implements mux.Mux: the pane (and its agent) joins beside's tab, after beside.
func (m *Mux) MovePane(_ context.Context, pane, beside, direction string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("MovePane"); err != nil {
		return err
	}
	var moved, target *mux.Pane
	for i := range m.PaneList {
		switch m.PaneList[i].ID {
		case pane:
			p := m.PaneList[i]
			moved = &p
		case beside:
			p := m.PaneList[i]
			target = &p
		}
	}
	if moved == nil || target == nil {
		return fmt.Errorf("move %s beside %s: no such pane", pane, beside)
	}
	var ps []mux.Pane
	for _, p := range m.PaneList {
		if p.ID == pane {
			continue
		}
		ps = append(ps, p)
		if p.ID == beside {
			n := *moved
			n.TabID, n.WorkspaceID = target.TabID, target.WorkspaceID
			ps = append(ps, n)
		}
	}
	m.PaneList = ps
	for i := range m.Agents {
		if m.Agents[i].PaneID == pane {
			m.Agents[i].TabID, m.Agents[i].WorkspaceID = target.TabID, target.WorkspaceID
		}
	}
	m.record("move %s %s %s", pane, beside, direction)
	return nil
}

// Foreground implements mux.Mux.
func (m *Mux) Foreground(_ context.Context, pane string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fail("Foreground"); err != nil {
		return nil, err
	}
	if p, ok := m.Procs[pane]; ok {
		return append([]string(nil), p...), nil
	}
	return []string{"zsh"}, nil
}

var _ mux.Mux = (*Mux)(nil)
