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

// Mux opens places for tasks and agents and reports on them.
type Mux interface {
	Name() string
	// Open runs cmd in dir in a pane labeled label inside the place named place (a workspace, a tmux session…).
	Open(ctx context.Context, place, label, dir string, cmd []string) (Pane, error)
	Status(ctx context.Context, p Pane) (AgentStatus, error)
	Notify(ctx context.Context, title, body string) error
}
