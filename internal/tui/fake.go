package tui

import (
	"context"
	"io"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// Fake is an Actions for tests: it records every command and answers from Out (by the command's words joined with
// spaces; "" when missing).
type Fake struct {
	mu    sync.Mutex
	Calls []string
	Out   map[string]string
	Err   map[string]error
}

// Run records the command and answers it.
func (f *Fake) Run(_ context.Context, args ...string) (string, error) {
	k := strings.Join(args, " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, k)
	return f.Out[k], f.Err[k]
}

// Interactive records the command as "exec <words>" when it runs.
func (f *Fake) Interactive(args ...string) tea.ExecCommand {
	return &fakeExec{f: f, k: "exec " + strings.Join(args, " ")}
}

// Called is the recorded commands.
func (f *Fake) Called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Calls...)
}

type fakeExec struct {
	f *Fake
	k string
}

func (e *fakeExec) Run() error {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	e.f.Calls = append(e.f.Calls, e.k)
	return e.f.Err[e.k]
}
func (e *fakeExec) SetStdin(io.Reader)  {}
func (e *fakeExec) SetStdout(io.Writer) {}
func (e *fakeExec) SetStderr(io.Writer) {}
