package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/config"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
)

// env is what a task command works with: the settings, the notes folder and the two streams.
type env struct {
	config.Env
	st        *store.Store
	out, errw io.Writer
	cwd       string
	autoClose bool   // a task finished upstream closes too (epic sync, the watch; not while new creates it)
	exitNote  string // what the close of a finished task did, for the closing message (desk.Exit)
}

func newEnv(out, errw io.Writer) (*env, error) {
	c, err := config.Load(host.Getenv) // a broken file stops every command: other roots would take the notes
	if err != nil {
		return nil, err
	}
	e := config.FromEnv(host.Getenv, c)
	cwd, err := host.Getwd()
	if err != nil {
		return nil, fmt.Errorf("working folder: %w", err)
	}
	return preferHere(&env{Env: e, st: store.New(e.Roots, e.Notes...), out: out, errw: errw, cwd: cwd}), nil
}

// preferHere makes the space of the working folder win an id two spaces share (each has its 0-loose).
func preferHere(e *env) *env {
	e.st.Prefer = e.spaceAt(e.cwd)
	return e
}

// exitCode ends a command with a code and no message (lint over the limit).
type exitCode int

func (c exitCode) Error() string { return fmt.Sprintf("exit %d", int(c)) }

func prog() string {
	if p := host.Getenv("BATON_PROG"); p != "" {
		return p
	}
	return "baton"
}

func (e *env) usage(format string, a ...any) error {
	return fmt.Errorf("usage: %s "+format, append([]any{e.Prog}, a...)...)
}

// info and warn are the bash task's stderr lines (lib.sh).
func (e *env) info(s string) { fmt.Fprintf(e.errw, "\033[38;2;41;184;219m▸\033[0m %s\n", s) }
func (e *env) warn(s string) { fmt.Fprintf(e.errw, "\033[38;2;255;192;102m!\033[0m %s\n", s) }

// task resolves a task argument ("." or "": the task of the working folder).
func (e *env) task(arg string) (store.Ref, error) {
	return e.st.Task(arg, e.cwd)
}

// dirOf is the folder of a task's cycle files (.task/), the task given as a path (the hooks pass one: a folder with
// .task/, or any folder of a task) or as an id / ".".
func (e *env) dirOf(arg string) (string, error) {
	if strings.Contains(arg, "/") {
		if !filepath.IsAbs(arg) {
			arg = filepath.Join(e.cwd, arg)
		}
		arg = filepath.Clean(arg)
		if store.HasState(arg) {
			return arg, nil
		}
		if r, err := e.st.Task(".", arg); err == nil {
			return r.NoteDir, nil
		}
		return arg, nil
	}
	r, err := e.task(arg)
	return r.NoteDir, err
}

func note(r store.Ref) string { return r.Note }

// logTask writes Log entries in the task's note, then refreshes the block under Next step.
// Ported from task_log (dotfiles task/cycle.sh).
func (e *env) logTask(r store.Ref, lines ...string) {
	for _, l := range lines {
		if err := e.st.Log(note(r), l, host.Now(), e.LogKeep); err != nil {
			e.warn("could not write the log of " + note(r) + ": " + err.Error())
		}
	}
	e.refresh(r)
}

// snapshot reads what the summary shows; an unreadable file counts as empty, as in cycle-summary.sh.
func (e *env) snapshot(dir string) cycle.Snapshot {
	s := cycle.Snapshot{Prog: e.Prog}
	s.State, _ = e.st.State(dir)
	s.Acc, _ = e.st.Acceptance(dir)
	s.Rev, _ = e.st.Review(dir)
	s.PR, _ = e.st.PRs(dir)
	return s
}

// refresh rewrites the generated block under the note's "## Next step" (only for a task with a cycle state).
// Ported from next_refresh (dotfiles task/cycle.sh).
func (e *env) refresh(r store.Ref) {
	if !store.HasState(r.NoteDir) {
		return
	}
	_ = e.st.Next(r.Note, e.snapshot(r.NoteDir).Block())
}

func (e *env) facts(dir string) (cycle.Facts, error) {
	acc, err := e.st.Acceptance(dir)
	if err != nil {
		return cycle.Facts{}, err
	}
	rev, err := e.st.Review(dir)
	if err != nil {
		return cycle.Facts{}, err
	}
	f := cycle.FactsOf(acc, rev)
	f.Prog = e.Prog
	return f, nil
}

// apply writes what a transition did besides its state: the Log, the effects (run on screen), the warnings and the
// messages on the way (the closing message is the caller's).
func (e *env) apply(r store.Ref, o cycle.Outcome) {
	e.logTask(r, o.Log...)
	e.effects(r, o.Effects)
	for _, w := range o.Warnings {
		e.warn(cycle.Label(r.ID) + ": " + w)
	}
	for _, i := range o.Infos {
		e.info(cycle.Label(r.ID) + ": " + i)
	}
}

// effects runs effs on screen. What could not run is appended to $BATON_EFFECTS when it is set (the tests record
// there, BATON_EFFECTS_ONLY=1); without it, each one left is a warning: nothing else would run it.
func (e *env) effects(r store.Ref, effs []cycle.Effect) {
	rest := e.runEffects(r, effs)
	if e.Effects == "" {
		for _, x := range rest {
			e.warn(cycle.Label(r.ID) + ": not run: " + strings.Join(x, " "))
		}
		return
	}
	if err := store.AppendEffects(e.Effects, r.ID, rest); err != nil {
		e.warn(err.Error())
	}
}

// update runs a transition under the state's lock. The state reaches fn in today's words; a transition that moved
// the stage writes the keys of a stage move even when zero (the bash filter sets them all), plus extra.
func (e *env) update(dir string, fn func(model.State) (cycle.Outcome, error), extra ...string) (cycle.Outcome, error) {
	var o cycle.Outcome
	var before string
	_, err := e.st.UpdateState(dir, func(st model.State) (model.State, []string, error) {
		st = cycle.NormalizeState(st)
		before = stageKey(st)
		var err error
		if o, err = fn(st); err != nil {
			return st, nil, err
		}
		force := extra
		if len(o.State.StageLog) > len(st.StageLog) {
			force = append(append([]string{}, extra...), store.StageKeys...)
		}
		return o.State, force, nil
	})
	if key := stageKey(o.State); err == nil && key != before {
		// the Stop hook tells by it whether the stage's agent rewrote Next step; without it, it reminds as before
		if text, err := store.ReadNote(store.NoteIn(dir)); err == nil {
			_ = store.StageStarted(dir, key, memory.FirstLine(text), true)
		}
	}
	return o, err
}

func stageKey(st model.State) string { return store.StageKey(string(st.Stage), st.Rounds) }

// stateOut is how stage, ready and approve end: the state as JSON, or the message.
func (e *env) stateOut(r store.Ref, json bool, msg string) error {
	if !json {
		e.info(cycle.Label(r.ID) + ": " + msg)
		return nil
	}
	s, err := e.st.StateJSON(r.NoteDir, r.ID)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(e.out, s)
	return err
}

// value is the argument after a flag ("" when it is the last one).
func value(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}
