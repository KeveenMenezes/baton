package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker/github"
)

// issue-new is the form behind N in gh-dash (Issues / Boards): a new issue assigned to the user, or a work item,
// then its task, opened; the screens never need a number typed or copied. The bash picked with fzf; this asks for
// a number on the terminal. Ported from cmd_issue_new, issue_new_github and issue_new_azure (dotfiles bin/task).

const issueNewUsage = "issue-new [--github|--azure] [--no-open]"

// ghRepoOf is owner/repo of a folder's GitHub origin; tests swap it.
var ghRepoOf = github.RepoOf

func init() {
	register(Command{Name: "issue-new", Usage: issueNewUsage,
		Summary: "a new GitHub issue (assigned to you) or Azure work item, then its task",
		Run:     runIssueNew})
	portedHere("issue-new")
}

func runIssueNew(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	azure, noOpen := false, false
	for _, a := range args {
		switch a {
		case "--azure":
			azure = true
		case "--github":
			azure = false
		case "--no-open":
			noOpen = true
		default:
			return e.usage("%s", issueNewUsage)
		}
	}
	ctx := context.Background()
	if azure {
		return e.issueNewAzure(ctx, noOpen)
	}
	return e.issueNewGitHub(ctx, noOpen)
}

// choose picks one of options in fzf, else from a numbered list (ok false: nothing picked).
func (e *env) choose(prompt string, options []string) (int, bool) {
	if life.Pick != nil {
		if line, ran := life.Pick(prompt, options); ran {
			for k, o := range options {
				if o == line {
					return k, true
				}
			}
			return 0, false
		}
	}
	for k, o := range options {
		fmt.Fprintf(e.errw, "%3d  %s\n", k+1, o)
	}
	a, ok := life.Line(prompt+" (number): ", e.errw)
	k, err := strconv.Atoi(strings.TrimSpace(a))
	if !ok || err != nil || k < 1 || k > len(options) {
		return 0, false
	}
	return k - 1, true
}

// formLine is one field of the form (ok false: the user left, Ctrl-D). Ported from form_read.
func (e *env) formLine(prompt string) (string, bool) {
	v, ok := life.Line(prompt+": ", e.errw)
	return strings.TrimSpace(v), ok
}

// isWorkOwner says whether a GitHub owner is a work org. Ported from gh_space_of_owner.
func (e *env) isWorkOwner(repo string) bool {
	owner, _, _ := strings.Cut(repo, "/")
	for _, o := range e.Tracker.WorkGHOrgs {
		if o == owner {
			return true
		}
	}
	return false
}

// personalGHRepos are owner/repo of the clones (every space) whose owner is not a work org, once each.
// Ported from gh_personal_repos (dotfiles bin/task).
func (e *env) personalGHRepos(ctx context.Context) []string {
	seen, out := map[string]bool{}, []string{}
	for _, root := range e.Life.Repos {
		for _, n := range store.Repos(root) {
			r := ghRepoOf(ctx, filepath.Join(root, n))
			if r != "" && !e.isWorkOwner(r) && !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}

func (e *env) issueNewGitHub(ctx context.Context, noOpen bool) error {
	repo := ghRepoOf(ctx, e.cwd)
	if repo == "" || e.isWorkOwner(repo) {
		all := e.personalGHRepos(ctx)
		if len(all) == 0 {
			return errors.New("no personal GitHub repository cloned")
		}
		k, ok := e.choose("new issue in", all)
		if !ok {
			return errors.New("no repository chosen")
		}
		repo = all[k]
	}
	fmt.Fprintf(e.errw, "\033[1mnew issue in %s\033[0m (assigned to you; then its task)\n", repo)
	title, ok := e.formLine("title")
	if !ok {
		return errors.New("nothing created")
	}
	if title == "" {
		return errors.New("empty title")
	}
	body, ok := e.formLine("description (optional)")
	if !ok {
		return errors.New("nothing created")
	}
	epic := ""
	if p := e.spaceIndex("personal"); p >= 0 {
		var ids, labels []string
		for _, f := range e.st.Epics() {
			text, _ := store.ReadNote(f)
			id := filepath.Base(filepath.Dir(f))
			if memory.FrontMatter(text, "source") != "github" || memory.FrontMatter(text, "status") == "closed" {
				continue
			}
			ids, labels = append(ids, id), append(labels, e.epicLabel(id))
		}
		if len(ids) > 0 { // "(no epic)" first, as the bash picker
			if k, ok := e.choose("epic", append([]string{"(no epic)"}, labels...)); ok && k > 0 {
				epic = ids[k-1]
			}
		}
	}
	issues, _ := lifeTrackers(e)
	n, err := issues.NewIssue(ctx, repo, title, body)
	if err != nil {
		return err
	}
	e.info(fmt.Sprintf("issue created: %s#%d", repo, n))
	return e.newFromIssue(ctx, ref{"issue", repo, strconv.Itoa(n)},
		newOpts{Epic: epic, NoOpen: noOpen, pos: []string{fmt.Sprintf("%s#%d", repo, n)}})
}

var digits = regexp.MustCompile(`^[0-9]+$`)

func (e *env) issueNewAzure(ctx context.Context, noOpen bool) error {
	w := e.spaceIndex("work")
	if w < 0 {
		return errors.New("no work space (config.toml [[space]])")
	}
	types := []string{"User Story", "Bug", "Task"}
	k, ok := e.choose("new work item", types)
	if !ok {
		return errors.New("nothing chosen")
	}
	title, ok := e.formLine("title")
	if !ok {
		return errors.New("nothing created")
	}
	if title == "" {
		return errors.New("empty title")
	}
	desc, ok1 := e.formLine("description (optional)")
	parent, ok2 := e.formLine("parent id (optional)")
	if !ok1 || !ok2 {
		return errors.New("nothing created")
	}
	if parent != "" && !digits.MatchString(parent) {
		return fmt.Errorf("not a work item id: %s", parent)
	}
	repos, err := e.cwdOrPickRepos(w, "repositories")
	if err != nil {
		return err
	}
	_, boards := lifeTrackers(e)
	id, err := boards.Create(ctx, types[k], title, desc, parent)
	if err != nil || !digits.MatchString(id) {
		return errors.New("could not create the work item")
	}
	e.info(fmt.Sprintf("work item created: AB#%s (%s)", id, types[k]))
	_, err = e.newTask(ctx, newOpts{Ticket: id, Slug: cut(agent.Slugify(title), 40), Title: title, Repos: repos, NoOpen: noOpen, Space: "work"})
	return err
}
