// Package none is the mux adapter for any terminal: it prints the agent commands it would run and lets the user
// run them. It shows nothing, so placing panes returns mux.ErrNoScreen and the caller hands the work back.
package none

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux writes commands to W instead of driving a multiplexer.
type Mux struct{ W io.Writer }

// Name implements mux.Mux.
func (Mux) Name() string { return "none" }

// Snapshot implements mux.Mux: nothing is on screen.
func (Mux) Snapshot(context.Context) (mux.Snapshot, error) { return mux.Snapshot{}, nil }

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

// Notify implements mux.Mux: it prints the notification.
func (m Mux) Notify(_ context.Context, title, body, _ string) error {
	_, err := fmt.Fprintf(m.W, "%s: %s\n", title, body)
	return err
}

// Agent implements mux.Mux: no agent is known.
func (Mux) Agent(context.Context, string) (mux.Agent, bool, error) { return mux.Agent{}, false, nil }

// StartAgent implements mux.Mux: it prints the command to run.
func (m Mux) StartAgent(_ context.Context, s mux.Start) error {
	_, err := fmt.Fprintf(m.W, "# %s\ncd %q && %s %s\n", s.Name, s.Dir, s.Kind, strings.Join(s.Args, " "))
	return err
}

// Prompt implements mux.Mux: it prints what to paste into the agent.
func (m Mux) Prompt(_ context.Context, name, text string) error {
	_, err := fmt.Fprintf(m.W, "# to %s:\n%s\n", name, text)
	return err
}

// RenameAgent implements mux.Mux.
func (Mux) RenameAgent(context.Context, string, string) error { return nil }

var _ mux.Mux = Mux{}
