package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
	"github.com/KeveenMenezes/baton/internal/vcs"
	"github.com/KeveenMenezes/baton/internal/vcs/git"
)

// What the life-cycle commands (new, add-repo, close, epic, move) share: the space a command works in, the task's
// files, its worktrees and its epic. Ported from bin/task and task/epic.sh (dotfiles).

// lifeVCS and lifeTrackers are the adapters the life-cycle commands use; tests swap them for fakes.
var (
	lifeVCS      = func(*env) vcs.VCS { return git.Git{} }
	lifeTrackers = func(e *env) (tracker.Issues, tracker.Boards) { return e.github(), e.azure() }
)

func at(list []string, i int) string {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return ""
}

// spaceIndex is the root of the space named name (-1 when there is none).
func (e *env) spaceIndex(name string) int {
	for i := range e.st.Roots {
		if e.space(i) == name {
			return i
		}
	}
	return -1
}

// spaceAt is the space whose task root, notes vault or repositories folder holds path; the first one otherwise.
// Ported from space_of_path (dotfiles task/epic.sh).
func (e *env) spaceAt(path string) int {
	if i := e.st.RootOf(path); i >= 0 {
		return i
	}
	path = filepath.Clean(path)
	for i := range e.st.Roots {
		if r := at(e.Life.Repos, i); r != "" && (path == filepath.Clean(r) || strings.HasPrefix(path, filepath.Clean(r)+"/")) {
			return i
		}
	}
	return 0
}

// mainClone is the main clone of repo in space i.
func (e *env) mainClone(i int, repo string) string {
	return filepath.Join(at(e.Life.Repos, i), repo)
}

// spaceOfRepo is the space a task on owner/repo belongs to: where it is cloned (the personal space first), else the
// space of the repository's owner (the work orgs). Ported from space_of_repo (dotfiles task/epic.sh).
func (e *env) spaceOfRepo(repo string) int {
	name := repo[strings.Index(repo, "/")+1:]
	p, w := e.spaceIndex("personal"), e.spaceIndex("work")
	if p >= 0 && store.IsRepo(e.mainClone(p, name)) {
		return p
	}
	if w >= 0 && store.IsRepo(e.mainClone(w, name)) {
		return w
	}
	if p < 0 {
		return max(w, 0)
	}
	owner := repo[:max(strings.Index(repo, "/"), 0)]
	for _, o := range e.Tracker.WorkGHOrgs {
		if o == owner && w >= 0 {
			return w
		}
	}
	return p
}

// ── the task's files ────────────────────────────────────────────────────────

// writeTaskFiles makes a task: its code folder, its note (left as it is when there is one), CLAUDE.md and
// settings.json, and the Repositories block. Ported from write_task_files (dotfiles bin/task).
func (e *env) writeTaskFiles(i int, id, ticket, title, epic string) (store.Ref, error) {
	r := e.st.NewTask(i, id)
	if err := store.MkdirAll(r.Dir); err != nil {
		return r, err
	}
	if !store.Exists(r.Note) {
		t, err := e.template("TASK.md")
		if err != nil {
			return r, err
		}
		ep := epic
		if ep != "" && r.Migrated() {
			ep = `"[[` + ep + `]]"`
		}
		now := host.Now()
		text := render(t, "TICKET", ticket, "TITLE", strings.ReplaceAll(title, `"`, "'"), "EPIC", ep, "LABEL", board.Label(id),
			"DATE", now.Format("2006-01-02"), "NOW", now.Format("2006-01-02 15:04"))
		if _, err := store.CreateNote(r.Note, text); err != nil {
			return r, err
		}
	}
	if err := e.writeTaskClaude(r); err != nil {
		return r, err
	}
	return r, e.refreshRepos(r)
}

// setEpic writes a task's epic; a vault note's is a wikilink (the graph's edge). Ported from fm_set (bin/task).
func (e *env) setEpic(r store.Ref, epic string) error {
	v := epic
	if v != "" && r.Migrated() {
		v = `"[[` + v + `]]"`
	}
	return e.st.SetField(r.Note, "epic", v)
}

// vaultClaude is a rendered CLAUDE.md for a note in the vault: the @TASK.md / @EPIC.md import becomes the line
// that names the note. Ported from vault_claude (dotfiles task/epic.sh).
func vaultClaude(text, note string, migrated bool) string {
	if !migrated {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	for k, l := range lines {
		if c := strings.TrimSuffix(l, "\n"); c == "@TASK.md" || c == "@EPIC.md" {
			lines[k] = store.VaultPointer(note) + "\n"
		}
	}
	return strings.Join(lines, "")
}

// writeTaskClaude writes the task folder's CLAUDE.md (its label and its epic's) and .claude/settings.json.
// Ported from write_task_claude_md and render_task_claude (dotfiles task/epic.sh).
func (e *env) writeTaskClaude(r store.Ref) error {
	md, err := e.taskClaude(r)
	if err != nil {
		return err
	}
	if err := store.WriteFile(filepath.Join(r.Dir, "CLAUDE.md"), md); err != nil {
		return err
	}
	return e.writeSettings(r.Dir)
}

// taskClaude is the task folder's CLAUDE.md as the template renders it now. Ported from render_task_claude
// (dotfiles task/epic.sh).
func (e *env) taskClaude(r store.Ref) (string, error) {
	t, err := e.template("CLAUDE-task.md")
	if err != nil {
		return "", err
	}
	text, _ := store.ReadNote(r.Note)
	elabel := "none"
	if ep := memory.FrontMatter(text, "epic"); ep != "" && e.st.EpicNote(ep) != "" {
		elabel = e.epicLabel(ep)
	}
	return vaultClaude(render(t, "LABEL", board.Label(r.ID), "EPIC_LABEL", elabel), r.Note, r.Migrated()), nil
}

// epicClaude is an epic folder's CLAUDE.md as the template renders it now (note: its note, in the vault or EPIC.md).
func (e *env) epicClaude(note, label string) (string, error) {
	t, err := e.template("CLAUDE-epic.md")
	if err != nil {
		return "", err
	}
	return vaultClaude(render(t, "LABEL", label), note, filepath.Base(note) != "EPIC.md"), nil
}

// writeSettings writes a folder's .claude/settings.json. Ported from write_claude_settings (dotfiles task/epic.sh).
func (e *env) writeSettings(dir string) error {
	s, err := e.settingsJSON()
	if err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(dir, ".claude", "settings.json"), s)
}

// refreshRepos rewrites the note's Repositories block from the task's folders and adds them to the front matter's
// repos (which keeps every repository the task had: close removes the folders).
// Ported from refresh_repos_block (dotfiles bin/task).
func (e *env) refreshRepos(r store.Ref) error {
	v := lifeVCS(e)
	names := store.Repos(r.Dir)
	var lines []string
	for _, n := range names {
		b := v.Branch(filepath.Join(r.Dir, n))
		if b == "" {
			b = "?"
		}
		lines = append(lines, "- `"+n+"` — "+b)
	}
	return e.st.EditNote(r.Note, func(t string) string {
		return memory.SetBlock(memory.AddToList(t, "repos", false, names...), memory.ReposStart, memory.ReposEnd, lines)
	})
}

// ── worktrees ───────────────────────────────────────────────────────────────

// worktree says what addWorktree makes: repo's worktree in the task folder, on branch (made from the ticket, the
// slug and the variant when empty), from base (origin's default when empty).
type worktree struct {
	Ticket, Slug, Repo, Base, Variant, Branch string
}

// addWorktree adds a repository to a task: a worktree on the task's branch, or a link to the worktree that has the
// branch checked out already; then the bootstrap script. Ported from add_worktree (dotfiles bin/task).
func (e *env) addWorktree(i int, r store.Ref, w worktree) error {
	v := lifeVCS(e)
	main := e.mainClone(i, w.Repo)
	if !store.IsRepo(main) {
		return fmt.Errorf("main repository not found: %s", main)
	}
	name := w.Repo
	if w.Variant != "" {
		name += "-" + w.Variant
	}
	path := filepath.Join(r.Dir, name)
	if store.Exists(path) {
		return fmt.Errorf("already exists: %s", path)
	}
	base := w.Base
	if base == "" {
		base = v.DefaultBase(main)
	}
	branch := w.Branch
	if branch == "" {
		branch = vcs.BranchName(e.prefix(i), w.Ticket, w.Slug, w.Variant)
	}
	if have := v.CheckedOut(main, branch); have != "" {
		if err := store.Link(have, path); err != nil {
			return err
		}
		e.info(fmt.Sprintf("%s: %s is already checked out at %s; the task gets a link to it", w.Repo, branch, e.tilde(have)))
		return nil
	}
	e.info(fmt.Sprintf("%s: %s (base %s)", w.Repo, branch, base))
	if err := v.Fetch(main, base); err != nil {
		e.warn("fetch of origin/" + base + " failed; using what is available locally")
	}
	if err := store.MkdirAll(r.Dir); err != nil {
		return err
	}
	var a vcs.Add
	switch {
	case v.HasLocal(main, branch):
		a = vcs.Add{Branch: branch}
	case v.Fetch(main, branch) == nil && v.HasRemote(main, branch):
		a = vcs.Add{Branch: branch, Start: "origin/" + branch, New: true, Track: true}
	default:
		a = vcs.Add{Branch: branch, Start: "origin/" + base, New: true}
	}
	if err := v.AddWorktree(main, path, a); err != nil {
		return err
	}
	_ = v.Bootstrap(e.Life.Bootstrap, path, e.errw) // its failures are its own: the worktree is there
	return nil
}

func (e *env) prefix(i int) string {
	if p := at(e.Life.Prefixes, i); p != "" {
		return p
	}
	return "feature"
}

func (e *env) tilde(p string) string {
	if h := e.Tracker.Home; h != "" && (p == h || strings.HasPrefix(p, h+"/")) {
		return "~" + p[len(h):]
	}
	return p
}

// ── epics ───────────────────────────────────────────────────────────────────

// epicShort is the epic's short name, else its label. Ported from epic_short (dotfiles task/epic.sh).
func (e *env) epicShort(id string) string {
	t, _ := store.ReadNote(e.st.EpicNote(id))
	if s := memory.FrontMatter(t, "short"); s != "" {
		return s
	}
	return e.epicLabel(id)
}

// epicByRef is the epic of space i whose note's ref is ref ("" when none). Ported from epic_find_by_ref.
func (e *env) epicByRef(i int, ref string) string {
	one := store.New(e.st.Roots[i:i+1], e.st.Vault(i))
	for _, n := range one.Epics() {
		if t, err := store.ReadNote(n); err == nil && memory.FrontMatter(t, "ref") == ref {
			return filepath.Base(filepath.Dir(n))
		}
	}
	return ""
}

// epicCreate makes an epic of space i (its note only when missing), then its CLAUDE.md and settings.json.
// Ported from epic_create (dotfiles task/epic.sh).
func (e *env) epicCreate(i int, id, source, ref, short, title string, quiet bool) error {
	dir, n := e.st.NewEpic(i, id)
	if err := store.MkdirAll(dir); err != nil {
		return err
	}
	if !store.Exists(n) {
		t, err := e.template("EPIC.md")
		if err != nil {
			return err
		}
		now := host.Now()
		text := render(t, "SOURCE", source, "REF", ref, "SHORT", short, "TITLE", strings.ReplaceAll(title, `"`, "'"),
			"DATE", now.Format("2006-01-02"), "NOW", now.Format("2006-01-02 15:04"))
		if filepath.Base(n) != "EPIC.md" { // in the vault the Tasks block is a Bases view (ADR 0008)
			text = memory.EpicWithView(text)
		}
		if _, err := store.CreateNote(n, text); err != nil {
			return err
		}
		if !quiet {
			e.info(fmt.Sprintf("epic created: %s (%s · %s)", id, short, title))
		}
	}
	md, err := e.epicClaude(n, short+" · "+title)
	if err != nil {
		return err
	}
	if err := store.WriteFile(filepath.Join(dir, "CLAUDE.md"), md); err != nil {
		return err
	}
	return e.writeSettings(dir)
}

// looseEpic is the epic of the tasks with no epic upstream. Ported from loose_epic (dotfiles task/epic.sh).
func (e *env) looseEpic(i int) (string, error) {
	return "0-loose", e.epicCreate(i, "0-loose", "local", "-", "Loose", "Tasks without an epic", true)
}

// refreshEpicBlock rewrites an epic's generated Tasks block from its tasks' notes; an epic without the block (in
// the vault: a Bases view) has nothing to rewrite. Ported from refresh_epic_block (dotfiles task/epic.sh).
func (e *env) refreshEpicBlock(root int, id string) {
	n := e.st.EpicNoteIn(root, id) // the epic of that space; two may share an id (each has its 0-loose)
	if n == "" {
		n = e.st.EpicNote(id)
	}
	text, err := store.ReadNote(n)
	if err != nil || !strings.Contains(text, memory.TasksStart) {
		return
	}
	i := e.st.RootOf(n)
	var lines []string
	for _, r := range store.New(e.st.Roots[i:i+1], e.st.Vault(i)).Tasks() {
		t, err := store.ReadNote(r.Note)
		if err != nil || memory.FrontMatter(t, "epic") != id {
			continue
		}
		st := memory.TaskStatus(t)
		switch st {
		case "ativa":
			st = "active"
		case "encerrada":
			st = "closed"
		}
		if memory.FrontMatter(t, "parked") != "" && st != "closed" {
			st += ", parked"
		}
		if x := memory.FrontMatter(t, "upstream_state"); x != "" {
			st += " (" + x + ")"
		}
		title := memory.FrontMatter(t, "upstream_title")
		if title == "" {
			title = memory.FrontMatter(t, "title")
		}
		l := "- `" + r.ID + "` " + st + " — " + title
		if next := cut(memory.SectionFirstLine(t, "Next step"), 110); next != "" {
			l += " — next: " + next
		}
		lines = append(lines, l)
	}
	if err := e.st.EditNote(n, func(t string) string {
		return memory.SetBlock(t, memory.TasksStart, memory.TasksEnd, lines)
	}); err != nil {
		e.warn(err.Error())
	}
}

// cut keeps the first n characters of s (cut -c1-n).
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// markDoneIfFinished: a task whose work item or issue is finished upstream gets the stage done (an older note
// without one: status done), and baton watch closes it when nothing can be lost (ADR 0015). was is the state the last sync
// saw: a task the user reopened stays open until upstream changes again. Ported from mark_done_if_finished (dotfiles task/epic.sh).
func (e *env) markDoneIfFinished(r store.Ref, was, state string) {
	switch state {
	case "Closed", "Done", "Removed", "closed", "CLOSED":
	default:
		return
	}
	text, err := store.ReadNote(r.Note)
	if err != nil || !memory.OpenTask(text) {
		return
	}
	if st, _ := e.st.State(r.NoteDir); was == state && cycle.Reopened(st) {
		return
	}
	edit := func(t string) string { return memory.SetTaskStage(t, "done") }
	if !memory.HasFrontMatterBlock(text) {
		edit = func(t string) string { return memory.SetFrontMatter(t, "status", "done") }
	}
	if err := e.st.EditNote(r.Note, edit); err != nil {
		e.warn(err.Error())
		return
	}
	e.logTask(r, "marked done: "+state+" upstream")
	if e.autoClose {
		if _, err := store.Mark(r.NoteDir, closePending); err != nil {
			e.warn(err.Error())
		}
	}
	e.warn(fmt.Sprintf("%s: %s upstream → stage done", r.ID, state))
}

// azLinkTask finds the Azure epic above the task's work item and links both (the loose epic when there is none):
// upstream state and title, the parent's label, the epic (created when missing). Ported from az_link_task.
func (e *env) azLinkTask(ctx context.Context, i int, r store.Ref) (string, error) {
	_, boards := lifeTrackers(e)
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return "", err
	}
	ticket := memory.FrontMatter(text, "ticket")
	if !tracker.IsWorkItem(ticket) {
		return "", errors.New("not a work item")
	}
	w, err := boards.WorkItem(ctx, ticket)
	if err != nil {
		e.warn(r.ID + ": work item " + ticket + " not readable in Azure")
		return "", err
	}
	if err := e.st.SetField(r.Note, "upstream_state", w.State); err != nil {
		return "", err
	}
	e.markDoneIfFinished(r, memory.FrontMatter(text, "upstream_state"), w.State)
	if err := e.st.SetField(r.Note, "upstream_title", quoted(w.Title)); err != nil {
		return "", err
	}
	epic, plabel, cur := "", "", w.Parent
	var top tracker.WorkItem
	for hops := 0; cur != "" && hops < 8; hops++ {
		p, err := boards.WorkItem(ctx, cur)
		if err != nil {
			break
		}
		if plabel == "" {
			plabel = cur + " " + p.Type + " · " + p.Title
		}
		if p.Type == "Epic" {
			epic, top = cur, p
			break
		}
		cur = p.Parent
	}
	if plabel != "" {
		if err := e.st.SetField(r.Note, "parent", quoted(plabel)); err != nil {
			return "", err
		}
	}
	var eid string
	if epic == "" {
		if eid, err = e.looseEpic(i); err != nil {
			return "", err
		}
	} else if eid = e.epicByRef(i, epic); eid == "" {
		short, title := splitTitle(top.Title)
		eid = epic + "-" + shortSlug(title)
		if err := e.epicCreate(i, eid, "azure", epic, short, title, false); err != nil {
			return "", err
		}
	}
	return eid, e.setEpic(r, eid)
}

// quoted is a front-matter value in double quotes (its own double quotes become single ones).
func quoted(s string) string { return `"` + strings.ReplaceAll(s, `"`, "'") + `"` }

var bracketRx = regexp.MustCompile(`^\[([^]]+)\]\s*(.*)$`)

// splitTitle splits an epic's title into its short name and the rest: "[RC16] Taxas" → "RC16", "Taxas"; without
// brackets, the first word and the whole title. Ported from split_title (dotfiles task/epic.sh).
func splitTitle(t string) (short, title string) {
	if m := bracketRx.FindStringSubmatch(t); m != nil {
		return m[1], m[2]
	}
	short, _, _ = strings.Cut(t, " ")
	return short, t
}

// shortSlug is a slug of at most 28 characters, cut at a word boundary. Ported from short_slug.
func shortSlug(t string) string {
	x := agent.Slugify(t)
	if len(x) <= 28 {
		return x
	}
	x = x[:29]
	if k := strings.LastIndex(x, "-"); k >= 0 {
		return x[:k]
	}
	return x
}

// ── finding tasks ───────────────────────────────────────────────────────────

// tasksIn lists the tasks of space i.
func (e *env) tasksIn(i int) []store.Ref {
	return store.New(e.st.Roots[i:i+1], e.st.Vault(i)).Tasks()
}

// taskByBranch is the task of space i that has a worktree on branch. Ported from find_task_by_branch.
func (e *env) taskByBranch(i int, branch string) (store.Ref, bool) {
	v := lifeVCS(e)
	for _, r := range e.tasksIn(i) {
		for _, n := range store.Repos(r.Dir) {
			if v.Branch(filepath.Join(r.Dir, n)) == branch {
				return r, true
			}
		}
	}
	return store.Ref{}, false
}

// taskByTicket is the task of space i with that ticket; with repo, only one that has that repository's folder
// (tasks made before tickets were owner/repo#n kept only the number). Ported from find_task_by_ticket.
func (e *env) taskByTicket(i int, ticket, repo string) (store.Ref, bool) {
	for _, r := range e.tasksIn(i) {
		t, err := store.ReadNote(r.Note)
		if err != nil || memory.FrontMatter(t, "ticket") != ticket {
			continue
		}
		if repo != "" && !store.IsRepo(filepath.Join(r.Dir, repo)) {
			continue
		}
		return r, true
	}
	return store.Ref{}, false
}

// taskByPrefix is the first task of space i whose id starts with prefix (find -name "<prefix>*").
func (e *env) taskByPrefix(i int, prefix string) (store.Ref, bool) {
	for _, r := range e.tasksIn(i) {
		if strings.HasPrefix(r.ID, prefix) {
			return r, true
		}
	}
	return store.Ref{}, false
}
