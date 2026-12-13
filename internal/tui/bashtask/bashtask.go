// Package bashtask is the tui.Actions adapter that runs the bash task (TASK_BIN), as watch/bash does for the
// daemon: what baton does not run yet keeps its one implementation and its effects there (ADR 0011).
package bashtask

import (
	"context"
	"io"
	"os/exec"

	tea "charm.land/bubbletea/v2"
)

// Task runs commands of the bash task.
type Task struct {
	Bin string   // TASK_BIN, default task
	Env []string // the environment (nil: the process's)
	Dir string   // the working folder ("" : the process's)
}

func (t Task) cmd(ctx context.Context, args []string) *exec.Cmd {
	bin := t.Bin
	if bin == "" {
		bin = "task"
	}
	c := exec.CommandContext(ctx, bin, args...)
	c.Env, c.Dir = t.Env, t.Dir
	return c
}

// Run runs `task <args>` with no terminal and returns stdout and stderr together.
func (t Task) Run(ctx context.Context, args ...string) (string, error) {
	c := t.cmd(ctx, args)
	c.Stdin = nil
	out, err := c.CombinedOutput()
	return string(out), err
}

// Interactive is `task <args>` on the terminal (Bubble Tea hands it over and takes it back).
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
