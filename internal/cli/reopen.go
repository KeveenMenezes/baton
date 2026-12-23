package cli

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
)

// restore brings a closed task's worktrees back (was says it was closed), from the note's Repositories block, on their
// branches. closed: stays for the caller to delete once the task is open; a worktree that does not come back is an
// error, so the next open tries it again.
func (e *env) restore(r store.Ref) (was bool, err error) {
	text, err := store.ReadNote(r.Note)
	if err != nil || memory.FrontMatter(text, "closed") == "" {
		return false, nil // no note to read: Open says it better
	}
	i := e.st.RootOf(r.Note)
	if i < 0 {
		i = e.spaceAt(r.Dir)
	}
	there := map[string]bool{}
	for _, n := range store.Repos(r.Dir) {
		there[n] = true
	}
	var failed []string
	for _, b := range repoBranches(text) {
		if there[b[0]] {
			continue
		}
		repo, variant := e.repoOf(i, b[0])
		if err := e.addWorktree(i, r, worktree{Repo: repo, Variant: variant, Branch: b[1]}); err != nil {
			failed = append(failed, b[0]+": "+err.Error())
		}
	}
	if len(failed) > 0 {
		return true, fmt.Errorf("%s not reopened, worktree not recreated: %s (fix it, or drop its line from the note's Repositories, and open it again)",
			r.ID, strings.Join(failed, "; "))
	}
	return true, nil
}

var repoLineRx = regexp.MustCompile("^- `([^`]+)` — (\\S+)$")

// repoBranches is the note's Repositories block as {worktree, branch} pairs (an unknown branch, "?", is left out).
func repoBranches(text string) (out [][2]string) {
	_, block, _ := strings.Cut(text, memory.ReposStart)
	block, _, _ = strings.Cut(block, memory.ReposEnd)
	for _, l := range strings.Split(block, "\n") {
		if m := repoLineRx.FindStringSubmatch(l); m != nil && m[2] != "?" {
			out = append(out, [2]string{m[1], m[2]})
		}
	}
	return out
}

// repoOf splits a worktree's name in its repository and variant: the longest prefix that is a main clone of space i.
func (e *env) repoOf(i int, name string) (repo, variant string) {
	for repo = name; ; {
		if store.IsRepo(e.mainClone(i, repo)) {
			return repo, strings.TrimPrefix(name[len(repo):], "-")
		}
		cut := strings.LastIndex(repo, "-")
		if cut <= 0 {
			return name, ""
		}
		repo = repo[:cut]
	}
}

// startBuild puts a task that has no stage in build, by itself, once its implementer is on screen; a reopened one
// goes back to build even without an agent. A task made for a review (a reviewer, no stage) keeps having none.
func (e *env) startBuild(r store.Ref, reopened, agent bool) error {
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return err
	}
	if !reopened && (!agent || !memory.OpenTask(text) || memory.FrontMatter(text, "session_reviewer") != "") {
		return nil
	}
	f, err := e.facts(r.NoteDir)
	if err != nil {
		return err
	}
	moved := false
	o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
		if moved = reopened && cycle.Finished(st.Stage) || st.Stage == model.StageNone; !moved {
			return cycle.Outcome{State: st}, nil
		}
		return cycle.SetStage(st, r.ID, model.StageBuild, "baton", true, f, host.Now()), nil
	})
	if err != nil || !moved {
		return err
	}
	if reopened {
		o.Log = append([]string{"reopened"}, o.Log...)
	}
	if !agent {
		var effs []cycle.Effect
		for _, x := range o.Effects {
			if x[0] != "roles" {
				effs = append(effs, x)
			}
		}
		o.Effects = effs
	}
	store.ClearUndo(r.NoteDir)
	e.apply(r, o)
	return nil
}
