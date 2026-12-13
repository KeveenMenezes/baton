package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
)

const addRepoUsage = "add-repo <id> <repo> [--base B] [--variant V] [--branch B]"

func init() {
	register(Command{Name: "add-repo", Usage: addRepoUsage,
		Summary: "add a repository to a task: a worktree on the task's branch (or a link to where it is checked out)",
		Run:     runAddRepo})
	portedHere("add-repo")
}

// runAddRepo: ported from cmd_add_repo (dotfiles bin/task).
func runAddRepo(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var pos []string
	w := worktree{}
	for k := 0; k < len(args); k++ {
		a := args[k]
		switch a {
		case "--base", "--variant", "--branch":
			if k+1 >= len(args) {
				return fmt.Errorf("%s needs a value", a)
			}
			k++
			switch a {
			case "--base":
				w.Base = args[k]
			case "--variant":
				w.Variant = args[k]
			default:
				w.Branch = args[k]
			}
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("unknown option: %s", a)
			}
			pos = append(pos, a)
		}
	}
	if len(pos) != 2 {
		return e.usage("%s", addRepoUsage)
	}
	r, err := e.task(pos[0])
	if err != nil {
		return err
	}
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return err
	}
	w.Ticket, w.Slug = ticketSlug(r.ID, memory.FrontMatter(text, "ticket"))
	w.Repo = pos[1]
	i := e.st.RootOf(r.Note)
	if i < 0 {
		i = e.spaceAt(r.Dir)
	}
	if err := e.addWorktree(i, r, w); err != nil {
		return err
	}
	if err := e.refreshRepos(r); err != nil {
		return err
	}
	name := w.Repo
	if w.Variant != "" {
		name += "-" + w.Variant
	}
	e.info("repository added: " + filepath.Join(r.Dir, name))
	return nil
}

// ticketSlug splits a task id into the ticket its branch uses and the slug: owner/repo#n (id <repo>-<n>-<slug>)
// gives n; any other ticket is the id's prefix. Ported from cmd_add_repo (dotfiles bin/task).
func ticketSlug(id, ticket string) (string, string) {
	if k := strings.LastIndex(ticket, "#"); k >= 0 {
		ticket = ticket[k+1:]
		if k := strings.Index(id, "-"+ticket+"-"); k >= 0 {
			return ticket, id[k+len(ticket)+2:]
		}
		return ticket, id
	}
	return ticket, strings.TrimPrefix(id, ticket+"-")
}
