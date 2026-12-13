// Package none is the mux adapter for any terminal: it prints what it would run and lets the user run it.
package none

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// Mux writes commands to W instead of opening panes.
type Mux struct{ W io.Writer }

// Name implements mux.Mux.
func (Mux) Name() string { return "none" }

// Open implements mux.Mux: it prints the command to run.
func (m Mux) Open(_ context.Context, place, label, dir string, cmd []string) (mux.Pane, error) {
	_, err := fmt.Fprintf(m.W, "# %s · %s\ncd %q && %s\n", place, label, dir, strings.Join(cmd, " "))
	return mux.Pane{ID: place + "/" + label, Label: label}, err
}

// Status implements mux.Mux: without a multiplexer nothing is known.
func (Mux) Status(context.Context, mux.Pane) (mux.AgentStatus, error) { return mux.StatusUnknown, nil }

// Snapshot implements mux.Mux: nothing is on screen.
func (Mux) Snapshot(context.Context) (mux.Snapshot, error) { return mux.Snapshot{}, nil }

// Notify implements mux.Mux.
func (m Mux) Notify(_ context.Context, title, body string) error {
	_, err := fmt.Fprintf(m.W, "%s: %s\n", title, body)
	return err
}

var _ mux.Mux = Mux{}
