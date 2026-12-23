package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/preflight"
	"github.com/KeveenMenezes/baton/internal/store"
)

func init() {
	register(Command{Name: "preflight", Usage: "preflight <id|.> [--list]",
		Summary: "the environment checks before the tester (config.toml [[preflight]], GitHub); the waiting tester starts when all pass",
		Run:     runPreflight})
}

// preflight is what only the user can fix before the tester of the task starts, one line each.
func (e *env) preflight(ctx context.Context, r store.Ref) []string {
	if host.Preflight != nil {
		return host.Preflight(r.ID)
	}
	run := preflight.Runner{P: e.Preflight, GH: e.Tracker.GH, Direnv: e.Tracker.Direnv}
	return run.Problems(ctx, preflight.Task{ID: r.ID, Dir: r.Dir, Space: e.spaceOf(r.Dir)})
}

// runPreflight runs the checks and prints what fails ("blocked: …") or "preflight: all good"; when the check waits
// on them (check, test phase, blocked: env) and all pass, the tester starts. --list prints only the failing checks,
// one per line, and changes nothing (the bash preflight).
// Ported from cmd_preflight (dotfiles task/cycle.sh).
func runPreflight(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	list := false
	rest, err := e.parse("preflight <id|.> [--list]", args, 1, opts{"--list": &list})
	if err != nil {
		return err
	}
	r, err := e.task(value(rest, 0))
	if err != nil {
		return err
	}
	p := e.preflight(context.Background(), r)
	if list {
		for _, l := range p {
			fmt.Fprintln(out, l)
		}
		return nil
	}
	if len(p) > 0 {
		fmt.Fprintf(out, "blocked: %s\n", strings.Join(p, "\n"))
	} else {
		fmt.Fprintln(out, "preflight: all good")
	}
	st, err := e.st.State(r.NoteDir)
	if err != nil {
		return err
	}
	st = cycle.NormalizeState(st)
	if st.Stage == model.StageCheck && st.CheckPhase == "test" && len(st.EnvBlocked) > 0 {
		e.apply(r, cycle.Outcome{Effects: []cycle.Effect{{"start-tester"}}})
	}
	return nil
}
