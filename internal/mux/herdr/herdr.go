// Package herdr is the mux adapter for herdr (github.com/KeveenMenezes/herdr): it runs the herdr CLI and reads its
// JSON, the same commands the bash task's `hj` runs (dotfiles task/lib.sh), stderr dropped.
package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux runs Bin (the bash TASK_HERDR: $HERDR_BIN_PATH, else herdr).
type Mux struct {
	Bin string
	// run runs one herdr command: its stdout, and its stderr only when it fails (tests swap it).
	run func(ctx context.Context, args []string) (out, errOut []byte, err error)
}

// New returns the adapter for bin ("" means herdr).
func New(bin string) Mux {
	if bin == "" {
		bin = "herdr"
	}
	return Mux{Bin: bin}
}

func (m Mux) do(ctx context.Context, args []string) ([]byte, []byte, error) {
	if m.run != nil {
		return m.run(ctx, args)
	}
	return m.exec(ctx, args)
}

func (m Mux) exec(ctx context.Context, args []string) ([]byte, []byte, error) {
	var out, errOut bytes.Buffer
	c := exec.CommandContext(ctx, m.Bin, args...)
	c.Stdout, c.Stderr = &out, &errOut
	err := c.Run()
	return out.Bytes(), errOut.Bytes(), err
}

// Name implements mux.Mux.
func (Mux) Name() string { return "herdr" }

// call runs a command and decodes its "result" into out (nil: only the exit code counts).
func (m Mux) call(ctx context.Context, out any, args ...string) error {
	b, _, err := m.do(ctx, args)
	what := "herdr " + strings.Join(args[:min(2, len(args))], " ")
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if out == nil {
		return nil
	}
	var env struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if len(env.Result) == 0 || string(env.Result) == "null" {
		return nil
	}
	if err := json.Unmarshal(env.Result, out); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

type jsonAgent struct {
	PaneID      string `json:"pane_id"`
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Status      string `json:"agent_status"`
	Cwd         string `json:"cwd"`
	FgCwd       string `json:"foreground_cwd"`
	Session     *struct {
		Value string `json:"value"`
	} `json:"agent_session"`
}

func (a jsonAgent) agent() mux.Agent {
	x := mux.Agent{PaneID: a.PaneID, TabID: a.TabID, WorkspaceID: a.WorkspaceID, Name: a.Name, Status: a.Status, Cwd: a.FgCwd}
	if x.Cwd == "" {
		x.Cwd = a.Cwd
	}
	if a.Session != nil {
		x.Session = a.Session.Value
	}
	return x
}

type jsonTab struct {
	ID          string `json:"tab_id"`
	Label       string `json:"label"`
	WorkspaceID string `json:"workspace_id"`
	Status      string `json:"agent_status"`
}

type jsonPane struct {
	ID          string `json:"pane_id"`
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Label       string `json:"label"`
	Status      string `json:"agent_status"`
}

func (p jsonPane) pane() mux.Pane {
	return mux.Pane{ID: p.ID, TabID: p.TabID, WorkspaceID: p.WorkspaceID, Label: p.Label, AgentStatus: p.Status}
}

// Snapshot implements mux.Mux: agent, workspace and tab lists; each one that fails is left empty (the bash
// `hj … || echo '{}'`) and the first error is returned with what was read.
func (m Mux) Snapshot(ctx context.Context) (mux.Snapshot, error) {
	var s mux.Snapshot
	var ag struct {
		Agents []jsonAgent `json:"agents"`
	}
	var ws struct {
		Workspaces []struct {
			ID     string `json:"workspace_id"`
			Label  string `json:"label"`
			Group  string `json:"group"`
			Status string `json:"agent_status"`
		} `json:"workspaces"`
	}
	var tb struct {
		Tabs []jsonTab `json:"tabs"`
	}
	err := errors.Join(m.call(ctx, &ag, "agent", "list"), m.call(ctx, &ws, "workspace", "list"), m.call(ctx, &tb, "tab", "list"))
	for _, a := range ag.Agents {
		s.Agents = append(s.Agents, a.agent())
	}
	for _, w := range ws.Workspaces {
		s.Workspaces = append(s.Workspaces, mux.Workspace{ID: w.ID, Label: w.Label, Group: w.Group, AgentStatus: w.Status})
	}
	for _, t := range tb.Tabs {
		s.Tabs = append(s.Tabs, mux.Tab{ID: t.ID, Label: t.Label, WorkspaceID: t.WorkspaceID, AgentStatus: t.Status})
	}
	return s, err
}

// Tabs implements mux.Mux (tab_find's list).
func (m Mux) Tabs(ctx context.Context, ws string) ([]mux.Tab, error) {
	var r struct {
		Tabs []jsonTab `json:"tabs"`
	}
	err := m.call(ctx, &r, "tab", "list", "--workspace", ws)
	out := make([]mux.Tab, 0, len(r.Tabs))
	for _, t := range r.Tabs {
		out = append(out, mux.Tab{ID: t.ID, Label: t.Label, WorkspaceID: t.WorkspaceID, AgentStatus: t.Status})
	}
	return out, err
}

// Panes implements mux.Mux (tab_pane_labeled's and tab_root_pane's list).
func (m Mux) Panes(ctx context.Context, ws string) ([]mux.Pane, error) {
	var r struct {
		Panes []jsonPane `json:"panes"`
	}
	err := m.call(ctx, &r, "pane", "list", "--workspace", ws)
	out := make([]mux.Pane, 0, len(r.Panes))
	for _, p := range r.Panes {
		out = append(out, p.pane())
	}
	return out, err
}

// Pane implements mux.Mux.
func (m Mux) Pane(ctx context.Context, id string) (mux.Pane, error) {
	var r struct {
		Pane jsonPane `json:"pane"`
	}
	err := m.call(ctx, &r, "pane", "get", id)
	return r.Pane.pane(), err
}

// CreateTab implements mux.Mux. Ported from tab_create (dotfiles task/lib.sh).
func (m Mux) CreateTab(ctx context.Context, ws, dir, label string) (string, string, error) {
	var r struct {
		Tab      jsonTab  `json:"tab"`
		RootPane jsonPane `json:"root_pane"`
	}
	if err := m.call(ctx, &r, "tab", "create", "--workspace", ws, "--cwd", dir, "--label", label, "--no-focus"); err != nil {
		return "", "", err
	}
	if r.Tab.ID == "" || r.RootPane.ID == "" {
		return "", "", fmt.Errorf("herdr tab create: no tab in the answer")
	}
	return r.Tab.ID, r.RootPane.ID, nil
}

// Split implements mux.Mux. Ported from pane_split (dotfiles task/lib.sh).
func (m Mux) Split(ctx context.Context, pane, direction, dir string, ratio float64) (string, error) {
	args := []string{"pane", "split", "--pane", pane, "--direction", direction, "--cwd", dir, "--no-focus"}
	if ratio > 0 {
		args = append(args, "--ratio", strconv.FormatFloat(ratio, 'f', -1, 64))
	}
	var r struct {
		Pane jsonPane `json:"pane"`
	}
	if err := m.call(ctx, &r, args...); err != nil {
		return "", err
	}
	if r.Pane.ID == "" {
		return "", fmt.Errorf("herdr pane split: no pane in the answer")
	}
	return r.Pane.ID, nil
}

// Swap implements mux.Mux.
func (m Mux) Swap(ctx context.Context, a, b string) error {
	return m.call(ctx, nil, "pane", "swap", "--source-pane", a, "--target-pane", b)
}

// ClosePane implements mux.Mux.
func (m Mux) ClosePane(ctx context.Context, id string) error {
	return m.call(ctx, nil, "pane", "close", id)
}

// RenamePane implements mux.Mux. Ported from pane_label (dotfiles task/lib.sh).
func (m Mux) RenamePane(ctx context.Context, id, label string) error {
	return m.call(ctx, nil, "pane", "rename", id, label)
}

// Report implements mux.Mux: `workspace report-metadata` (visual_report, dotfiles task/visual.sh).
func (m Mux) Report(ctx context.Context, ws string, md mux.Metadata) error {
	args := []string{"workspace", "report-metadata", ws, "--source", md.Source}
	for _, t := range md.Set {
		args = append(args, "--token", t[0]+"="+t[1])
	}
	for _, k := range md.Clear {
		args = append(args, "--clear-token", k)
	}
	return m.call(ctx, nil, args...)
}

// Notify implements mux.Mux: `notification show`.
func (m Mux) Notify(ctx context.Context, title, body, sound string) error {
	args := []string{"notification", "show", title, "--body", body}
	if sound != "" {
		args = append(args, "--sound", sound)
	}
	return m.call(ctx, nil, args...)
}

// Focus implements mux.Mux: workspace, then tab, then agent, each when named; the first error stops.
func (m Mux) Focus(ctx context.Context, f mux.Focus) error {
	for _, s := range [][2]string{{"workspace", f.Workspace}, {"tab", f.Tab}, {"agent", f.Agent}} {
		if s[1] == "" {
			continue
		}
		if err := m.call(ctx, nil, s[0], "focus", s[1]); err != nil {
			return err
		}
	}
	return nil
}

// Agent implements mux.Mux: `agent get <name>`; herdr exits non-zero when no agent has that name.
func (m Mux) Agent(ctx context.Context, name string) (mux.Agent, bool, error) {
	var r struct {
		Agent *jsonAgent `json:"agent"`
	}
	if err := m.call(ctx, &r, "agent", "get", name); err != nil || r.Agent == nil || r.Agent.PaneID == "" {
		return mux.Agent{}, false, nil
	}
	return r.Agent.agent(), true, nil
}

// StartAgent implements mux.Mux: `agent start` with a 60 s timeout, as role_up runs it (dotfiles task/epic.sh).
func (m Mux) StartAgent(ctx context.Context, s mux.Start) error {
	args := append([]string{"agent", "start", s.Name, "--kind", s.Kind, "--pane", s.Pane, "--timeout", "60000", "--"}, s.Args...)
	out, errOut, err := m.do(ctx, args)
	all := string(out) + string(errOut)
	var r struct {
		Result *struct {
			Agent json.RawMessage `json:"agent"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(out, &r)
	switch {
	case err == nil && r.Result != nil && len(r.Result.Agent) > 0 && string(r.Result.Agent) != "null":
		return nil
	case strings.Contains(all, "not an available shell"):
		return mux.ErrShellLoading
	case strings.Contains(all, "agent_not_ready"):
		return mux.ErrAgentNotReady
	case r.Error != nil && r.Error.Message != "":
		return errors.New(r.Error.Message)
	}
	return errors.New(strings.TrimSpace(all))
}

// Prompt implements mux.Mux.
func (m Mux) Prompt(ctx context.Context, name, text string) error {
	return m.call(ctx, nil, "agent", "prompt", name, text)
}

// RenameAgent implements mux.Mux.
func (m Mux) RenameAgent(ctx context.Context, pane, name string) error {
	return m.call(ctx, nil, "agent", "rename", pane, name)
}

var _ mux.Mux = Mux{}
