package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

const relinkUsage = "relink <id> <ticket> [--rename] [--slug S] [--yes]"

func init() {
	register(Command{Name: "relink", Usage: relinkUsage,
		Summary: "link a task to a work item or issue; --rename gives it the standard name (worktrees, notes, transcripts move); dry run without --yes",
		Run:     runRelink})
	portedHere("relink")
}

var ghTicketRx = regexp.MustCompile(`^[^/]+/[^#]+#[0-9]+$`)

// claudeDirs are the Claude config folders whose projects/ hold the transcripts: TASK_CLAUDE_DIRS (space-separated),
// else ~/.claude and CLAUDE_CONFIG_DIR.
func claudeDirs() []string {
	if v := host.Getenv("TASK_CLAUDE_DIRS"); v != "" {
		return strings.Fields(v)
	}
	ds := []string{filepath.Join(host.Getenv("HOME"), ".claude")}
	if c := host.Getenv("CLAUDE_CONFIG_DIR"); c != "" && c != ds[0] {
		ds = append(ds, c)
	}
	return ds
}

// runRelink links an existing task to a ticket: front matter (ticket, title, upstream state; parent and epic for
// Azure) and both epics' lists; --rename moves it to the standard name. Branches are never renamed. It refuses while
// an agent of the task works; idle ones are stopped and resumed by id. Ported from cmd_relink (dotfiles task/relink.sh).
func runRelink(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var id, ticket, slug string
	rename, yes := false, false
	for k := 0; k < len(args); k++ {
		switch a := args[k]; {
		case a == "--rename":
			rename = true
		case a == "--yes":
			yes = true
		case a == "--slug" && k+1 < len(args):
			k++
			slug = args[k]
		case id == "":
			id = a
		case ticket == "":
			ticket = a
		default:
			return e.usage("%s", relinkUsage)
		}
	}
	if id == "" || ticket == "" {
		return e.usage("%s", relinkUsage)
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	id = r.ID
	var busy []string
	for _, b := range e.busyOnScreen(r, true, "") {
		if strings.HasPrefix(b, "agent: ") {
			busy = append(busy, strings.TrimPrefix(b, "agent: "))
		}
	}
	if len(busy) > 0 {
		return fmt.Errorf("%s: an agent is busy, nothing changed — %s", id, strings.Join(busy, ";"))
	}
	ctx := context.Background()
	issues, boards := lifeTrackers(e)
	var kind, title, state string
	switch {
	case tracker.IsWorkItem(ticket):
		kind = "azure"
		w, err := boards.WorkItem(ctx, ticket)
		if err != nil {
			return fmt.Errorf("work item %s not readable in Azure", ticket)
		}
		title, state = w.Title, w.State
	case ghTicketRx.MatchString(ticket):
		kind = "github"
		is, err := issues.Issue(ctx, ticket)
		if err != nil {
			return fmt.Errorf("issue %s not readable on GitHub", ticket)
		}
		title, state = is.Title, is.State
	default:
		return fmt.Errorf("ticket: an Azure work item number or owner/repo#n")
	}
	newID, newDir := id, r.Dir
	if rename {
		if slug == "" {
			slug = regexp.MustCompile(`^[0-9]+-`).ReplaceAllString(id, "")
		}
		if kind == "azure" {
			newID = ticket + "-" + slug
		} else {
			repo, n, _ := strings.Cut(ticket[strings.Index(ticket, "/")+1:], "#")
			newID = agent.Slugify(repo) + "-" + n + "-" + slug
		}
		newDir = filepath.Join(filepath.Dir(r.Dir), newID)
		if newID == id {
			rename = false
		} else if store.Exists(newDir) || store.IsLink(newDir) {
			return fmt.Errorf("%s already exists", newDir)
		}
	}
	roles := e.rolesOnScreen(r)
	v := lifeVCS(e)
	steps := []string{fmt.Sprintf("front matter: ticket %s, title %q, upstream state %s%s", ticket, title, or(state, "?"),
		map[bool]string{true: ", parent and epic from Azure"}[kind == "azure"])}
	oldEnc, newEnc := store.ClaudeProject(r.Dir), store.ClaudeProject(newDir)
	var trees []string
	if rename {
		steps = append(steps, fmt.Sprintf("on screen: close %s (%s; sessions kept)", id, or(strings.Join(roles, " "), "no agent running")))
		for _, n := range store.Repos(r.Dir) {
			p := filepath.Join(r.Dir, n)
			if store.IsLink(p) {
				continue
			}
			trees = append(trees, n)
			steps = append(steps, fmt.Sprintf("git worktree move %s → %s (branch %s unchanged)", p, filepath.Join(newDir, n), v.Branch(p)))
		}
		if r.Migrated() {
			steps = append(steps, fmt.Sprintf("move the rest of %s (CLAUDE.md, .claude/…) to %s; symlink %s → %s", r.Dir, newDir, id, newID),
				fmt.Sprintf("move the note's folder %s → %s (%s.md → %s.md, %s.log.md → %s.log.md)", r.NoteDir,
					filepath.Join(filepath.Dir(r.NoteDir), newID), id, newID, id, newID))
		} else {
			steps = append(steps, fmt.Sprintf("move the rest of %s (TASK.md, .task/, .claude/…) to %s; symlink %s → %s", r.Dir, newDir, id, newID))
		}
		for _, t := range store.Transcripts(claudeDirs(), oldEnc, store.Subdirs(r.Dir)) {
			steps = append(steps, fmt.Sprintf("transcripts: %s → %s (a symlink stays)", t, strings.Replace(t, oldEnc, newEnc, 1)))
		}
		steps = append(steps, "TASK.md heading and CLAUDE.md for "+newID)
		if len(roles) > 0 {
			steps = append(steps, fmt.Sprintf("resume by id in %s: %s", newDir, strings.Join(roles, " ")))
		}
	}
	steps = append(steps, "EPIC.md task lists refreshed")
	head := "relink"
	if !yes {
		head = "relink (dry run)"
	}
	fmt.Fprintf(e.out, "%s %s → %s\n", head, id, newID)
	for _, s := range steps {
		fmt.Fprintf(e.out, "  - %s\n", s)
	}
	if !yes {
		flag := ""
		if rename {
			flag = " --rename"
		}
		e.info(fmt.Sprintf("dry run: nothing changed (%s relink %s %s%s --yes)", e.Prog, id, ticket, flag))
		return nil
	}
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return err
	}
	oldEpic := memory.FrontMatter(text, "epic")
	if err := e.st.EditNote(r.Note, func(t string) string {
		t = memory.SetFrontMatter(memory.SetFrontMatter(t, "ticket", ticket), "title", quoted(title))
		if state != "" {
			t = memory.SetFrontMatter(t, "upstream_state", state)
		}
		return t
	}); err != nil {
		return err
	}
	nr := r
	if rename {
		e.closeOnScreen(e.placesOnScreen(r), "")
		if err := store.MkdirAll(newDir); err != nil { // git worktree move needs the parent folder
			return err
		}
		for _, n := range trees {
			p := filepath.Join(r.Dir, n)
			if err := v.MoveWorktree(v.MainOf(p), p, filepath.Join(newDir, n)); err != nil {
				return fmt.Errorf("git worktree move %s failed (moved so far: see %s): %w", p, newDir, err)
			}
		}
		if err := store.MoveRest(r.Dir, newDir); err != nil {
			return err
		}
		for _, t := range store.Transcripts(claudeDirs(), oldEnc, store.Subdirs(newDir)) {
			if err := store.MoveTranscript(t, strings.Replace(t, oldEnc, newEnc, 1)); err != nil {
				e.warn(err.Error())
			}
		}
		nr = store.Ref{ID: newID, Dir: newDir, NoteDir: newDir, Note: filepath.Join(newDir, filepath.Base(r.Note))}
		if r.Migrated() {
			n, err := e.st.RenameVaultNote(r.Note, id, newID)
			if err != nil {
				return err
			}
			nr.NoteDir, nr.Note = filepath.Dir(n), n
		}
		heading := regexp.MustCompile(`(?m)^# ` + regexp.QuoteMeta(id) + `$`)
		if err := e.st.EditNote(nr.Note, func(t string) string { return heading.ReplaceAllString(t, "# "+newID) }); err != nil {
			return err
		}
		e.logTask(nr, "relinked to "+ticket+", renamed from "+id)
	} else {
		e.logTask(nr, "linked to "+ticket)
	}
	if kind == "azure" {
		i := e.st.RootOf(nr.Note)
		if i < 0 {
			i = e.spaceAt(nr.Dir)
		}
		if _, err := e.azLinkTask(ctx, i, nr); err != nil {
			e.warn(newID + ": Azure epic link not refreshed")
		}
	}
	_ = e.writeTaskClaude(nr)
	if oldEpic != "" {
		e.refreshEpicBlock(oldEpic)
	}
	if t, err := store.ReadNote(nr.Note); err == nil {
		if ep := memory.FrontMatter(t, "epic"); ep != "" && ep != oldEpic {
			e.refreshEpicBlock(ep)
		}
	}
	for _, role := range roles {
		if err := e.roleOnScreen(nr, role, ""); err != nil {
			e.warn(fmt.Sprintf("could not resume the %s of %s (%s agent %s %s)", role, newID, e.Prog, newID, role))
		}
	}
	e.info(fmt.Sprintf("%s → %s linked to %s", id, newID, ticket))
	return nil
}
