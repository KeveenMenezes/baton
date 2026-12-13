// Package herdr is the mux adapter for herdr (github.com/KeveenMenezes/herdr): it runs the herdr CLI and reads its
// JSON. In Fase 2 it only reads (Snapshot); opening, labeling and closing panes stay in the bash task's effects
// until Fase 4.
package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux runs Bin (the bash TASK_HERDR: $HERDR_BIN_PATH, else herdr).
type Mux struct{ Bin string }

// New returns the adapter for bin ("" means herdr).
func New(bin string) Mux {
	if bin == "" {
		bin = "herdr"
	}
	return Mux{Bin: bin}
}

// ErrNotYet is returned by what the adapter does not do yet (Fase 4).
var ErrNotYet = errors.New("herdr: not in baton yet (the bash task does it)")

// Name implements mux.Mux.
func (Mux) Name() string { return "herdr" }

// Open implements mux.Mux (Fase 4).
func (Mux) Open(context.Context, string, string, string, []string) (mux.Pane, error) {
	return mux.Pane{}, ErrNotYet
}

// Notify implements mux.Mux (Fase 4).
func (Mux) Notify(context.Context, string, string) error { return ErrNotYet }

// Status implements mux.Mux: the status of the agent in the pane, from a snapshot.
func (m Mux) Status(ctx context.Context, p mux.Pane) (mux.AgentStatus, error) {
	s, err := m.Snapshot(ctx)
	for _, a := range s.Agents {
		if a.PaneID == p.ID {
			return mux.AgentStatus(a.Status), nil
		}
	}
	return mux.StatusUnknown, err
}

// list runs `herdr <what> list` and decodes its result into out (stderr dropped, as the bash hj).
func (m Mux) list(ctx context.Context, what string, out any) error {
	var b bytes.Buffer
	c := exec.CommandContext(ctx, m.Bin, what, "list")
	c.Stdout = &b
	if err := c.Run(); err != nil {
		return fmt.Errorf("herdr %s list: %w", what, err)
	}
	var env struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(b.Bytes(), &env); err != nil {
		return fmt.Errorf("herdr %s list: %w", what, err)
	}
	if len(env.Result) == 0 || string(env.Result) == "null" {
		return nil
	}
	if err := json.Unmarshal(env.Result, out); err != nil {
		return fmt.Errorf("herdr %s list: %w", what, err)
	}
	return nil
}

// Snapshot implements mux.Mux: agent, workspace and tab lists; each one that fails is left empty (the bash
// `hj … || echo '{}'`) and the first error is returned with what was read.
func (m Mux) Snapshot(ctx context.Context) (mux.Snapshot, error) {
	var s mux.Snapshot
	var ag struct {
		Agents []struct {
			PaneID      string `json:"pane_id"`
			TabID       string `json:"tab_id"`
			WorkspaceID string `json:"workspace_id"`
			Name        string `json:"name"`
			Status      string `json:"agent_status"`
			Session     *struct {
				Value string `json:"value"`
			} `json:"agent_session"`
		} `json:"agents"`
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
		Tabs []struct {
			ID          string `json:"tab_id"`
			Label       string `json:"label"`
			WorkspaceID string `json:"workspace_id"`
			Status      string `json:"agent_status"`
		} `json:"tabs"`
	}
	err := errors.Join(m.list(ctx, "agent", &ag), m.list(ctx, "workspace", &ws), m.list(ctx, "tab", &tb))
	for _, a := range ag.Agents {
		x := mux.Agent{PaneID: a.PaneID, TabID: a.TabID, WorkspaceID: a.WorkspaceID, Name: a.Name, Status: a.Status}
		if a.Session != nil {
			x.Session = a.Session.Value
		}
		s.Agents = append(s.Agents, x)
	}
	for _, w := range ws.Workspaces {
		s.Workspaces = append(s.Workspaces, mux.Workspace{ID: w.ID, Label: w.Label, Group: w.Group, AgentStatus: w.Status})
	}
	for _, t := range tb.Tabs {
		s.Tabs = append(s.Tabs, mux.Tab{ID: t.ID, Label: t.Label, WorkspaceID: t.WorkspaceID, AgentStatus: t.Status})
	}
	return s, err
}

var _ mux.Mux = Mux{}
