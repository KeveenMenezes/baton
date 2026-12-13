// Package none is the mux adapter for any terminal: it prints the agent commands it would run and the text to give
// them, and lets the user run them where they like. It shows nothing (placing panes returns mux.ErrNoScreen); the
// agents it knows are those of the agent registry, which Claude Code's hooks fill (ADR 0009).
package none

import (
	"context"
	"fmt"
	"io"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux writes commands to W instead of driving a multiplexer. Agents lists the registry's live entries (nil: none).
type Mux struct {
	W        io.Writer                                           // where it prints (nil: nowhere)
	Agents   func() []agentstate.Entry                           // the registry's live agents (nil: none)
	Notifier func(ctx context.Context, title, body string) error // a desktop notification too (nil: printed only)
}

func (m Mux) out() io.Writer {
	if m.W == nil {
		return io.Discard
	}
	return m.W
}

// Headless implements mux.Headless.
func (Mux) Headless() {}

// Name implements mux.Mux.
func (Mux) Name() string { return "none" }

// Snapshot implements mux.Mux: no workspace or tab, the registry's agents.
func (m Mux) Snapshot(context.Context) (mux.Snapshot, error) {
	var snap mux.Snapshot
	if m.Agents == nil {
		return snap, nil
	}
	for _, e := range m.Agents() {
		snap.Agents = append(snap.Agents, mux.Agent{PaneID: e.Pane, Name: e.Name, Session: e.Session, Status: e.Status, Cwd: e.Cwd})
	}
	return snap, nil
}

// Tabs implements mux.Mux.
func (Mux) Tabs(context.Context, string) ([]mux.Tab, error) { return nil, mux.ErrNoScreen }

// Panes implements mux.Mux.
func (Mux) Panes(context.Context, string) ([]mux.Pane, error) { return nil, mux.ErrNoScreen }

// Pane implements mux.Mux.
func (Mux) Pane(context.Context, string) (mux.Pane, error) { return mux.Pane{}, mux.ErrNoScreen }

// CreateTab implements mux.Mux.
func (Mux) CreateTab(context.Context, string, string, string) (string, string, error) {
	return "", "", mux.ErrNoScreen
}

// Split implements mux.Mux.
func (Mux) Split(context.Context, string, string, string, float64) (string, error) {
	return "", mux.ErrNoScreen
}

// Swap implements mux.Mux.
func (Mux) Swap(context.Context, string, string) error { return mux.ErrNoScreen }

// ClosePane implements mux.Mux.
func (Mux) ClosePane(context.Context, string) error { return mux.ErrNoScreen }

// RenamePane implements mux.Mux.
func (Mux) RenamePane(context.Context, string, string) error { return mux.ErrNoScreen }

// Report implements mux.Mux: there is no sidebar to report to.
func (Mux) Report(context.Context, string, mux.Metadata) error { return nil }

// Focus implements mux.Mux.
func (Mux) Focus(context.Context, mux.Focus) error { return nil }

// Notify implements mux.Mux: it prints the notification, and shows it on the desktop when there is a Notifier.
func (m Mux) Notify(ctx context.Context, title, body, _ string) error {
	_, err := fmt.Fprintf(m.out(), "%s: %s\n", title, body)
	if m.Notifier != nil {
		_ = m.Notifier(ctx, title, body) // printed already: a desktop without notifications is no failure
	}
	return err
}

// Agent implements mux.Mux: the registry's newest agent of that name.
func (m Mux) Agent(ctx context.Context, name string) (mux.Agent, bool, error) {
	snap, _ := m.Snapshot(ctx)
	for _, a := range snap.Agents {
		if name != "" && a.Name == name {
			return a, true, nil
		}
	}
	return mux.Agent{}, false, nil
}

// StartAgent implements mux.Mux: it prints the command to run, in a terminal of the user's choice.
func (m Mux) StartAgent(_ context.Context, s mux.Start) error {
	_, err := fmt.Fprintf(m.out(), "# start %s in a terminal:\n%s\n", s.Name, mux.Command(s))
	return err
}

// Prompt implements mux.Mux: it prints what to paste into the agent.
func (m Mux) Prompt(_ context.Context, name, text string) error {
	_, err := fmt.Fprintf(m.out(), "# paste into %s:\n%s\n", name, text)
	return err
}

// RenameAgent implements mux.Mux.
func (Mux) RenameAgent(context.Context, string, string) error { return nil }

// Groups implements mux.Mux: nothing to group.
func (Mux) Groups(context.Context) bool { return false }

// CreateWorkspace implements mux.Mux: no screen.
func (Mux) CreateWorkspace(context.Context, string, string, string) (string, string, string, error) {
	return "", "", "", mux.ErrNoScreen
}

// CloseWorkspace implements mux.Mux: no screen.
func (Mux) CloseWorkspace(context.Context, string) error { return mux.ErrNoScreen }

// RenameWorkspace implements mux.Mux: no screen.
func (Mux) RenameWorkspace(context.Context, string, string) error { return mux.ErrNoScreen }

// SetGroup implements mux.Mux: no screen.
func (Mux) SetGroup(context.Context, string, string) error { return mux.ErrNoScreen }

// ReportGroup implements mux.Mux: nothing to report to.
func (Mux) ReportGroup(context.Context, string, mux.Metadata) error { return nil }

// CloseTab implements mux.Mux: no screen.
func (Mux) CloseTab(context.Context, string) error { return mux.ErrNoScreen }

// RenameTab implements mux.Mux: no screen.
func (Mux) RenameTab(context.Context, string, string) error { return mux.ErrNoScreen }

// Run implements mux.Mux: no screen.
func (Mux) Run(context.Context, string, string) error { return mux.ErrNoScreen }

// MovePane implements mux.Mux: no screen.
func (Mux) MovePane(context.Context, string, string, string) error { return mux.ErrNoScreen }

// Foreground implements mux.Mux: no screen.
func (Mux) Foreground(context.Context, string) ([]string, error) { return nil, mux.ErrNoScreen }

var (
	_ mux.Mux      = Mux{}
	_ mux.Headless = Mux{}
)
