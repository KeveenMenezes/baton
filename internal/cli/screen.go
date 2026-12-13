package cli

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"

	"github.com/KeveenMenezes/baton/internal/agent/claude"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/screen"
	"github.com/KeveenMenezes/baton/internal/store"
)

func init() {
	register(Command{Name: "__briefing", Usage: "__briefing <task> <stage|plan-approved|test>",
		Summary: "the message a role gets when its part starts (hidden: compared with the bash)",
		Run: func(args []string, out, errw io.Writer) error {
			if len(args) != 2 {
				return fmt.Errorf("usage: baton __briefing <task> <stage|plan-approved|test>")
			}
			e, err := newEnv(out, errw)
			if err != nil {
				return err
			}
			r, err := e.task(args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(out, cycle.Briefing(r.ID, args[1], e.snapshot(r.NoteDir), e.Screen.Brief[string(cycle.BriefedRole(args[1]))]))
			return err
		}})
}

// taskNotes is what the screen effects read and write of one task, through the store.
type taskNotes struct {
	e *env
	r store.Ref
}

func (n taskNotes) Field(key string) string {
	text, _ := store.ReadNote(note(n.r))
	return memory.FrontMatter(text, key)
}
func (n taskNotes) SetField(key, value string) error { return n.e.st.SetField(note(n.r), key, value) }
func (n taskNotes) DelField(key string) error        { return n.e.st.DelField(note(n.r), key) }
func (n taskNotes) Log(line string)                  { n.e.logTask(n.r, line) }
func (n taskNotes) SessionExists(uuid string) bool {
	return store.SessionFile(n.e.ClaudeDirs, uuid) != ""
}
func (n taskNotes) Cycle() cycle.Snapshot { return n.e.snapshot(n.r.NoteDir) }
func (n taskNotes) SetEnvBlocked(p []string) error {
	_, err := n.e.st.UpdateState(n.r.NoteDir, func(st model.State) (model.State, []string, error) {
		st.EnvBlocked = append([]string{}, p...)
		return st, []string{"env_blocked"}, nil
	})
	return err
}

// newSession is a random (version 4) UUID, lowercase: a role's new session id. Ported from new_uuid (dotfiles
// task/epic.sh).
func newSession() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// runEffects runs on screen the effects baton can run (ADR 0005) and returns the rest for the bash. Everything
// goes back with TASK_BATON_EFFECTS=bash or BATON_MUX=none (no screen to run them on).
func (e *env) runEffects(r store.Ref, effs []cycle.Effect) []cycle.Effect {
	if len(effs) == 0 || e.Screen.Bash || (e.Mux == "none" && host.Mux == nil) {
		return effs
	}
	s := &screen.Service{
		Mux: e.muxOf(), Runtime: claude.Runtime{}, Env: e.Screen, Roles: !e.CycleOff,
		Warn: e.warn, NewID: newSession, Prog: e.Prog,
		Preflight: func(ctx context.Context, _ screen.Task) []string { return e.preflight(ctx, r) },
	}
	return s.Run(context.Background(), screen.Task{ID: r.ID, Dir: r.Dir, NoteDir: r.NoteDir, Notes: taskNotes{e, r}}, effs)
}
