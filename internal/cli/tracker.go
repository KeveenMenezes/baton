package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
	"github.com/KeveenMenezes/baton/internal/tracker/azure"
	"github.com/KeveenMenezes/baton/internal/tracker/github"
	"github.com/KeveenMenezes/baton/internal/tracker/prcache"
)

const trackerUsage = "tracker start <task> | pr <worktree>… | item <ref> | items <id,id…> [fields] | " +
	"create <type> <title> [description] [parent] | wiql <query> | me"

// trackerSubs: how many arguments each subcommand takes (most -1: any number).
var trackerSubs = map[string]struct {
	usage       string
	least, most int
}{
	"start":  {"start <task>", 1, 1},
	"pr":     {"pr <worktree>…", 1, -1},
	"item":   {"item <owner/repo#n|AB#id>", 1, 1},
	"items":  {"items <id,id…> [fields]", 1, 2},
	"create": {"create <type> <title> [description] [parent]", 2, 4},
	"wiql":   {"wiql <query>", 1, 1},
	"me":     {"me", 0, 0},
}

func init() {
	register(Command{Name: "tracker", Usage: trackerUsage,
		Summary: "the issue / work item upstream (GitHub, Azure Boards): start it, PR lines, read, create", Run: runTracker})
}

func (e *env) github() *github.GitHub {
	g := github.New(e.Tracker.GH, e.Tracker.Direnv)
	g.WorkOrgs, g.PersonalDir, g.Env = e.Tracker.WorkGHOrgs, e.Tracker.PersonalDir, host.Environ()
	if g.PersonalDir == "" {
		g.PersonalDir = e.Tracker.Home // ${TASK_PERSONAL_REPOS_DIR:-$HOME}
	}
	if len(e.Roots) > 0 {
		g.WorkDir = e.Roots[0]
	}
	if len(e.Roots) < 2 { // gh_space_of_owner: without a personal space every repository is work's
		g.PersonalDir = g.WorkDir
	}
	return g
}

func (e *env) azure() *azure.Azure {
	t := e.Tracker
	return &azure.Azure{Org: t.AdoOrg, Project: t.AdoProject, ConfigDir: t.AzureConfig, Az: t.Az, Curl: t.Curl, Warn: e.errw}
}

// trackers are the adapters the commands use; tests swap them for the fake.
var trackers = func(e *env) (gh tracker.Tracker, az tracker.Tracker, prs tracker.PRs) {
	g := e.github()
	return g, e.azure(), g
}

// prCache is pr_line: the GitHub PR line of a worktree through the cache the environment asks for.
func (e *env) prCache(prs tracker.PRs) prcache.Cache {
	t := e.Tracker
	return prcache.Cache{Dir: t.PRCacheDir, TTL: t.PRCacheTTL, CacheOnly: t.PRCacheOnly, PRs: prs, Now: host.Now}
}

// spaceOf is the space of the root a task folder is in.
func (e *env) spaceOf(dir string) string {
	for i, r := range e.st.Roots {
		if filepath.Clean(r) == filepath.Dir(dir) {
			return e.space(i)
		}
	}
	return ""
}

// warned is an Azure error the adapter already told on stderr: only the exit code is left (the bash die).
func warned(err error) error {
	if errors.Is(err, azure.ErrWarned) {
		return exitCode(1)
	}
	return err
}

func runTracker(args []string, out, errw io.Writer) error {
	return warned(runTrackerSub(args, out, errw))
}

func runTrackerSub(args []string, out, errw io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: " + prog() + " " + trackerUsage)
	}
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	ctx := context.Background()
	// no subcommand has a flag: one given (--dry-run…) is refused before anything is written upstream; a text that
	// starts with a dash goes after --
	if args, err = e.parse(trackerUsage, args, -1, nil); err != nil {
		return err
	}
	c, ok := trackerSubs[value(args, 0)]
	if !ok {
		return errors.New("usage: " + prog() + " " + trackerUsage)
	}
	sub, rest := args[0], args[1:]
	if len(rest) < c.least || c.most >= 0 && len(rest) > c.most {
		return errors.New("usage: " + prog() + " tracker " + c.usage)
	}
	switch sub {
	case "start":
		gh, az, _ := trackers(e)
		return e.trackerStart(ctx, gh, az, rest[0])
	case "pr":
		_, _, prs := trackers(e)
		c := e.prCache(prs)
		for _, wt := range rest {
			if _, err := io.WriteString(out, c.Line(ctx, wt)); err != nil {
				return err
			}
		}
		return nil
	case "item":
		gh, t, _ := trackers(e)
		if tracker.IsGitHub(rest[0]) {
			t = gh
		}
		it, err := t.Item(ctx, rest[0])
		if err != nil {
			return err
		}
		b, _ := json.Marshal(it)
		_, err = fmt.Fprintln(out, string(b))
		return err
	case "items":
		fields := ""
		if len(rest) > 1 {
			fields = rest[1]
		}
		b, err := e.azure().Items(ctx, rest[0], fields)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(b))
		return err
	case "create":
		a := append(append([]string{}, rest...), "", "")
		if a[3] != "" && !tracker.IsWorkItem(a[3]) {
			return fmt.Errorf("not a work item id: %s", a[3])
		}
		id, err := e.azure().Create(ctx, a[0], a[1], a[2], a[3])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, id)
		return err
	case "wiql":
		ids, err := e.azure().WIQL(ctx, rest[0])
		if err != nil {
			return err
		}
		for _, id := range ids {
			fmt.Fprintln(out, id)
		}
		return nil
	case "me":
		me, err := e.azure().Me(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, me)
		return err
	}
	return errors.New("usage: " + prog() + " " + trackerUsage)
}

// trackerStart assigns the task's issue / work item to me and marks it started; the result goes to the task's
// Log (the bash runs it in the background, its stderr in ~/.local/state/task/tracker.log).
// Ported from cmd_tracker_start and tracker_github (dotfiles bin/task).
func (e *env) trackerStart(ctx context.Context, gh, az tracker.Tracker, arg string) error {
	r, err := e.st.Task(arg, e.cwd)
	if err != nil {
		return err
	}
	md := note(r)
	text, err := store.ReadNote(md)
	if err != nil {
		return err
	}
	ticket := memory.FrontMatter(text, "ticket")
	now := host.Now()
	fmt.Fprintf(e.errw, "%s %s %s\n", now.Format("2006-01-02 15:04:05"), r.ID, ticket)
	log := func(s string) error { return e.st.Log(md, s, host.Now(), e.LogKeep) }
	switch {
	case tracker.IsGitHub(ticket):
		var wts []string
		for _, n := range store.Repos(r.Dir) {
			wts = append(wts, filepath.Join(r.Dir, n))
		}
		st, err := gh.Start(ctx, ticket, wts)
		if err != nil {
			if lerr := log("tracker: " + err.Error()); lerr != nil {
				return lerr
			}
			return exitCode(1)
		}
		if st.Assignees != nil {
			if err := e.st.SetField(md, "upstream_assignees", *st.Assignees); err != nil {
				return err
			}
		}
		if len(st.Done) > 0 {
			return log("tracker: " + ticket + " " + strings.Join(st.Done, ", "))
		}
	case e.spaceOf(r.Dir) == "work" && tracker.IsWorkItem(ticket):
		st, err := az.Start(ctx, ticket, nil)
		if err != nil {
			if !errors.Is(err, azure.ErrWarned) {
				fmt.Fprintf(e.errw, "%s: %v\n", prog(), err)
			}
			if lerr := log("tracker: could not update AB#" + ticket + " (see ~/.local/state/task/tracker.log)"); lerr != nil {
				return lerr
			}
			return exitCode(1)
		}
		return log("tracker: AB#" + ticket + " assigned to me, state " + st.State)
	}
	return nil
}

// prSlot is one worktree's PR lookup: done closes when line is in.
type prSlot struct {
	done chan struct{}
	line string
}

// prDispatch starts the PR lookups of wts in order, jobs at a time; each slot closes when its line is in.
// Ported from pr_dispatch (dotfiles task/epic.sh).
func prDispatch(ctx context.Context, c prcache.Cache, wts []string, jobs int) map[string]*prSlot {
	slots := map[string]*prSlot{}
	var order []string
	for _, wt := range wts {
		if _, ok := slots[prcache.Key(wt)]; !ok {
			slots[prcache.Key(wt)] = &prSlot{done: make(chan struct{})}
			order = append(order, wt)
		}
	}
	go func() {
		sem := make(chan struct{}, jobs)
		var wg sync.WaitGroup
		for _, wt := range order {
			sem <- struct{}{}
			wg.Add(1)
			go func(wt string, s *prSlot) {
				defer func() { <-sem; wg.Done() }()
				s.line = c.Line(ctx, wt)
				close(s.done)
			}(wt, slots[prcache.Key(wt)])
		}
		wg.Wait()
	}()
	return slots
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// prWait is how long the text output waits for one PR line (the bash: 1200 × 0.05 s).
var prWait = time.Minute

// statusPR is status --pr: the PR lines looked up TASK_PR_JOBS at a time in the order the text prints them; the
// text goes out as each task's lines are in, the JSON at the end with the columns computed from them.
// Ported from cmd_status --pr (dotfiles task/epic.sh).
// withPRs looks the PR lines of the rows up (cached) and sets their PR fields, as `status --json --pr` does.
func (e *env) withPRs(rows []board.StatusRow) { e.withPRsFrom(rows, e.prCache(prTracker(e))) }

// prTracker is the tracker the PR lines are read with.
func prTracker(e *env) tracker.PRs {
	_, _, prs := trackers(e)
	return prs
}

// withPRsFrom fills the rows' PR lines from c.
func (e *env) withPRsFrom(rows []board.StatusRow, c prcache.Cache) {
	var wts []string
	for _, r := range rows {
		wts = append(wts, r.Wts...)
	}
	fillPRs(rows, prDispatch(context.Background(), c, wts, e.Tracker.PRJobs))
}

func fillPRs(rows []board.StatusRow, slots map[string]*prSlot) {
	for i := range rows {
		rows[i].PRs = []string{}
		for _, wt := range rows[i].Wts {
			s := slots[prcache.Key(wt)]
			<-s.done
			if l := firstLine(s.line); l != "" {
				rows[i].PRs = append(rows[i].PRs, l)
			}
		}
		rows[i].Wts = nil
		rows[i].Flags()
	}
}

func (e *env) statusPR(rows []board.StatusRow, asJSON bool) error {
	_, _, prs := trackers(e)
	c := e.prCache(prs)
	groups := board.Group(rows)
	var wts []string
	for _, g := range groups {
		for _, r := range g {
			wts = append(wts, r.Wts...)
		}
	}
	slots := prDispatch(context.Background(), c, wts, e.Tracker.PRJobs)
	if asJSON {
		fillPRs(rows, slots)
		s, err := board.JSON(rows)
		if err != nil {
			return err
		}
		_, err = io.WriteString(e.out, s)
		return err
	}
	for _, g := range groups {
		fmt.Fprintln(e.out, board.Header(g))
		for _, r := range g {
			for _, l := range r.Lines() {
				fmt.Fprintln(e.out, l)
			}
			for _, wt := range r.Wts {
				s := slots[prcache.Key(wt)]
				select {
				case <-s.done:
					if s.line != "" {
						fmt.Fprintf(e.out, "     pr: %s\n", firstLine(s.line))
					}
				case <-time.After(prWait):
				}
			}
		}
	}
	return nil
}
