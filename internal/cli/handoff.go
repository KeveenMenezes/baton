package cli

import (
	"context"
	"fmt"
	"io"
	"time"
)

// handoff moves an existing conversation's knowledge into a task's note, written by that conversation itself: the
// agent (by name or pane) is asked to fill Context, Decisions, Next step and the Log, and this waits until it is
// done. Ported from cmd_handoff (dotfiles task/epic.sh), which used herdr agent prompt --wait.

// How handoff follows the agent: it polls every handoffPoll; once the agent worked and is idle again (or never
// started working within handoffGrace) it is done; after handoffTimeout it gives up. Tests shorten them.
var (
	handoffPoll    = 2 * time.Second
	handoffGrace   = 30 * time.Second
	handoffTimeout = 10 * time.Minute
)

func init() {
	register(Command{Name: "handoff", Usage: "handoff <task-id> <pane|agent>",
		Summary: "ask an agent to write what it knows about a task into its note (moving a conversation to the task)",
		Run:     runHandoff})
}

func runHandoff(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if args, err = e.parse("handoff <task-id> <pane|agent>", args, 2, nil); err != nil {
		return err
	}
	if len(args) < 2 {
		return e.usage("handoff <task-id> <pane|agent>")
	}
	r, err := e.task(args[0])
	if err != nil {
		return err
	}
	target := args[1]
	text := fmt.Sprintf("This work is moving to a dedicated session for task %s. Update %s with what you know about this "+
		"task only (other topics stay out): '## Context' (what and why, a few lines), '## Decisions' ('- YYYY-MM-DD "+
		"decision — why'), '## Next step' (one paragraph: where it stands, what comes next, open questions), and add "+
		"milestones to '## Log' ('- YYYY-MM-DD HH:MM text'). Keep the front matter and the Repositories block as they "+
		"are. Reply only: done.", r.ID, r.Note)
	ctx, cancel := context.WithTimeout(context.Background(), handoffTimeout)
	defer cancel()
	m := e.muxOf(e.errw)
	if err := m.Prompt(ctx, target, text); err != nil {
		return fmt.Errorf("could not reach %s: %w", target, err)
	}
	start, worked := time.Now(), false
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("the agent did not finish in %s; check it in its pane (%s)", handoffTimeout, target)
		case <-time.After(handoffPoll):
		}
		a, ok, err := m.Agent(ctx, target)
		if err != nil || !ok {
			return fmt.Errorf("lost %s; check its note: %s", target, r.Note)
		}
		switch a.Status {
		case "working", "blocked":
			worked = true
			continue
		}
		if worked || time.Since(start) > handoffGrace {
			e.info(fmt.Sprintf("TASK.md of %s updated by %s", r.ID, target))
			return nil
		}
	}
}
