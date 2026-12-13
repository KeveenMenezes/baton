// Package mux is the port to the terminal multiplexer that shows agents: herdr, tmux, or none (print the command).
// Adapters live in subpackages; the core asks for workspaces, tabs, panes and agents, never for a specific tool.
package mux

import (
	"context"
	"errors"
)

// AgentStatus is what the multiplexer knows about an agent's pane.
type AgentStatus string

// The statuses an adapter reports.
const (
	StatusUnknown AgentStatus = ""
	StatusIdle    AgentStatus = "idle"
	StatusWorking AgentStatus = "working"
	StatusBlocked AgentStatus = "blocked" // waiting on the user: an approval or a question
)

// Busy says whether an agent in that status must be left alone (never closed or replaced).
func Busy(s string) bool { return s == string(StatusWorking) || s == string(StatusBlocked) }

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

// Pane is a terminal inside a tab, in the multiplexer's order.
type Pane struct {
	ID          string
	TabID       string
	WorkspaceID string
	Label       string
	AgentStatus string // "" when no agent runs in it
}

// Agent is a pane running a coding agent, with the agent's session id when the multiplexer knows it.
type Agent struct {
	PaneID      string
	TabID       string
	WorkspaceID string
	Name        string
	Session     string
	Status      string // idle | working | blocked | done | unknown ("" when none)
	Cwd         string // the foreground process's folder (else the pane's)
}

// Snapshot is everything the multiplexer shows at one moment: what status, list and the board read.
type Snapshot struct {
	Workspaces []Workspace
	Tabs       []Tab
	Agents     []Agent
}

// Metadata is what a workspace reports to the multiplexer's sidebar: tokens to set and tokens to clear, under a
// source (the multiplexer keeps one set of tokens per source).
type Metadata struct {
	Source string
	Set    [][2]string // key, value, in order
	Clear  []string
}

// Focus names what to bring to the front; empty fields are skipped (agent by pane id).
type Focus struct{ Workspace, Tab, Agent string }

// Start says how to start an agent in an existing pane.
type Start struct {
	Name string   // the agent's name in the multiplexer
	Kind string   // the agent runtime (claude)
	Pane string   // the pane it runs in
	Dir  string   // the folder it runs in (the pane's; none prints it)
	Args []string // the runtime's arguments
}

// Errors an adapter returns that the caller acts on.
var (
	// ErrNoScreen: the multiplexer is not running or cannot do it (none); the caller hands the work back.
	ErrNoScreen = errors.New("no multiplexer")
	// ErrShellLoading: the pane's shell is still starting (direnv, prompt); starting the agent may be retried.
	ErrShellLoading = errors.New("the pane's shell is not ready yet")
	// ErrAgentNotReady: the agent waits on a prompt in its pane (the folder's trust prompt, the first time).
	ErrAgentNotReady = errors.New("the agent is waiting in its pane")
)

// Mux lists and drives what the multiplexer shows. Every call is one round trip; a failing call returns an error
// and changes nothing the caller relies on.
type Mux interface {
	Name() string
	// Snapshot lists the workspaces, tabs and agents; an absent or failing multiplexer gives an empty one and the
	// error.
	Snapshot(ctx context.Context) (Snapshot, error)
	// Tabs lists a workspace's tabs, Panes its panes (both in the multiplexer's order).
	Tabs(ctx context.Context, ws string) ([]Tab, error)
	Panes(ctx context.Context, ws string) ([]Pane, error)
	// Pane reads one pane.
	Pane(ctx context.Context, id string) (Pane, error)
	// CreateTab opens a tab labeled label in ws, its shell in dir, without focus; it returns the tab and its pane.
	CreateTab(ctx context.Context, ws, dir, label string) (tab, pane string, err error)
	// Split opens a pane next to pane ("right" or "down"), its shell in dir, without focus; ratio 0 is the default.
	Split(ctx context.Context, pane, direction, dir string, ratio float64) (string, error)
	// Swap exchanges two panes' places.
	Swap(ctx context.Context, a, b string) error
	ClosePane(ctx context.Context, id string) error
	RenamePane(ctx context.Context, id, label string) error
	// Report sets and clears a workspace's sidebar tokens.
	Report(ctx context.Context, ws string, m Metadata) error
	// Notify shows a notification (sound: a named sound, "" for none).
	Notify(ctx context.Context, title, body, sound string) error
	Focus(ctx context.Context, f Focus) error
	// Agent finds a live agent by name (ok false when none answers to it).
	Agent(ctx context.Context, name string) (a Agent, ok bool, err error)
	// StartAgent starts an agent; ErrShellLoading and ErrAgentNotReady are returned as such.
	StartAgent(ctx context.Context, s Start) error
	// Prompt submits text to a named agent.
	Prompt(ctx context.Context, name, text string) error
	// RenameAgent names the agent running in pane.
	RenameAgent(ctx context.Context, pane, name string) error
}
