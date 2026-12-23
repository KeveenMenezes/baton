package cli

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/watch"
)

// The markers in a task's .task/ of what baton watch still has to do.
const (
	reviewPending = "review-pending" // a fresh review waits for the running reviewer to stop
	closePending  = "close-pending"  // the task finished by a rule (merge, upstream) and could not close yet
)

// settle moves every task that waits on nobody (ADR 0015): a merged ship is done and closes, a tester the preflight
// held back starts once it passes, a fresh review starts once the reviewer stopped. What still waits on the user
// comes back as a notice.
func (e *env) settle(ctx context.Context) []watch.Notice {
	var out []watch.Notice
	for _, r := range e.st.Tasks() {
		if ctx.Err() != nil {
			return out
		}
		st, err := e.st.State(r.NoteDir)
		if err != nil {
			continue
		}
		st = cycle.NormalizeState(st)
		text, err := store.ReadNote(r.Note)
		if err != nil {
			continue
		}
		switch {
		case memory.OpenTask(text) && st.Stage == model.StageShip && e.mergedAll(r, st):
			out = e.settleMerged(r, out)
		case memory.OpenTask(text) && st.Stage == model.StageCheck && st.CheckPhase == model.PhaseTest && len(st.EnvBlocked) > 0:
			out = e.settleTester(r, out)
		case memory.OpenTask(text) && st.Stage == model.StageCheck && st.CheckPhase == model.PhaseReview && store.Marked(r.NoteDir, reviewPending):
			e.apply(r, cycle.Outcome{Effects: []cycle.Effect{{"roles", string(model.StageCheck), string(model.StageCheck)}}})
			if store.Marked(r.NoteDir, reviewPending) && !e.reviewerWorks(r) {
				out = append(out, watch.Notice{Key: "review " + r.ID, Title: board.WSLabel(r.ID) + " review waits: the reviewer could not start",
					Body: "it is tried again on every tick"})
			}
		case store.Marked(r.NoteDir, closePending):
			if memory.OpenTask(text) { // reopened meanwhile
				_ = store.Unmark(r.NoteDir, closePending)
				continue
			}
			out = append(out, e.closeNotice(r, e.closeFinished(r, false)))
		}
	}
	return out
}

// reviewerWorks reports whether the pending review waits for a reviewer still at work, which is no news.
func (e *env) reviewerWorks(r store.Ref) bool {
	busy, err := e.busyOnScreen(r, true, "")
	return err == nil && slices.ContainsFunc(busy, func(b string) bool { return strings.Contains(b, string(model.RoleReviewer)) })
}

// mergedPRs reports whether the last sync saw every pull request of this round merged.
func (e *env) mergedPRs(dir string, st model.State) bool {
	prs, err := e.st.PRs(dir)
	return err == nil && cycle.Merged(st, prs.PRs)
}

// mergedAll reports whether nothing of the task is left to merge: this round's pull requests are merged with
// every commit of their worktrees, and every repository without one is already in its default branch.
func (e *env) mergedAll(r store.Ref, st model.State) bool {
	if !e.mergedPRs(r.NoteDir, st) {
		return false
	}
	head := map[string]string{} // repository → its merged pull request's last commit
	prs, _ := e.st.PRs(r.NoteDir)
	for _, p := range prs.PRs {
		head[p.Repo] = p.Head
	}
	v := lifeVCS(e)
	for _, n := range store.Repos(r.Dir) {
		if p := filepath.Join(r.Dir, n); !store.IsLink(p) && !v.Merged(p, head[n]) {
			return false
		}
	}
	return true
}

func (e *env) settleMerged(r store.Ref, out []watch.Notice) []watch.Notice {
	f, err := e.facts(r.NoteDir)
	if err != nil {
		return out
	}
	moved := false
	o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
		if moved = st.Stage == model.StageShip; !moved { // the user was faster
			return cycle.Outcome{State: st}, nil
		}
		return cycle.SetStage(st, r.ID, model.StageDone, "baton", true, f, host.Now()), nil
	})
	if err != nil || !moved {
		return out
	}
	// the close is made here, not by the exit effect, to know what kept the task open
	effs := o.Effects[:0:0]
	for _, x := range o.Effects {
		if x[0] != "exit" {
			effs = append(effs, x)
		}
	}
	o.Effects = effs
	o.Log = append(o.Log, "done: every pull request is merged")
	e.apply(r, o)
	return append(out, e.closeNotice(r, e.closeFinished(r, false)))
}

// closeNotice tells how the close of a finished task went; one that could not close is tried again on every tick.
func (e *env) closeNotice(r store.Ref, why string) watch.Notice {
	label := board.WSLabel(r.ID)
	if why == "" {
		return watch.Notice{Title: label + " done", Body: "merged or finished upstream, and closed (the branches stay)"}
	}
	if _, err := store.Mark(r.NoteDir, closePending); err != nil {
		e.warn(err.Error())
	}
	return watch.Notice{Key: "close " + r.ID, Title: label + " done but not closed", Body: why}
}

func (e *env) settleTester(r store.Ref, out []watch.Notice) []watch.Notice {
	e.apply(r, cycle.Outcome{Effects: []cycle.Effect{{"start-tester"}}}) // the preflight first
	st, err := e.st.State(r.NoteDir)
	if err != nil || len(st.EnvBlocked) == 0 {
		return out
	}
	return append(out, watch.Notice{Key: "tester " + r.ID,
		Title: board.WSLabel(r.ID) + " tester waits: " + strings.Join(st.EnvBlocked, "; "),
		Body:  "it starts by itself when this is fixed"})
}
