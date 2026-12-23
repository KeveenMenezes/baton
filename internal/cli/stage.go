package cli

import (
	"context"
	"io"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
)

// The cycle's moves: the user's (stage, approve) and the agents' (ready). Each writes the state under its lock, then
// the Log and the block under Next step, then runs the effects on screen (ADR 0005).
// Ported from cmd_stage, cmd_ready, cmd_approve (dotfiles task/cycle.sh).

const (
	stageUsage   = "stage <id|.> [stage] [--check yes|no[: why]] [--yes] [--json]"
	readyUsage   = "ready <id|.> <next> [--note text] [--check yes|no[: why]] [--json]"
	approveUsage = "approve <id|.> [--check yes|no[: why]]"
)

func init() {
	register(Command{Name: "stage", Usage: stageUsage,
		Summary: "show or set the stage (the user's confirmation; clears the proposal)", Run: runStage})
	register(Command{Name: "ready", Usage: readyUsage,
		Summary: "an agent says its part is done (the cycle moves by itself where it can)", Run: runReady})
	register(Command{Name: "approve", Usage: approveUsage,
		Summary: "gate 1: the user approves the plan and its check decision", Run: runApprove})
}

func runStage(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var chk string
	var json, yes bool
	hint := ""
	rest, err := e.parse(stageUsage, args, 2, opts{"--json": &json, "--yes": &yes, "--check": &chk})
	if err != nil {
		return err
	}
	id, s := value(rest, 0), value(rest, 1)
	r, err := e.task(id)
	if err != nil {
		return err
	}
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
		if !cycle.StepOK(cur.Stage, ns, cur.CheckNeeded()) { // unusual: said, never refused nor asked (act undo takes it back)
			e.warn(cycle.Unusual(r.ID, cur.Stage, ns))
		}
		if _, err := e.setStage(r, ns, yes); err != nil {
			return err
		}
		if !json && life.TTY() { // a person typed it; scripts get the stage alone
			hint = e.undoHint(r)
		} else {
			hint = e.exitNote
		}
	}
	st, err := e.st.State(r.NoteDir)
	if err != nil {
		return err
	}
	return e.stateOut(r, json, cycle.StageText(cycle.NormalizeState(st), r.ID, e.Prog)+hint)
}

func runReady(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var note, chk string
	var json bool
	rest, err := e.parse(readyUsage, args, 2, opts{"--json": &json, "--note": &note, "--check": &chk})
	if err != nil {
		return err
	}
	id, next := value(rest, 0), value(rest, 1)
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
	f.Role = e.callerRole(r)
	if f.Role == "" && n == model.StageCheck && host.Getenv("CLAUDE_CODE_SESSION_ID") != "" {
		// an agent nobody can name must not end the review: at worst one more review runs
		f.Role = model.RoleImplementer
	}
	f.ReviewWaits = store.Marked(r.NoteDir, reviewPending)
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

// callerRole is the role of the task whose agent runs this command: its Claude session is the note's session_<role>
// (or, where baton starts the panes itself, BATON_AGENT is its name);
// after a /clear, which changes the session, the agent's name on screen. "" when none says.
func (e *env) callerRole(r store.Ref) model.Role {
	text, _ := store.ReadNote(r.Note)
	session, name := host.Getenv("CLAUDE_CODE_SESSION_ID"), host.Getenv("BATON_AGENT")
	roles := []model.Role{model.RoleImplementer, model.RoleReviewer, model.RoleTester}
	for _, role := range roles {
		if session != "" && memory.FrontMatter(text, "session_"+string(role)) == session ||
			name != "" && agent.TaskName(r.ID, memory.FrontMatter(text, "ticket"), role) == name {
			return role
		}
	}
	pane := selfPane()
	if session == "" || pane == "" {
		return ""
	}
	ctx, m := context.Background(), e.muxOf(e.errw)
	if snap, err := m.Snapshot(ctx); err == nil {
		for _, a := range snap.Agents {
			for _, role := range roles {
				if a.PaneID == pane && a.Name == agent.TaskName(r.ID, memory.FrontMatter(text, "ticket"), role) {
					return role
				}
			}
		}
	}
	return ""
}

func runApprove(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var chk string
	rest, err := e.parse(approveUsage, args, 1, opts{"--check": &chk})
	if err != nil {
		return err
	}
	r, err := e.task(value(rest, 0))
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
