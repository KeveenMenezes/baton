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
	"github.com/KeveenMenezes/baton/internal/tracker"
)

const newUsage = "new <ticket|-> <slug> --repo R [--repo R2] [--base B] [--variant V] [--title T] [--epic E|gh:<ref>] " +
	"[--personal|--work] [--no-open] | new <owner/repo#n|AB#id|PR url> [--repo R…] [--epic E] [--review] | new"

func init() {
	register(Command{Name: "new", Usage: newUsage,
		Summary: "a new task: its folder, note and worktrees (from a ticket, an issue, a work item or a PR; no argument: a wizard)",
		Run:     runNew})
	// the bash names, kept for the scripts and key bindings that call them
	register(Command{Name: "__new-wizard", Usage: "new-wizard", Run: func(_ []string, out, errw io.Writer) error {
		return runNew(nil, out, errw)
	}})
	register(Command{Name: "__new-from-issue", Usage: "new-from-issue <owner/repo> <n> [--epic E] [--repo R…] [--no-open]",
		Run: func(args []string, out, errw io.Writer) error {
			return runRefPair(args, out, errw, "new-from-issue", "#")
		}})
	register(Command{Name: "__new-from-item", Usage: "new-from-item <id> [--repo R…] [--no-open]",
		Run: func(args []string, out, errw io.Writer) error {
			if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
				args = append([]string{"AB#" + args[0]}, args[1:]...)
			}
			return runNew(args, out, errw)
		}})
	register(Command{Name: "__review", Usage: "review <owner/repo> <pr> [--review]",
		Run: func(args []string, out, errw io.Writer) error { return runRefPair(args, out, errw, "review", "/pull/") }})
}

// runRefPair runs an old two-argument form (owner/repo n) as new with one reference.
func runRefPair(args []string, out, errw io.Writer, name, sep string) error {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return fmt.Errorf("usage: %s %s <owner/repo> <n>", prog(), name)
	}
	ref := args[0] + "#" + args[1]
	if sep != "#" {
		ref = "https://github.com/" + args[0] + sep + args[1]
	}
	return runNew(append([]string{ref}, args[2:]...), out, errw)
}

// newOpts is task new's command line. Ported from cmd_new (dotfiles bin/task).
type newOpts struct {
	Ticket, Slug, Base, Variant, Title, Epic, Space string
	Repos                                           []string
	NoOpen, Linked, Review                          bool
	pos                                             []string
}

func parseNew(args []string) (newOpts, error) {
	var o newOpts
	val := func(i int) (string, error) {
		if i+1 >= len(args) {
			return "", fmt.Errorf("%s needs a value", args[i])
		}
		return args[i+1], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		var p *string
		switch a {
		case "--repo", "--base", "--variant", "--title", "--epic":
			v, err := val(i)
			if err != nil {
				return o, err
			}
			i++
			switch a {
			case "--repo":
				o.Repos = append(o.Repos, v)
				continue
			case "--base":
				p = &o.Base
			case "--variant":
				p = &o.Variant
			case "--title":
				p = &o.Title
			case "--epic":
				p = &o.Epic
			}
			*p = v
		case "--personal", "--work":
			o.Space = a[2:]
		case "--no-open":
			o.NoOpen = true
		case "--sub-issue-linked":
			o.Linked = true
		case "--review":
			o.Review = true
		default:
			if strings.HasPrefix(a, "--") {
				return o, fmt.Errorf("unknown option: %s", a)
			}
			if len(o.pos) == 2 {
				return o, fmt.Errorf("extra argument: %s", a)
			}
			o.pos = append(o.pos, a)
		}
	}
	return o, nil
}

// ref is a reference task new starts from: a GitHub issue, an Azure work item or a pull request.
type ref struct {
	Kind string // issue | item | pr
	Repo string // owner/repo (issue, pr)
	N    string // the number
}

var (
	issueRx = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([0-9]+)$`)
	itemRx  = regexp.MustCompile(`^(?i:AB)#([0-9]+)$`)
	prRx    = regexp.MustCompile(`^https?://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/pull/([0-9]+)(?:[/?#].*)?$`)
)

// parseRef says which reference s is (ok false: none, a ticket).
func parseRef(s string) (ref, bool) {
	if m := issueRx.FindStringSubmatch(s); m != nil {
		return ref{"issue", m[1], m[2]}, true
	}
	if m := itemRx.FindStringSubmatch(s); m != nil {
		return ref{"item", "", m[1]}, true
	}
	if m := prRx.FindStringSubmatch(s); m != nil {
		return ref{"pr", m[1], m[2]}, true
	}
	return ref{}, false
}

func runNew(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	o, err := parseNew(args)
	if err != nil {
		return fmt.Errorf("%w (usage: %s %s)", err, e.Prog, newUsage)
	}
	ctx := context.Background()
	switch len(o.pos) {
	case 0:
		return e.wizard(ctx, o)
	case 1:
		if rf, ok := parseRef(o.pos[0]); ok {
			switch rf.Kind {
			case "issue":
				return e.newFromIssue(ctx, rf, o)
			case "item":
				return e.newFromItem(ctx, rf, o)
			}
			return e.review(ctx, rf, o)
		}
		return e.usage("%s", newUsage)
	}
	o.Ticket, o.Slug = o.pos[0], o.pos[1]
	_, err = e.newTask(ctx, o)
	return err
}

// newTask makes a task: its note, worktrees and epic, the tracker started in the background, the task opened.
// Ported from cmd_new (dotfiles bin/task).
func (e *env) newTask(ctx context.Context, o newOpts) (store.Ref, error) {
	ticket := o.Ticket
	if ticket == "-" {
		ticket = ""
	}
	title := o.Title
	if title == "" {
		title = o.Slug
	}
	slug := agent.Slugify(o.Slug)
	if slug == "" {
		return store.Ref{}, e.usage("new <ticket|-> <slug> --repo R [--repo R2] [--epic E]")
	}
	i, epic := e.spaceAt(e.cwd), ""
	switch {
	case strings.HasPrefix(o.Epic, "gh:"):
		if i = e.spaceIndex("personal"); i < 0 {
			return store.Ref{}, errors.New("no personal space for a GitHub epic")
		}
		if epic = e.epicByRef(i, o.Epic[3:]); epic == "" {
			return store.Ref{}, fmt.Errorf("no epic with ref %s (%s epic list)", o.Epic[3:], e.Prog)
		}
	case o.Epic != "":
		// the epic of the space asked for (--personal/--work), else of the folder's space (the store's Prefer), else
		// of any: two spaces may share an epic's id (each has its 0-loose)
		var ok bool
		if o.Space != "" {
			if i = e.spaceIndex(o.Space); i < 0 {
				return store.Ref{}, fmt.Errorf("no %s space (config.toml [[space]])", o.Space)
			}
			if epic, ok = e.st.EpicIn(i, o.Epic); !ok {
				return store.Ref{}, fmt.Errorf("epic %s is not in the %s space (%s epic list)", o.Epic, o.Space, e.Prog)
			}
		} else if i, epic, ok = e.st.Epic(o.Epic); !ok {
			return store.Ref{}, fmt.Errorf("epic not found: %s (%s epic list)", o.Epic, e.Prog)
		}
	case o.Space != "":
		if i = e.spaceIndex(o.Space); i < 0 {
			return store.Ref{}, fmt.Errorf("no %s space (config.toml [[space]])", o.Space)
		}
	}
	space := e.space(i)
	wtTicket, id := ticket, ""
	etext, _ := store.ReadNote(e.epicNoteIn(i, epic)) // the epic of the chosen space
	switch {
	case space == "personal" && epic != "" && memory.FrontMatter(etext, "source") == "github":
		// a personal task is a sub-issue of the epic's issue (created when the ticket has no number)
		issues, _ := lifeTrackers(e)
		eref := memory.FrontMatter(etext, "ref")
		erepo := eref[:max(strings.LastIndex(eref, "#"), 0)]
		n, crepo := ticket[strings.LastIndex(ticket, "#")+1:], erepo
		if tracker.IsGitHub(ticket) {
			crepo = ticket[:strings.LastIndex(ticket, "#")]
		}
		if n == "" {
			k, err := issues.CreateIssue(ctx, erepo, title, "Tracked with `"+e.Prog+"`.")
			if err != nil {
				return store.Ref{}, fmt.Errorf("could not create the issue in %s: %w", erepo, err)
			}
			n = strconv.Itoa(k)
			e.info("issue created: " + erepo + "#" + n)
		}
		if !o.Linked {
			if err := issues.AddSubIssue(ctx, eref, crepo+"#"+n); err != nil {
				e.warn(fmt.Sprintf("could not link %s#%s as a sub-issue of %s (already linked?)", crepo, n, eref))
			}
		}
		ticket, wtTicket = crepo+"#"+n, n
		id = crepo[strings.Index(crepo, "/")+1:] + "-" + n + "-" + slug
	case tracker.IsGitHub(ticket): // a GitHub issue outside a GitHub epic (any space): <repo>-<n>-<slug>
		k := strings.LastIndex(ticket, "#")
		wtTicket = ticket[k+1:]
		id = ticket[strings.Index(ticket, "/")+1:k] + "-" + wtTicket + "-" + slug
	case ticket != "":
		id = ticket + "-" + slug
	default:
		id = slug
	}
	r, err := e.writeTaskFiles(i, id, ticket, title, epic)
	if err != nil {
		return r, err
	}
	for _, repo := range o.Repos {
		if err := e.addWorktree(i, r, worktree{Ticket: wtTicket, Slug: slug, Repo: repo, Base: o.Base, Variant: o.Variant}); err != nil {
			return r, err
		}
	}
	if err := e.refreshRepos(r); err != nil {
		return r, err
	}
	if epic == "" && space == "work" && tracker.IsWorkItem(ticket) {
		epic, _ = e.azLinkTask(ctx, i, r)
	}
	if epic == "" {
		if epic, err = e.looseEpic(i); err != nil {
			return r, err
		}
		if err := e.setEpic(r, epic); err != nil {
			return r, err
		}
	}
	if err := e.writeTaskClaude(r); err != nil {
		return r, err
	}
	e.refreshEpicBlock(i, epic)
	e.info(fmt.Sprintf("task ready: %s (epic %s)", r.Dir, epic))
	e.trackerStartBg(r, ticket, space)
	if !o.NoOpen {
		e.open(r, openOpts{Agent: true, Focus: true})
	}
	return r, nil
}

// trackerStartBg assigns the issue / work item to me and marks it started, from a detached run of this binary
// (the task opens meanwhile); TASK_TRACKER=0 turns it off. Ported from tracker_start_bg (dotfiles bin/task).
func (e *env) trackerStartBg(r store.Ref, ticket, space string) {
	tracked := tracker.IsGitHub(ticket) || (space == "work" && tracker.IsWorkItem(ticket))
	if !e.Life.Tracking || !tracked {
		return
	}
	if err := life.Spawn(filepath.Join(stateHome(e), "task", "tracker.log"), "tracker", "start", r.ID); err != nil {
		e.warn("tracker: " + err.Error())
	}
}

// open puts the task on screen; with no screen, it says what to run.
func (e *env) open(r store.Ref, o openOpts) {
	if err := e.openOnScreen(r, o); err != nil {
		if !errors.Is(err, errNotOnScreen) {
			e.warn(err.Error())
		}
		e.info(fmt.Sprintf("open it with: %s open %s", e.Prog, r.ID))
	}
}

// newFromIssue is the task of a GitHub issue, opened when it exists already. The space comes from the repository,
// not from the folder this runs in. Ported from cmd_new_from_issue (dotfiles bin/task).
func (e *env) newFromIssue(ctx context.Context, rf ref, o newOpts) error {
	i := e.spaceOfRepo(rf.Repo)
	ticket, rname := rf.Repo+"#"+rf.N, rf.Repo[strings.Index(rf.Repo, "/")+1:]
	r, ok := e.taskByTicket(i, ticket, "")
	if !ok {
		r, ok = e.taskByTicket(i, rf.N, rname)
	}
	if ok {
		e.info(fmt.Sprintf("the task of %s already exists: %s", ticket, r.ID))
		e.open(r, openOpts{Agent: true, Focus: true})
		return nil
	}
	issues, _ := lifeTrackers(e)
	is, err := issues.Issue(ctx, ticket)
	if err != nil {
		return fmt.Errorf("could not read issue %s: %w", ticket, err)
	}
	if is.Title == "" {
		return fmt.Errorf("issue not found: %s", ticket)
	}
	if o.Epic == "" && is.Parent != "" { // a sub-issue of a known GitHub epic: that epic
		if p := e.epicByRef(i, is.Parent); p != "" {
			o.Epic, o.Linked = p, true
		}
	}
	if len(o.Repos) == 0 {
		if store.IsRepo(e.mainClone(i, rname)) {
			o.Repos = []string{rname}
		} else if o.Repos, err = e.pickRepos(i, "repositories for "+ticket); err != nil {
			return err
		}
	}
	o.Ticket, o.Slug, o.Title, o.Space = ticket, cut(agent.Slugify(is.Title), 40), is.Title, e.space(i)
	_, err = e.newTask(ctx, o)
	return err
}

// newFromItem is the task of an Azure work item, opened when it exists already.
// Ported from cmd_new_from_item (dotfiles bin/task).
func (e *env) newFromItem(ctx context.Context, rf ref, o newOpts) error {
	i := e.spaceIndex("work")
	if i < 0 {
		return errors.New("no work space for a work item (config.toml [[space]])")
	}
	if r, ok := e.taskByPrefix(i, rf.N+"-"); ok {
		e.info(fmt.Sprintf("the task of AB#%s already exists: %s", rf.N, r.ID))
		e.open(r, openOpts{Agent: true, Focus: true})
		return nil
	}
	_, boards := lifeTrackers(e)
	w, err := boards.WorkItem(ctx, rf.N)
	if err != nil || w.Title == "" {
		return fmt.Errorf("work item not found: %s", rf.N)
	}
	if len(o.Repos) == 0 {
		if o.Repos, err = e.cwdOrPickRepos(i, "repositories for AB#"+rf.N); err != nil {
			return err
		}
	}
	o.Ticket, o.Slug, o.Title, o.Space = rf.N, cut(agent.Slugify(w.Title), 40), w.Title, "work"
	_, err = e.newTask(ctx, o)
	return err
}

// ticketRx is ticket_of (dotfiles task/lib.sh): the first number of 3 to 5 digits between separators of a branch.
var ticketRx = regexp.MustCompile(`(?:^|[/_-])([0-9]{3,5})(?:[/_-]|$)`)

// ticketOf is the ticket in a branch name ("" when none). Ported from ticket_of (dotfiles task/lib.sh).
func ticketOf(branch string) string {
	if m := ticketRx.FindStringSubmatch(branch); m != nil {
		return m[1]
	}
	return ""
}

// reviewSlug is the slug of a task made for a PR: the branch without its prefix and ticket, cut to 30.
func reviewSlug(branch, ticket string) string {
	s := branch
	if k := strings.Index(s, "/"); k >= 0 {
		s = s[k+1:]
	}
	if ticket != "" && strings.HasPrefix(s, ticket) {
		s = strings.TrimLeft(s[len(ticket):], "/_-")
		if len(s) > 0 && strings.ContainsAny(s[:1], "/_-") {
			s = s[1:]
		}
	}
	return cut(agent.Slugify(s), 30)
}

// review is the task of a pull request (the one with its branch, else the ticket's, else a new one) with the PR's
// branch checked out; --review opens it with the reviewer on the PR. Ported from cmd_review (dotfiles bin/task).
func (e *env) review(ctx context.Context, rf ref, o newOpts) error {
	issues, _ := lifeTrackers(e)
	n, _ := strconv.Atoi(rf.N)
	pr, err := issues.PR(ctx, rf.Repo, n)
	if err != nil {
		return fmt.Errorf("could not read PR %s#%s: %w", rf.Repo, rf.N, err)
	}
	rname := rf.Repo[strings.Index(rf.Repo, "/")+1:]
	i := e.spaceAt(e.cwd)
	if w, p := e.spaceIndex("work"), e.spaceIndex("personal"); p >= 0 && !store.IsRepo(e.mainClone(max(w, 0), rname)) &&
		store.IsRepo(e.mainClone(p, rname)) {
		i = p
	} else if w >= 0 && store.IsRepo(e.mainClone(w, rname)) {
		i = w
	}
	ticket := ticketOf(pr.Head)
	r, ok := e.taskByBranch(i, pr.Head)
	if !ok && ticket != "" {
		r, ok = e.taskByPrefix(i, ticket+"-")
	}
	if !ok {
		id := reviewSlug(pr.Head, ticket)
		if ticket != "" {
			id = ticket + "-" + id
		}
		if r, err = e.writeTaskFiles(i, id, ticket, pr.Title, ""); err != nil {
			return err
		}
		e.epicSync(ctx, []store.Ref{r}, host.Getenv("TASK_NO_AUTOPARK") != "1")
		e.info("new task: " + r.ID)
	}
	v, have := lifeVCS(e), ""
	for _, nm := range store.Repos(r.Dir) {
		if v.Branch(filepath.Join(r.Dir, nm)) == pr.Head {
			have = nm
		}
	}
	if have == "" {
		if !store.IsRepo(e.mainClone(i, rname)) {
			return fmt.Errorf("main clone not found: %s", e.mainClone(i, rname))
		}
		variant := ""
		if store.Exists(filepath.Join(r.Dir, rname)) {
			variant = "pr" + rf.N
		}
		if err := e.addWorktree(i, r, worktree{Ticket: ticket, Repo: rname, Variant: variant, Branch: pr.Head}); err != nil {
			return err
		}
		have = rname
		if variant != "" {
			have += "-" + variant
		}
		if err := e.refreshRepos(r); err != nil {
			return err
		}
	}
	what := "work"
	if o.Review {
		what = "review"
	}
	e.logTask(r, fmt.Sprintf("PR #%s opened for %s (%s)", rf.N, what, have))
	if !o.Review {
		e.open(r, openOpts{Agent: true, Focus: true})
		return nil
	}
	e.open(r, openOpts{Focus: true})
	prompt := fmt.Sprintf("Review PR #%s (%s, branch %s, worktree ./%s): /code-review %s", rf.N, rf.Repo, pr.Head, have, rf.N)
	if err := e.roleOnScreen(r, "reviewer", prompt); err != nil {
		e.warn(fmt.Sprintf("start the reviewer with: %s agent %s reviewer --focus, then: %s", e.Prog, r.ID, prompt))
	}
	return nil
}

// ── repositories to pick ────────────────────────────────────────────────────

// primaryRepos lists the main clones of space i. Ported from primary_repos (dotfiles bin/task).
func (e *env) primaryRepos(i int) []string {
	if d := at(e.Life.Repos, i); d != "" {
		return store.Repos(d)
	}
	return nil
}

// pickRepos asks which repositories (numbers or names, separated by spaces). The bash used fzf -m.
// Ported from pick_repos (dotfiles bin/task).
func (e *env) pickRepos(i int, prompt string) ([]string, error) {
	all := e.primaryRepos(i)
	if len(all) == 0 {
		return nil, fmt.Errorf("no repositories in %s", at(e.Life.Repos, i))
	}
	if !life.TTY() {
		return nil, fmt.Errorf("no terminal to choose the %s: pass --repo R", prompt)
	}
	for k, n := range all {
		fmt.Fprintf(e.errw, "%3d  %s\n", k+1, n)
	}
	line, ok := life.Line(prompt+" (numbers or names, space-separated): ", e.errw)
	if !ok {
		return nil, errors.New("no repository chosen")
	}
	var out []string
	for _, f := range strings.Fields(strings.ReplaceAll(line, ",", " ")) {
		if k, err := strconv.Atoi(f); err == nil && k >= 1 && k <= len(all) {
			out = append(out, all[k-1])
			continue
		}
		if !store.IsRepo(e.mainClone(i, f)) {
			return nil, fmt.Errorf("not a repository of %s: %s", at(e.Life.Repos, i), f)
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, errors.New("no repository chosen")
	}
	return out, nil
}

// cwdOrPickRepos is the clone this folder is in (a clone of space i), else the repositories picked.
// Ported from cwd_or_pick_repos (dotfiles bin/task).
func (e *env) cwdOrPickRepos(i int, prompt string) ([]string, error) {
	if m := lifeVCS(e).MainOf(e.cwd); m != "" && filepath.Dir(m) == filepath.Clean(at(e.Life.Repos, i)) {
		return []string{filepath.Base(m)}, nil
	}
	return e.pickRepos(i, prompt)
}

// wizard asks for a ticket, a title and the repositories. Ported from cmd_new_wizard (dotfiles bin/task).
func (e *env) wizard(ctx context.Context, o newOpts) error {
	if !life.TTY() {
		return e.usage("%s", newUsage)
	}
	i := e.spaceAt(e.cwd)
	if o.Space != "" {
		if i = e.spaceIndex(o.Space); i < 0 {
			return fmt.Errorf("no %s space (config.toml [[space]])", o.Space)
		}
	}
	ticket, _ := life.Line("ticket (empty if none; owner/repo#n, AB#id or a PR URL work too): ", e.errw)
	ticket = strings.TrimSpace(ticket)
	if rf, ok := parseRef(ticket); ok {
		o.pos = []string{ticket}
		switch rf.Kind {
		case "issue":
			return e.newFromIssue(ctx, rf, o)
		case "item":
			return e.newFromItem(ctx, rf, o)
		}
		return e.review(ctx, rf, o)
	}
	title, _ := life.Line("title: ", e.errw)
	if title = strings.TrimSpace(title); title == "" {
		return errors.New("empty title")
	}
	if len(o.Repos) == 0 {
		var err error
		if o.Repos, err = e.pickRepos(i, "repositories"); err != nil {
			return err
		}
	}
	if ticket == "" {
		ticket = "-"
	}
	o.Ticket, o.Slug, o.Title, o.Space = ticket, title, title, e.space(i)
	_, err := e.newTask(ctx, o)
	return err
}

// stateHome is $XDG_STATE_HOME, else ~/.local/state: the detached commands' logs go under its task/.
func stateHome(e *env) string {
	if s := host.Getenv("XDG_STATE_HOME"); s != "" {
		return s
	}
	return filepath.Join(e.Tracker.Home, ".local", "state")
}
