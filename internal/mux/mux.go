// Package mux is the port to the terminal multiplexer that shows agents: herdr, tmux, or none (print the command).
// Adapters live in subpackages; the core asks for workspaces, tabs, panes and agents, never for a specific tool.
package mux

import (
	"context"
	"errors"
	"strings"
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
	Cwd         string // its shell's folder ("" when the multiplexer does not say)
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

// Headless is a multiplexer that shows nothing (none): the caller prints what to run instead of placing panes. The
// role agents run wherever the user starts them; the agent registry (Claude Code's hooks) says how they are.
type Headless interface{ Headless() }

// Popups is a multiplexer whose popup a command may run in (herdr's): ClosePopup closes the open one, killing what
// runs in it, so a command calls it as its last step.
type Popups interface {
	ClosePopup(ctx context.Context) error
}

// IsHeadless says whether m shows nothing.
func IsHeadless(m Mux) bool { _, ok := m.(Headless); return ok }

// Errors an adapter returns that the caller acts on.
var (
	// ErrNoScreen: the multiplexer is not running or cannot do it (none); the caller hands the work back.
	ErrNoScreen = errors.New("no multiplexer")
	// ErrNotRunning: the multiplexer has no server running or is not installed, so nothing is on its screen; any other
	// failure says nothing about what is.
	ErrNotRunning = errors.New("not running")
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

	// The life cycle's calls (task open, park, close, relayout).

	// Groups says whether workspaces can be put in named groups (the workspace-per-task layout needs them).
	Groups(ctx context.Context) bool
	// CreateWorkspace opens a workspace labeled label, its shell in dir, without focus, in group when group is not
	// "" (and Groups is true); it returns the workspace, its first tab and that tab's pane.
	CreateWorkspace(ctx context.Context, dir, label, group string) (ws, tab, pane string, err error)
	CloseWorkspace(ctx context.Context, id string) error
	RenameWorkspace(ctx context.Context, id, label string) error
	// SetGroup moves a workspace into group ("" takes it out of its group).
	SetGroup(ctx context.Context, ws, group string) error
	// ReportGroup sets and clears a group's sidebar tokens (the WIP count).
	ReportGroup(ctx context.Context, group string, m Metadata) error
	CloseTab(ctx context.Context, id string) error
	RenameTab(ctx context.Context, id, label string) error
	// Run runs a command line in pane's shell (as typed there, then Enter).
	Run(ctx context.Context, pane, line string) error
	// MovePane moves pane next to beside ("right" or "down" of it), into beside's tab; the agent in it keeps running.
	MovePane(ctx context.Context, pane, beside, direction string) error
	// Foreground lists the names of the processes in pane's foreground (its shell when nothing else runs), as
	// basenames without a login shell's "-".
	Foreground(ctx context.Context, pane string) ([]string, error)
}

// shells are the commands of a pane at its prompt: nothing runs there that closing the pane would lose.
// Ported from shell_only (dotfiles task/layout.sh).
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "fish": true, "nu": true, "dash": true,
	"ksh": true, "mksh": true, "tcsh": true, "csh": true, "elvish": true, "xonsh": true, "pwsh": true, "login": true}

// Shell says whether a foreground process name is a shell at its prompt.
func Shell(name string) bool { return shells[strings.TrimPrefix(name, "-")] }

// ShellOnly says whether every foreground process is a shell (an empty list too).
func ShellOnly(procs []string) bool {
	for _, p := range procs {
		if !Shell(p) {
			return false
		}
	}
	return true
}

// Command is the line that starts an agent in its folder, for the user to run in a terminal (mux none): one call of
// sh, `sh -c '<script>' sh dir name kind args…`, so it runs the same from any shell (sh, bash, zsh, fish, nu: none
// of them reads POSIX's `cd … && VAR=… cmd`, nu and fish included). The words are single-quoted, which every one
// of those shells reads alike while a word holds no ' and no \; one that does makes the line POSIX-only. BATON_AGENT
// names the agent to the hooks that fill the agent registry.
func Command(s Start) string {
	var script, words []string
	if s.Dir != "" {
		script, words = append(script, `cd "$1"`, "shift"), append(words, s.Dir)
	}
	if s.Name != "" {
		script, words = append(script, `export BATON_AGENT="$1"`, "shift"), append(words, s.Name)
	}
	words = append(append(words, s.Kind), s.Args...)
	line := []string{"sh", "-c", "'" + strings.Join(append(script, `exec "$@"`), " && ") + "'", "sh"}
	for _, w := range words {
		line = append(line, Quote(w))
	}
	return strings.Join(line, " ")
}

// Script is a POSIX script that starts an agent in its folder, with BATON_AGENT set, and removes itself first: the
// tmux adapter writes it to a file and types only `sh <file>`, which every shell runs alike.
func Script(s Start) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# written by baton: starts " + s.Name + " and removes itself\nrm -f -- \"$0\"\n")
	if s.Dir != "" {
		b.WriteString("cd " + Quote(s.Dir) + " || exit 1\n")
	}
	if s.Name != "" {
		b.WriteString("BATON_AGENT=" + Quote(s.Name) + "; export BATON_AGENT\n")
	}
	words := []string{Quote(s.Kind)}
	for _, a := range s.Args {
		words = append(words, Quote(a))
	}
	b.WriteString("exec " + strings.Join(words, " ") + "\n")
	return b.String()
}

// Quote quotes a word for a POSIX shell: as it is when it is plain, else in single quotes.
func Quote(w string) string {
	if w != "" && strings.Trim(w, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+%@") == "" {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}
