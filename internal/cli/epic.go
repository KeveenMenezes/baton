package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

const epicUsage = "epic list [--json] | open <epic> [--agent] [--no-focus] [--no-board] | sync [--all|<task>|<epic>…] | " +
	"new --github owner/repo \"title\" | --local \"title\" | --azure <id> [--short S] | " +
	"close <epic> [--close-issue] [--yes]"

func init() {
	register(Command{Name: "epic", Usage: epicUsage,
		Summary: "the epics: list, open, sync the tasks with their epics upstream, new, close (archive)",
		Run:     runEpic})
	refreshEpic = func(e *env, root int, epic string) { e.refreshEpicBlock(root, epic) }
}

// runEpic: ported from cmd_epic (dotfiles task/epic.sh).
func runEpic(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	sub, rest := "list", args
	if len(args) > 0 {
		sub, rest = args[0], args[1:]
	}
	ctx := context.Background()
	switch sub {
	case "list", "ls":
		var asJSON bool
		if _, err := e.parse("epic list [--json]", rest, 0, opts{"--json": &asJSON}); err != nil {
			return err
		}
		return e.epicList(asJSON)
	case "open":
		return e.epicOpen(rest)
	case "sync":
		return e.epicSyncCmd(ctx, rest)
	case "new":
		return e.epicNew(ctx, rest)
	case "relayout": // doctor relayout: a dry run unless --yes
		apply, rest, err := e.parseApply("epic relayout <epic> [--yes|--dry-run]", rest, 1, nil)
		if err != nil {
			return err
		}
		if len(rest) != 1 {
			return e.usage("epic relayout <epic> [--yes|--dry-run]")
		}
		return e.relayout(e.out, rest[0], apply)
	case "close":
		return e.epicClose(ctx, rest)
	case "pick": // the bash's fzf picker (epic_pick)
		return fmt.Errorf("epic pick is retired: %s pick (the hub) lists the epics too, enter opens one", e.Prog)
	case "__dir", "__note":
		if len(rest) != 1 {
			return e.usage("epic %s <epic>", sub)
		}
		_, id, ok := e.st.Epic(rest[0])
		if !ok {
			return fmt.Errorf("epic not found: %s", rest[0])
		}
		n := e.st.EpicNote(id)
		if sub == "__dir" {
			n = e.epicDir(id)
		}
		_, err := fmt.Fprintln(e.out, n)
		return err
	}
	return e.usage("%s", epicUsage)
}

// epicDir is the epic's code folder (root/_epics/<id>), its note's folder for an older epic.
func (e *env) epicDir(id string) string {
	i, _, _ := e.st.Epic(id)
	return filepath.Join(e.st.Roots[i], "_epics", id)
}

// epicTasks lists the tasks whose epic is id.
func (e *env) epicTasks(id string) []store.Ref {
	var out []store.Ref
	for _, r := range e.st.Tasks() {
		if t, err := store.ReadNote(r.Note); err == nil && memory.FrontMatter(t, "epic") == id {
			out = append(out, r)
		}
	}
	return out
}

type epicRow struct {
	ID        string  `json:"id"`
	Space     string  `json:"space"`
	Label     string  `json:"label"`
	Short     string  `json:"short"`
	Ref       string  `json:"ref"`
	Source    string  `json:"source"`
	Tasks     int     `json:"tasks"`
	Workspace *string `json:"workspace"`
	Agents    *string `json:"agents"`
}

// epicList: ported from epic_list (dotfiles task/epic.sh).
func (e *env) epicList(asJSON bool) error {
	rows := []epicRow{}
	for i := range e.st.Roots {
		one := store.New(e.st.Roots[i:i+1], e.st.Vault(i))
		for _, n := range one.Epics() {
			id := filepath.Base(filepath.Dir(n))
			t, _ := store.ReadNote(n)
			row := epicRow{ID: id, Space: e.space(i), Label: e.epicLabel(id), Short: e.epicShort(id),
				Ref: memory.FrontMatter(t, "ref"), Source: memory.FrontMatter(t, "source"), Tasks: len(e.epicTasks(id))}
			if ws, ag := e.epicOnScreen(id); ws != "" {
				row.Workspace, row.Agents = &ws, &ag
			}
			rows = append(rows, row)
		}
	}
	if asJSON {
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(e.out, string(b))
		return err
	}
	tw := tabwriter.NewWriter(e.out, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		dot := "○"
		if r.Workspace != nil {
			dot = "●"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d tasks\t%s:%s\n", dot, r.ID, r.Label, r.Tasks, r.Source, r.Ref)
	}
	return tw.Flush()
}

// epicOpen: ported from epic_open (dotfiles task/epic.sh).
func (e *env) epicOpen(args []string) error {
	const usage = "epic open <epic> [--agent] [--no-focus] [--no-board]"
	var ag, noFocus, noBoard bool
	rest, err := e.parse(usage, args, 1, opts{"--agent": &ag, "--no-focus": &noFocus, "--no-board": &noBoard})
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return e.usage(usage)
	}
	_, id, ok := e.st.Epic(rest[0])
	if !ok {
		return fmt.Errorf("epic not found: %s (%s epic list)", rest[0], e.Prog)
	}
	if err := e.openEpicOnScreen(id, ag, !noFocus, !noBoard); err != nil {
		if !errors.Is(err, errNotOnScreen) {
			return err
		}
		e.info("no screen: the epic's folder is " + e.epicDir(id))
	}
	return nil
}

// epicSyncCmd syncs tasks, or an epic's active ones. Ported from epic_sync (dotfiles task/epic.sh).
func (e *env) epicSyncCmd(ctx context.Context, args []string) error {
	var refs []store.Ref
	var all bool
	args, err := e.parse("epic sync [--all|<task>|<epic>…]", args, -1, opts{"--all": &all})
	if err != nil {
		return err
	}
	if len(args) == 0 || all {
		refs = e.st.Tasks()
	} else {
		for _, a := range args {
			if r, err := e.task(a); err == nil {
				refs = append(refs, r)
				continue
			}
			_, id, ok := e.st.Epic(a)
			if !ok {
				e.warn("task not found: " + a)
				continue
			}
			n := len(refs)
			for _, r := range e.epicTasks(id) {
				if t, err := store.ReadNote(r.Note); err == nil && board.Active(memory.TaskStatus(t)) == "active" {
					refs = append(refs, r)
				}
			}
			if len(refs) == n {
				e.warn(e.epicLabel(id) + ": no active task to sync")
			}
		}
	}
	e.autoClose = true
	e.epicSync(ctx, refs, host.Getenv("TASK_NO_AUTOPARK") != "1")
	if len(refs) > 0 {
		e.info(fmt.Sprintf("%d task(s) synced", len(refs)))
	}
	return nil
}

// epicSync links tasks to their epics (Azure: the epic above the work item; none: the loose epic), rewrites their
// CLAUDE.md, then brings each epic's GitHub sub-issues' state into its tasks and refreshes its Tasks block.
// Ported from epic_sync (dotfiles task/epic.sh).
func (e *env) epicSync(ctx context.Context, refs []store.Ref, autopark bool) {
	type key struct { // an epic of a space: two may share an id (each has its 0-loose)
		root int
		id   string
	}
	seen := map[key]bool{}
	var epics []key
	for _, r := range refs {
		i := e.st.RootOf(r.Note)
		if i < 0 {
			i = e.spaceAt(r.Dir)
		}
		if err := e.st.EditNote(r.Note, upgradeTaskMD); err != nil {
			e.warn(err.Error())
			continue
		}
		t, _ := store.ReadNote(r.Note)
		ep := memory.FrontMatter(t, "epic")
		if e.space(i) == "work" && tracker.IsWorkItem(memory.FrontMatter(t, "ticket")) {
			if x, err := e.azLinkTask(ctx, i, r); err == nil {
				ep = x
			}
		}
		if ep == "" {
			var err error
			if ep, err = e.looseEpic(i); err != nil {
				e.warn(err.Error())
				continue
			}
			if err := e.setEpic(r, ep); err != nil {
				e.warn(err.Error())
				continue
			}
		}
		if err := e.writeTaskClaude(r); err != nil {
			e.warn(err.Error())
		}
		if k := (key{i, ep}); !seen[k] {
			seen[k] = true
			epics = append(epics, k)
		}
		e.info(r.ID + " → " + ep)
	}
	sort.Slice(epics, func(a, b int) bool {
		return epics[a].id < epics[b].id || epics[a].id == epics[b].id && epics[a].root < epics[b].root
	})
	for _, k := range epics {
		t, _ := store.ReadNote(e.epicNoteIn(k.root, k.id))
		if memory.FrontMatter(t, "source") == "github" {
			e.ghSyncEpic(ctx, k.id, memory.FrontMatter(t, "ref"))
		}
		e.refreshEpicBlock(k.root, k.id)
		if autopark {
			e.autoparkEpicOnScreen(e.epicIn(k.root, k.id))
		}
	}
}

// upgradeTaskMD: an older note's Portuguese headings and status become the English ones; a missing Next step is
// added before the Log. The text is left as it is otherwise (its mtime is the task's idle clock).
// Ported from upgrade_task_md (dotfiles task/epic.sh).
func upgradeTaskMD(t string) string {
	for _, p := range [][2]string{{"\n## Contexto\n", "\n## Context\n"}, {"\n## Repositórios\n", "\n## Repositories\n"},
		{"\n## Decisões\n", "\n## Decisions\n"}, {"\nstatus: ativa\n", "\nstatus: active\n"},
		{"\nstatus: encerrada\n", "\nstatus: closed\n"}} {
		t = strings.Replace(t, p[0], p[1], 1)
	}
	if !strings.Contains(t, "\n## Next step\n") && strings.Contains(t, "\n## Log\n") {
		t = strings.Replace(t, "\n## Log\n", "\n## Next step\n\n\n## Log\n", 1)
	}
	return t
}

// ghSyncEpic copies the epic's sub-issues' state, labels and assignees into its tasks.
// Ported from gh_sync_epic (dotfiles task/epic.sh).
func (e *env) ghSyncEpic(ctx context.Context, epic, ref string) {
	issues, _ := lifeTrackers(e)
	subs, err := issues.SubIssues(ctx, ref)
	if err != nil {
		return // the bash ignores it too (2>/dev/null)
	}
	by := map[string]tracker.Sub{}
	for _, s := range subs {
		by[s.Ref] = s
	}
	for _, r := range e.epicTasks(epic) {
		t, _ := store.ReadNote(r.Note)
		s, ok := by[memory.FrontMatter(t, "ticket")]
		if !ok {
			continue
		}
		for _, kv := range [][2]string{{"upstream_state", s.State}, {"upstream_labels", s.Labels}, {"upstream_assignees", s.Assignees}} {
			if err := e.st.SetField(r.Note, kv[0], kv[1]); err != nil {
				e.warn(err.Error())
			}
		}
		e.markDoneIfFinished(r, memory.FrontMatter(t, "upstream_state"), s.State)
	}
}

// epicNew: ported from epic_new (dotfiles task/epic.sh); with no argument and a terminal, the wizard.
func (e *env) epicNew(ctx context.Context, args []string) error {
	var repo, title, short, az string
	if len(args) == 0 && life.TTY() {
		kind, _ := life.Line("epic kind — [g]ithub repo + title, [l]ocal, [a]zure epic by work-item id: ", e.errw)
		switch {
		case strings.HasPrefix(kind, "g"):
			repo, _ = life.Line("owner/repo: ", e.errw)
			title, _ = life.Line("title: ", e.errw)
		case strings.HasPrefix(kind, "a"):
			az, _ = life.Line("Azure epic work-item id: ", e.errw)
		default:
			title, _ = life.Line("title: ", e.errw)
		}
		short, _ = life.Line("short name (empty: automatic): ", e.errw)
	}
	const usage = `epic new --github owner/repo "title" | --local "title" | --azure <id> [--short S]`
	var local bool
	rest, err := e.parse(usage, args, 1, opts{"--github": &repo, "--azure": &az, "--short": &short, "--local": &local})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		title = rest[0]
	}
	if az != "" { // an Azure epic by its work-item id (work space)
		i := e.spaceIndex("work")
		if i < 0 {
			return errors.New("no work space for an Azure epic (config.toml [[space]])")
		}
		_, boards := lifeTrackers(e)
		w, err := boards.WorkItem(ctx, az)
		if err != nil {
			return fmt.Errorf("work item %s not readable in Azure", az)
		}
		if w.Type != "Epic" {
			e.warn(fmt.Sprintf("work item %s is a %s, not an Epic", az, w.Type))
		}
		id := e.epicByRef(i, az)
		if id == "" {
			sh, tt := splitTitle(w.Title)
			id = az + "-" + shortSlug(tt)
			if err := e.epicCreate(i, id, "azure", az, or(short, sh), tt, false); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintln(e.out, id)
		return err
	}
	if title == "" {
		return e.usage(usage)
	}
	var id string
	if repo != "" {
		i := e.spaceIndex("personal")
		if i < 0 {
			return errors.New("no personal space for a GitHub epic (config.toml [[space]])")
		}
		issues, _ := lifeTrackers(e)
		n, err := issues.NewEpicIssue(ctx, repo, title)
		if err != nil {
			return err
		}
		rname := repo[strings.Index(repo, "/")+1:]
		id = fmt.Sprintf("gh-%s-%d-%s", agent.Slugify(rname), n, shortSlug(title))
		if err := e.epicCreate(i, id, "github", fmt.Sprintf("%s#%d", repo, n), or(short, rname), title, false); err != nil {
			return err
		}
	} else {
		i := e.spaceAt(e.cwd)
		id = host.Now().Format("060102") + "-" + shortSlug(title)
		if err := e.epicCreate(i, id, "local", "-", or(short, cut(agent.Slugify(title), 8)), title, false); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(e.out, id)
	return err
}

// epicClose archives an epic whose tasks are all closed, done or parked: its workspace closes (idle agents only),
// its folders go to _archive; its GitHub issue closes only with --close-issue and a yes.
// Ported from epic_close (dotfiles task/epic.sh).
func (e *env) epicClose(ctx context.Context, args []string) error {
	const usage = "epic close <epic> [--close-issue] [--yes]"
	closeIssue, yes := false, false
	rest, err := e.parse(usage, args, 1, opts{"--close-issue": &closeIssue, "--yes": &yes})
	if err != nil {
		return err
	}
	want := value(rest, 0)
	if want == "" {
		return e.usage(usage)
	}
	i, id, ok := e.st.Epic(want)
	if !ok {
		return fmt.Errorf("epic not found: %s (%s epic list)", want, e.Prog)
	}
	var blockers []string
	for _, r := range e.epicTasks(id) {
		t, _ := store.ReadNote(r.Note)
		switch memory.TaskStatus(t) {
		case "closed", "encerrada", "done":
			continue
		}
		if memory.FrontMatter(t, "parked") != "" {
			continue
		}
		blockers = append(blockers, r.ID)
	}
	if len(blockers) > 0 {
		return fmt.Errorf("%s: tasks still open (close or park them first): %s", e.epicLabel(id), strings.Join(blockers, " "))
	}
	busy, err := e.closeEpicOnScreen(id)
	if len(busy) > 0 {
		return fmt.Errorf("%s: agents still working or blocked in its workspace: %s", e.epicLabel(id), strings.Join(busy, " "))
	}
	if err != nil {
		e.warn("could not close the epic's workspace")
	}
	n := e.st.EpicNote(id)
	t, _ := store.ReadNote(n)
	src, ref := memory.FrontMatter(t, "source"), memory.FrontMatter(t, "ref")
	if err := e.st.SetField(n, "status", "closed"); err != nil {
		return err
	}
	if err := e.st.Log(n, "epic closed (archived)", host.Now(), e.LogKeep); err != nil {
		return err
	}
	dst, err := e.st.ArchiveEpic(i, id)
	if err != nil {
		return err
	}
	e.info(id + " archived: " + dst)
	if src == "github" {
		if closeIssue && (yes || e.outwardAsk("close the GitHub issue "+ref+"?")) {
			issues, _ := lifeTrackers(e)
			if err := issues.CloseIssue(ctx, ref); err != nil {
				return err
			}
			e.info("closed " + ref)
		} else {
			e.info(fmt.Sprintf("the GitHub issue %s stays open (%s epic close … --close-issue --yes closes it)", ref, e.Prog))
		}
	}
	return nil
}

// outwardAsk is a yes only from a person at a terminal: for anything written to GitHub or Azure (never yes by
// default). Ported from outward_ask (dotfiles task/cycle.sh).
func (e *env) outwardAsk(q string) bool {
	return life.TTY() && host.Ask(q, e.errw)
}
