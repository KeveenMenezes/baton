package cli

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/screen"
	"github.com/KeveenMenezes/baton/internal/store"
)

func init() {
	register(Command{Name: "__briefing", Usage: "__briefing <task> <stage|plan-approved|test>",
		Summary: "the message a role gets when its part starts (hidden: the goldens compare it)",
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
func (n taskNotes) ReviewWaits(on bool) bool {
	if !on {
		if err := store.Unmark(n.r.NoteDir, reviewPending); err != nil {
			n.e.warn(err.Error())
		}
		return false
	}
	first, err := store.Mark(n.r.NoteDir, reviewPending)
	if err != nil {
		n.e.warn(err.Error())
	}
	return first
}
func (n taskNotes) SetEnvBlocked(p []string) error {
	_, err := n.e.st.UpdateState(n.r.NoteDir, func(st model.State) (model.State, []string, error) {
		st.EnvBlocked = append([]string{}, p...)
		return st, []string{"env_blocked"}, nil
	})
	return err
}

func (n taskNotes) Heads() string {
	var hs []string
	for _, repo := range store.Repos(n.r.Dir) {
		if sha := store.HeadSHA(filepath.Join(n.r.Dir, repo)); sha != "" {
			hs = append(hs, repo+"@"+sha)
		}
	}
	return strings.Join(hs, " ")
}
func (n taskNotes) SetReviewing(heads string) error {
	_, err := n.e.st.UpdateState(n.r.NoteDir, func(st model.State) (model.State, []string, error) {
		st.Reviewing = heads
		return st, []string{"reviewing"}, nil
	})
	return err
}

// epicNotes is the epic's note as the controller's start reads and writes it (its session_controller): no Log, no
// cycle of its own.
type epicNotes struct {
	e    *env
	note string
}

func (n epicNotes) Field(key string) string {
	text, _ := store.ReadNote(n.note)
	return memory.FrontMatter(text, key)
}
func (n epicNotes) SetField(key, value string) error { return n.e.st.SetField(n.note, key, value) }
func (n epicNotes) DelField(key string) error        { return n.e.st.DelField(n.note, key) }
func (n epicNotes) Log(string)                       {}
func (n epicNotes) SessionExists(uuid string) bool {
	return store.SessionFile(n.e.ClaudeDirs, uuid) != ""
}
func (n epicNotes) Cycle() cycle.Snapshot        { return cycle.Snapshot{} }
func (n epicNotes) ReviewWaits(bool) bool        { return false }
func (n epicNotes) SetEnvBlocked([]string) error { return nil }
func (n epicNotes) Heads() string                { return "" }
func (n epicNotes) SetReviewing(string) error    { return nil }

// newSession is a random (version 4) UUID, lowercase: a role's new session id. Ported from new_uuid (dotfiles
// task/epic.sh).
func newSession() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// runEffects runs the effects on screen (ADR 0005) and returns what it could not run, which the caller appends to
// BATON_EFFECTS (every one with BATON_EFFECTS_ONLY=1). With mux none, a role's start command and briefing are printed on stderr.
func (e *env) runEffects(r store.Ref, effs []cycle.Effect) []cycle.Effect {
	if len(effs) == 0 || e.Screen.Record {
		return effs
	}
	s := e.screenOf()
	s.Preflight = func(ctx context.Context, _ screen.Task) []string { return e.preflight(ctx, r) }
	return s.Run(context.Background(), e.screenTask(r), effs)
}
