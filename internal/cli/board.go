package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/boardview"
)

func init() {
	register(Command{Name: "board", Usage: "board [epic] [--json|--once] [--interval S] [--defer-autopark]",
		Summary: "the live board of an epic: columns from Azure/GitHub, keys h/l j/k enter u p c a r ? q", Run: runBoard})
}

// actions is what the screens act through: this binary.
func (e *env) actions() tui.Actions { return e.actionsWith() }

// epicLabel is "short · title" from the epic's note. Ported from epic_label (dotfiles task/epic.sh).
func (e *env) epicLabel(id string) string {
	text, _ := store.ReadNote(e.st.EpicNote(id))
	return memory.FrontMatter(text, "short") + " · " + memory.FrontMatter(text, "title")
}

// epicHere is the epic of the working folder (<root>/_epics/<id>/…), "" outside one.
func (e *env) epicHere() string {
	_, rest, ok := strings.Cut(filepath.ToSlash(e.cwd), "/_epics/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

// account is the account cue of an epic's space: personal, else the work account's name.
func (e *env) account(epic string) string {
	i, _, _ := e.st.Epic(epic)
	if e.space(i) == "personal" {
		return "personal"
	}
	return e.UI.WorkName
}

// autoparker runs the auto-park of an epic (every epic when "") for the board and the hub pane, through the
// screens' actions (this binary). It skips while the all-epics stamp is fresh (baton watch or the hub popup did every epic) or, for one epic,
// while that epic's own stamp is, unless forced (a). It touches only the stamp of what it runs: an epic's run must
// not make the watch skip the other epics for a period.
func (e *env) autoparker(epic string) func(ctx context.Context, force bool) string {
	all := filepath.Join(e.Watch.Cache, "autopark.stamp")
	mine := all
	if epic != "" {
		mine = filepath.Join(e.Watch.Cache, "autopark-"+epic+".stamp")
	}
	every := time.Duration(e.Watch.AutoparkEvery) * time.Second
	fresh := func(stamp string) bool {
		m := store.MTime(stamp)
		return m > 0 && host.Now().Sub(time.Unix(m, 0)) < every
	}
	act := e.actions()
	return func(ctx context.Context, force bool) string {
		if !force && (fresh(all) || fresh(mine)) {
			return ""
		}
		host.Touch(mine, host.Now())
		args := []string{"autopark"}
		if epic != "" {
			args = append(args, epic)
		}
		out, _ := act.Run(ctx, args...)
		last := ""
		for _, l := range strings.Split(tui.Strip(out), "\n") {
			if strings.Contains(l, "parked") || strings.Contains(l, "kept") {
				last = l
			}
		}
		return last
	}
}

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
		return n
	}
	return def
}

// runBoard is `board`. Ported from cmd_board (dotfiles task/board.sh); --restart stays in the bash (it drives a
// herdr pane) until Phase 5c.
func runBoard(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	usage := "board [epic] [--json|--once] [--interval S] [--defer-autopark]"
	want, asJSON, once, deferAuto := "", false, false, false
	interval := e.UI.BoardInterval
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--json":
			asJSON = true
		case "--once":
			once = true
		case "--defer-autopark":
			deferAuto = true
		case "--restart": // the bash's board_restart: the hub pane replaced the epic's board pane
			return fmt.Errorf("board --restart is retired: the epic's board pane became the hub pane (%s epic open <epic> brings it up)", e.Prog)
		case "--interval":
			if i+1 >= len(args) {
				return e.usage(usage)
			}
			i++
			interval = atoiOr(args[i], interval)
		default:
			if strings.HasPrefix(a, "-") {
				return e.usage(usage)
			}
			want = a
		}
	}
	if want == "" {
		want = e.epicHere()
	}
	title, acct := "all epics", ""
	if want != "" {
		_, id, ok := e.st.Epic(want)
		if !ok {
			return fmt.Errorf("epic not found: %s (%s epic list)", want, e.Prog)
		}
		want, title, acct = id, e.epicLabel(id), e.account(id)
	}
	if e.Tracker.PRCacheTTL < 0 { // the board reads the PR state cached 5 min, so gh is not called per refresh
		e.Tracker.PRCacheTTL = 300
	}
	load := func(_ context.Context, prs bool) ([]board.StatusRow, error) {
		rows, _, err := e.statusRows(want, true, prs)
		if prs {
			e.withPRs(rows)
		}
		return rows, err
	}
	if asJSON {
		rows, err := load(context.Background(), true)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, boardview.JSON(rows))
		return err
	}
	cols, lines := atoiOr(host.Getenv("BOARD_COLS"), 0), atoiOr(host.Getenv("BOARD_LINES"), 0)
	cycleTag := host.Getenv("BOARD_CYCLE_TAG") == "1"
	if once {
		rows, err := load(context.Background(), true)
		if err != nil {
			return err
		}
		if cols == 0 {
			cols = atoiOr(host.Getenv("COLUMNS"), 120)
		}
		if lines == 0 {
			lines = atoiOr(host.Getenv("LINES"), 40)
		}
		f := boardview.Frame(boardview.Prepare(rows, cycleTag), boardview.Opts{Title: title, Account: acct,
			Clock: host.Now().Format("15:04"), WIP: e.UI.WIPLimit, Cols: cols, Lines: lines})
		_, err = fmt.Fprintln(out, strings.ReplaceAll(f, tui.EL, ""))
		return err
	}
	m := &boardview.Model{Load: load, Act: e.actions(), Autopark: e.autoparker(want), Title: title, Account: acct,
		WIP: e.UI.WIPLimit, Interval: time.Duration(interval) * time.Second,
		Every: time.Duration(e.Watch.AutoparkEvery) * time.Second, Cols: max(cols, 80), Lines: max(lines, 24),
		Fixed: cols > 0 && lines > 0, Cycle: cycleTag, Now: host.Now}
	if deferAuto {
		m.LastAuto = host.Now()
	}
	if t := host.Getenv("BOARD_TRACE"); t != "" {
		m.Trace = func(s string) { host.Append(t, s) }
	}
	return e.screen(m, "board needs a terminal (use --once or --json)")
}

// screen runs a live screen; without a terminal it says so (what: "board needs a terminal (use --once…)").
func (e *env) screen(m tea.Model, what string) error {
	if _, err := host.Screen(m); err != nil {
		if errors.Is(err, errNoTerminal) {
			return fmt.Errorf("%s %s", e.Prog, what)
		}
		return err
	}
	return nil
}
