// Package bash runs the steps of `baton watch` that are still commands of the bash task (dotfiles bin/task):
// epic sync --all, autopark and the PR sync and nudge of one task in ship (the hidden __cycle-tick).
package bash

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Task runs Bin (TASK_BIN, else task in PATH) with Env (nil: the process's environment).
type Task struct {
	Bin string
	Env []string
}

func (t Task) cmd(ctx context.Context, extra []string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, t.Bin, args...)
	if t.Env != nil || extra != nil {
		env := t.Env
		if env == nil {
			env = os.Environ()
		}
		c.Env = append(append([]string{}, env...), extra...)
	}
	return c
}

// EpicSync runs `task epic sync --all` with autopark off (watch runs it on its own clock); a failure carries stderr.
func (t Task) EpicSync(ctx context.Context) error {
	var errb bytes.Buffer
	c := t.cmd(ctx, []string{"TASK_NO_AUTOPARK=1"}, "epic", "sync", "--all")
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		if s := strings.TrimSpace(errb.String()); s != "" {
			return errors.New(s)
		}
		return fmt.Errorf("task epic sync: %w", err)
	}
	return nil
}

// Autopark runs `task autopark` and returns its stdout and stderr.
func (t Task) Autopark(ctx context.Context) (string, error) {
	out, err := t.cmd(ctx, nil, "autopark").CombinedOutput()
	return string(out), err
}

// CycleTick runs `task __cycle-tick <id> [--sync]`.
func (t Task) CycleTick(ctx context.Context, id string, sync bool) error {
	args := []string{"__cycle-tick", id}
	if sync {
		args = append(args, "--sync")
	}
	return t.cmd(ctx, nil, args...).Run()
}
