// Package mux is the port to the terminal multiplexer that shows agents: herdr, tmux, or none (print the command).
// Adapters live in subpackages; the core asks for places and panes, never for a specific tool.
package mux

import "context"

// AgentStatus is what the multiplexer knows about an agent's pane.
type AgentStatus string

// The statuses an adapter reports.
const (
	StatusUnknown AgentStatus = ""
	StatusIdle    AgentStatus = "idle"
	StatusWorking AgentStatus = "working"
	StatusBlocked AgentStatus = "blocked" // waiting on the user: an approval or a question
)

// Pane is a place where a command or an agent runs.
type Pane struct {
	ID    string
	Label string
}

// Workspace is a place (a herdr workspace, a tmux session) as the multiplexer lists it.
type Workspace struct {
	ID          string
	Label       string
	Group       string
	AgentStatus string
}

// Tab is a tab of a workspace.
type Tab struct {
	ID          string
	Label       string
	WorkspaceID string
	AgentStatus string // the status the multiplexer shows for the tab ("" when none)
}

// Agent is a pane running a coding agent, with the agent's session id when the multiplexer knows it.
type Agent struct {
	PaneID      string
	TabID       string
	WorkspaceID string
	Name        string
	Session     string
	Status      string // idle | working | blocked | done | unknown ("" when none)
}

// Snapshot is everything the multiplexer shows at one moment: what status, list and the board read.
type Snapshot struct {
	Workspaces []Workspace
	Tabs       []Tab
	Agents     []Agent
}

// Mux opens places for tasks and agents and reports on them.
type Mux interface {
	Name() string
	// Snapshot lists the workspaces, tabs and agents; an absent or failing multiplexer gives an empty one and the
	// error.
	Snapshot(ctx context.Context) (Snapshot, error)
	// Open runs cmd in dir in a pane labeled label inside the place named place (a workspace, a tmux session…).
	Open(ctx context.Context, place, label, dir string, cmd []string) (Pane, error)
	Status(ctx context.Context, p Pane) (AgentStatus, error)
	Notify(ctx context.Context, title, body string) error
}
