// Package proc is the tui.Actions adapter that runs a program — baton itself, for the screens' keys — and the
// other programs the screens hand the terminal to (the editor, a shell) or read (zoxide, git).
package proc

import (
	"context"
	"io"
	"os/exec"
	"syscall"

	tea "charm.land/bubbletea/v2"
)

// Task runs commands of one binary (baton).
type Task struct {
	Bin string   // the binary, default baton
	Env []string // the environment (nil: the process's)
	Dir string   // the working folder ("" : the process's)
	// RunEnv is added to Env for Run only: a command on the terminal does not get it.
	RunEnv []string
}

func (t Task) cmd(ctx context.Context, args []string) *exec.Cmd {
	bin := t.Bin
	if bin == "" {
		bin = "baton"
	}
	c := exec.CommandContext(ctx, bin, args...)
	c.Env, c.Dir = t.Env, t.Dir
	return c
}

// Run runs `<bin> <args>` with no terminal and returns stdout and stderr together.
func (t Task) Run(ctx context.Context, args ...string) (string, error) {
	c := t.cmd(ctx, args)
	c.Stdin = nil
	if len(t.RunEnv) > 0 {
		c.Env = append(c.Environ(), t.RunEnv...)
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no terminal to ask on; outlives a pane it closes
	out, err := c.CombinedOutput()
	return string(out), err
}

// Interactive is `<bin> <args>` on the terminal (Bubble Tea hands it over and takes it back).
func (t Task) Interactive(args ...string) tea.ExecCommand {
	c := t.cmd(context.Background(), args)
	return &term{c}
}

// Command is any program on the terminal (the hub's editor, a shell in a folder).
func Command(dir, name string, args ...string) tea.ExecCommand {
	c := exec.Command(name, args...)
	c.Dir = dir
	return &term{c}
}

type term struct{ c *exec.Cmd }

func (t *term) Run() error { return t.c.Run() }
func (t *term) SetStdin(r io.Reader) {
	if t.c.Stdin == nil {
		t.c.Stdin = r
	}
}
func (t *term) SetStdout(w io.Writer) {
	if t.c.Stdout == nil {
		t.c.Stdout = w
	}
}
func (t *term) SetStderr(w io.Writer) {
	if t.c.Stderr == nil {
		t.c.Stderr = w
	}
}

// Output runs a program off screen in dir and returns its stdout (the hub's zoxide folders, a worktree's git state).
func Output(ctx context.Context, dir, name string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	out, err := c.Output()
	return string(out), err
}
