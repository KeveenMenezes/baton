package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker/prcache"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/bashtask"
	"github.com/KeveenMenezes/baton/internal/tui/cyclepanel"
	"github.com/KeveenMenezes/baton/internal/tui/hub"
)

const hubUsage = "hub [--pane <epic>] | --lines [--mode epic|column] [--closed] [--pr] | --preview <kind> <key> | --help-keys"

func init() {
	register(Command{Name: "hub", Usage: hubUsage,
		Summary: "the task hub: every task and epic, a preview and a key per action (--pane: an epic's control tab)",
		Run:     runHub})
	register(Command{Name: "pick", Usage: "pick", Summary: "the task hub (ctrl+a T t), as hub", Run: runHub})
}

// output runs a program off screen (zoxide, git), "" on a failure.
var output = func(dir, name string, args ...string) string {
	out, _ := bashtask.Output(context.Background(), dir, name, args...)
	return out
}

// hubEpics is every epic as epic_list --json gives them: id, label and whether its control workspace is up.
// Ported from epic_list (dotfiles task/epic.sh) with EPIC_WS_JQ (task/lib.sh).
func (e *env) hubEpics(snap mux.Snapshot) []hub.Epic {
	var out []hub.Epic
	for _, n := range e.st.Epics() {
		text, _ := store.ReadNote(n)
		label := memory.FrontMatter(text, "short") + " · " + memory.FrontMatter(text, "title")
		short := memory.FrontMatter(text, "short")
		if short == "" {
			short = label
		}
		ws := false
		for _, w := range snap.Workspaces {
			ws = ws || w.Label == label || (w.Label == "controller" && (w.Group == short || w.Group == label))
		}
		out = append(out, hub.Epic{ID: filepath.Base(filepath.Dir(n)), Label: label, Workspace: ws})
	}
	return out
}

// hubDirs is the folders' rows: the repositories of the hub's folders, then zoxide's.
func (e *env) hubDirs() []hub.Row {
	var projects []string
	for _, d := range e.UI.HubDirs {
		ents, _ := os.ReadDir(d)
		var names []string
		for _, en := range ents {
			if fi, err := os.Stat(filepath.Join(d, en.Name(), ".git")); err == nil && fi.IsDir() {
				names = append(names, en.Name())
			}
		}
		slices.SortStableFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
		for _, n := range names {
			projects = append(projects, filepath.Join(d, n))
		}
	}
	var zox []string
	for _, l := range strings.Split(output("", "zoxide", "query", "-l"), "\n") {
		if l != "" {
			zox = append(zox, l)
		}
	}
	return hub.Dirs(projects, zox, e.st.Roots, host.Getenv("HOME"))
}

// hubLoad reads the hub's rows; prs says how fresh the PR badges are.
func (e *env) hubLoad(only string, column, closed bool, prs hub.PRs) ([]hub.Row, []hub.Epic) {
	rows, _, _ := e.statusRows("", true, true)
	e.withPRsFrom(rows, hubCache(e.prCache(prTracker(e)), prs))
	epics := e.hubEpics(e.snapshotMux())
	out := hub.Rows(rows, hub.Opts{Column: column, Closed: closed, Only: only, Epics: epics})
	if !column && only == "" {
		out = append(out, e.hubDirs()...)
	}
	return out, epics
}

// hubCache is the PR cache of one hub load, a copy: the loads run in Bubble Tea's goroutines and ctrl-r's fresh
// read must not leave the later ones uncached. Ported from hub_reload's TASK_PR_CACHE_ONLY / TASK_PR_CACHE_TTL.
func hubCache(c prcache.Cache, prs hub.PRs) prcache.Cache {
	c.CacheOnly = prs == hub.CacheOnly
	switch prs {
	case hub.Cached:
		if c.TTL < 0 {
			c.TTL = 300
		}
	case hub.Fresh:
		c.TTL = 0
	}
	return c
}

// hubPreview is the preview of a row. Ported from hub_preview (task/hub.sh) and pick_preview (bin/task).
func (e *env) hubPreview(kind, key string, cols int) string {
	var b strings.Builder
	switch kind {
	case "task":
		r, err := e.task(key)
		if err != nil {
			return err.Error()
		}
		f := strings.Split(cyclepanel.Frame(e.cycleData(r), cols, cyclepanel.Opts{Now: host.Now()}), "\n")
		if len(f) > 24 {
			f = f[:24]
		}
		b.WriteString(strings.ReplaceAll(strings.Join(f, "\n"), tui.EL, "") + "\n")
		b.WriteString("\n" + tui.Bold + "PRs" + tui.Reset + "\n")
		_, _, prs := trackers(e)
		c := e.prCache(prs)
		c.CacheOnly = true
		repos := store.Repos(r.Dir)
		for _, wt := range repos {
			b.WriteString("  " + strings.TrimRight(c.Line(context.Background(), filepath.Join(r.Dir, wt)), "\n") + "\n")
		}
		if nonEmpty(store.Path(r.NoteDir, "map.json")) {
			if m, err := e.st.Map(r.NoteDir); err == nil {
				b.WriteString("\n" + tui.Bold + "map (work order)" + tui.Reset + "\n")
				ls := strings.Split(strings.TrimRight(norm(m).OrderText(), "\n"), "\n")
				for i, l := range ls {
					if i < 12 {
						b.WriteString("  " + l + "\n")
					}
				}
			}
		}
		b.WriteString("\n" + tui.Bold + "worktrees" + tui.Reset + "\n")
		for _, wt := range repos {
			p := filepath.Join(r.Dir, wt)
			br := strings.TrimSpace(output(p, "git", "branch", "--show-current"))
			n := 0
			for _, l := range strings.Split(output(p, "git", "status", "--porcelain"), "\n") {
				if l != "" {
					n++
				}
			}
			fmt.Fprintf(&b, "  %s%s%s %s  %d pending\n", tui.Cyan, wt, tui.Reset, br, n)
		}
	case "epic":
		_, id, ok := e.st.Epic(key)
		if !ok {
			return "epic not found: " + key
		}
		text, _ := store.ReadNote(e.st.EpicNote(id))
		n, in := 0, false
		for _, l := range strings.Split(text, "\n") {
			switch {
			case strings.HasPrefix(l, "## Goal"):
				in = true
				continue
			case strings.HasPrefix(l, "## "):
				in = false
			}
			if in && strings.TrimSpace(l) != "" && n < 8 {
				b.WriteString(l + "\n")
				n++
			}
		}
		b.WriteString("\n")
		rows, _, _ := e.statusRows(id, true, false)
		for _, c := range hub.Columns {
			var ids []string
			for _, r := range rows {
				if r.Column == c {
					ids = append(ids, r.ID)
				}
			}
			b.WriteString(tui.Bold + c + tui.Reset + "  " + strings.Join(ids, "  ") + "\n")
		}
	case "col":
		fmt.Fprintf(&b, "Tasks in the %s column (Azure / GitHub only; the cycle stage never moves a row).\n", key)
	case "new":
		prefix := host.Getenv("TASK_BRANCH_PREFIX")
		if prefix == "" {
			prefix = "feature"
		}
		fmt.Fprintf(&b, "Creates a task: ticket, title and repositories (worktree + branch %s/<ticket>/<slug>).\n", prefix)
	case "dir":
		if _, err := os.Stat(filepath.Join(key, ".git")); err == nil {
			b.WriteString(output(key, "git", "log", "--oneline", "--color=always", "-8") + "\n")
			st := strings.Split(output(key, "git", "-c", "color.status=always", "status", "-sb"), "\n")
			if len(st) > 15 {
				st = st[:15]
			}
			b.WriteString(strings.Join(st, "\n"))
		} else {
			b.WriteString(output(key, "ls"))
		}
	}
	return b.String()
}

// runHub is `hub` / `pick`. Ported from cmd_hub (task/hub.sh); --act and --toggle stay in the bash task (the
// actions run there until Phase 5a).
func runHub(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	pane := ""
	if len(args) > 0 {
		switch args[0] {
		case "--lines":
			column, closed, prs := false, false, hub.CacheOnly
			for i := 1; i < len(args); i++ {
				switch args[i] {
				case "--mode":
					if i+1 >= len(args) {
						return e.usage(hubUsage)
					}
					i++
					column = args[i] == "column"
				case "--closed":
					closed = true
				case "--pr":
					prs = hub.Cached
				default:
					return e.usage(hubUsage)
				}
			}
			rows, _ := e.hubLoad("", column, closed, prs)
			_, err := io.WriteString(out, hub.Text(rows))
			return err
		case "--preview":
			if len(args) != 3 {
				return e.usage(hubUsage)
			}
			_, err := io.WriteString(out, e.hubPreview(args[1], args[2], atoiOr(host.Getenv("FZF_PREVIEW_COLUMNS"), 80)))
			return err
		case "--help-keys":
			_, err := io.WriteString(out, hub.Help(atoiOr(host.Getenv("FZF_PREVIEW_COLUMNS"), atoiOr(host.Getenv("COLUMNS"), 80))))
			return err
		case "--pane":
			if len(args) != 2 {
				return e.usage(hubUsage)
			}
			_, id, ok := e.st.Epic(args[1])
			if !ok {
				return fmt.Errorf("epic not found: %s (%s epic list)", args[1], e.Prog)
			}
			pane = id
		default:
			return e.usage(hubUsage)
		}
	}
	act := bashtask.Task{Bin: e.taskBin(), Env: append(host.Environ(), "TASK_STAGE_BY=user"), Dir: e.cwd}
	cols, lines := atoiOr(host.Getenv("BOARD_COLS"), 0), atoiOr(host.Getenv("BOARD_LINES"), 0)
	m := &hub.Model{
		Load: func(_ context.Context, column, closed bool, prs hub.PRs) ([]hub.Row, []hub.Epic) {
			return e.hubLoad(pane, column, closed, prs)
		},
		Preview: func(_ context.Context, kind, key string, c, _ int) string { return e.hubPreview(kind, key, c) },
		Act:     act,
		Edit: func(id string) tea.ExecCommand {
			r, err := e.task(id)
			if err != nil {
				return act.Interactive("path", id)
			}
			return bashtask.Command(e.cwd, e.UI.Editor, r.Note)
		},
		Pane: pane, Cols: max(cols, 80), Lines: max(lines, 24), Fixed: cols > 0 && lines > 0,
	}
	m.Autopark = e.autoparker(pane) // the popup runs it once on start, as hub_autopark; the pane on its timer
	if pane != "" {
		m.Label = e.epicLabel(pane)
		m.Refresh = time.Duration(e.UI.HubRefresh) * time.Second
		m.Every = time.Duration(e.Watch.AutoparkEvery) * time.Second
	}
	if t := host.Getenv("PANEL_TRACE"); t != "" {
		m.Trace = func(s string) { host.Append(t, s) }
	}
	if err := e.screen(m, "hub needs a terminal (use --lines)"); err != nil {
		return err
	}
	if len(m.Become) > 0 { // enter, R, C, n, N: the command takes the terminal once the hub is gone
		return become(act.Interactive(m.Become...), out, errw)
	}
	return nil
}

// become runs c on the terminal the hub ran on, as the bash hub exec'ed it: the wizards (new-wizard, epic new) read
// their answers from it and open/agent write to it. Without this an exec.Cmd gets /dev/null for all three.
func become(c tea.ExecCommand, out, errw io.Writer) error {
	c.SetStdin(host.Stdin)
	c.SetStdout(out)
	c.SetStderr(errw)
	return c.Run()
}
