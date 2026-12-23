package cli

import (
	"fmt"
	"io"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
)

// The cycle's moves: the user's (stage, approve) and the agents' (ready). Each writes the state under its lock, then
// the Log and the block under Next step, then runs the effects on screen (ADR 0005).
// Ported from cmd_stage, cmd_ready, cmd_approve (dotfiles task/cycle.sh).

func init() {
	register(Command{Name: "stage", Usage: "stage <id|.> [stage] [--check yes|no[: why]] [--yes] [--json]",
		Summary: "show or set the stage (the user's confirmation; clears the proposal)", Run: runStage})
	register(Command{Name: "ready", Usage: "ready <id|.> <next> [--note text] [--check yes|no[: why]] [--json]",
		Summary: "an agent says its part is done (the cycle moves by itself where it can)", Run: runReady})
	register(Command{Name: "approve", Usage: "approve <id|.> [--check yes|no[: why]]",
		Summary: "gate 1: the user approves the plan and its check decision", Run: runApprove})
}

func runStage(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var id, s, chk string
	var json, yes bool
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--json":
			json = true
		case "--yes", "-y":
			yes = true
		case "--check":
			i++
			chk = value(args, i)
		default:
			if id == "" {
				id = a
			} else {
				s = a
			}
		}
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	at := host.Now()
	if chk != "" {
		v, why, err := cycle.ParseCheck(chk)
		if err != nil {
			return err
		}
		o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
			return cycle.SetCheck(st, v, why, e.StageBy), nil
		})
		if err != nil {
			return err
		}
		e.apply(r, o)
	}
	if s != "" {
		ns := cycle.Normalize(s)
		if !cycle.Valid(ns) {
			return cycle.InvalidStage(ns)
		}
		cur, err := e.st.State(r.NoteDir)
		if err != nil {
			return err
		}
		cur = cycle.NormalizeState(cur)
		if !cycle.StepOK(cur.Stage, ns, cur.CheckNeeded()) { // unusual: warn and ask, never refuse
			e.warn(cycle.Unusual(r.ID, cur.Stage, ns))
			if !yes && !host.Ask("move anyway?", errw) {
				e.info(fmt.Sprintf("stage unchanged (%s)", cur.Stage))
				return nil
			}
		}
		f, err := e.facts(r.NoteDir)
		if err != nil {
			return err
		}
		o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
			return cycle.SetStage(st, r.ID, ns, e.StageBy, yes, f, at), nil
		})
		if err != nil {
			return err
		}
		e.apply(r, o)
	}
	st, err := e.st.State(r.NoteDir)
	if err != nil {
		return err
	}
	return e.stateOut(r, json, cycle.StageText(cycle.NormalizeState(st), r.ID))
}

func runReady(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var id, next, note, chk string
	var json bool
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--json":
			json = true
		case "--note":
			i++
			note = value(args, i)
		case "--check":
			i++
			chk = value(args, i)
		default:
			if id == "" {
				id = a
			} else {
				next = a
			}
		}
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	if next == "" {
		return e.usage("ready <id> <next stage> [--note text]")
	}
	n := cycle.Normalize(next)
	if !cycle.Valid(n) {
		return cycle.InvalidStage(n)
	}
	var v, why string
	if chk != "" {
		if v, why, err = cycle.ParseCheck(chk); err != nil {
			return err
		}
	}
	f, err := e.facts(r.NoteDir)
	if err != nil {
		return err
	}
	at := host.Now()
	var in string
	o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
		in = stageKey(st)
		return cycle.Ready(st, r.ID, n, note, v, why, f, at), nil
	})
	if err != nil {
		return err
	}
	// at worst the Stop hook reminds once more; the session is the agent's, whose own Stop hook sends the same id
	_ = store.ReadyRan(r.NoteDir, in, stageKey(o.State), host.Getenv("CLAUDE_CODE_SESSION_ID"))
	e.apply(r, o)
	return e.stateOut(r, json, o.Message)
}

func runApprove(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var id, chk string
	for i := 0; i < len(args); i++ {
		if args[i] == "--check" {
			i++
			chk = value(args, i)
		} else {
			id = args[i]
		}
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	var v, why string
	o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
		if st.Stage != model.StageBuild { // checked before --check, as the bash does
			return cycle.Outcome{}, cycle.ErrNotInBuild{ID: r.ID}
		}
		if chk != "" {
			var err error
			if v, why, err = cycle.ParseCheck(chk); err != nil {
				return cycle.Outcome{}, err
			}
		}
		return cycle.Approve(st, r.ID, v, why)
	}, "check_why")
	if err != nil {
		return err
	}
	e.apply(r, o)
	return e.stateOut(r, false, o.Message)
}
