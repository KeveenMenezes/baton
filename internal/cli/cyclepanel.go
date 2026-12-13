package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tui/bashtask"
	"github.com/KeveenMenezes/baton/internal/tui/cyclepanel"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
)

func init() {
	register(Command{Name: "cycle", Usage: "cycle <id|.> [--watch] | --history [--json]",
		Summary: "the cycle panel of a task (keys y k g p s c a r ? q), or its stage history with the time per stage",
		Run:     runCycle})
}

// accountOf is the account cue of a task's space: personal, else the work account's name.
func (e *env) accountOf(r store.Ref) string {
	if e.spaceOf(r.Dir) == "personal" {
		return "personal"
	}
	return e.UI.WorkName
}

// cycleData reads what the cycle panel shows of a task; an unreadable file counts as empty, as in the bash.
func (e *env) cycleData(r store.Ref) cyclepanel.Data {
	dir := r.NoteDir
	d := cyclepanel.Data{ID: r.ID, Account: e.accountOf(r)}
	d.State, _ = e.st.State(dir)
	d.Acc, _ = e.st.Acceptance(dir)
	d.Rev, _ = e.st.Review(dir)
	d.HasRev = nonEmpty(store.Path(dir, "review.json"))
	d.Map, _ = e.st.Map(dir)
	d.HasMap = nonEmpty(store.Path(dir, "map.json"))
	rd := store.PRRound(dir)
	d.PR = cyclepanel.PR{Present: rd.Present, NewComments: rd.NewComments, Merged: rd.Merged, Stale: rd.Stale, StaleSince: rd.At}
	d.Drafts, d.Replies, d.Nudge = store.Drafts(dir)
	text, _ := store.ReadNote(r.Note)
	d.Next = cyclepanel.NextStep(text)
	return d
}

func nonEmpty(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Size() > 0
}

// cycleSig changes when the panel can change: its files and the drafts (no clock: the panel shows "since HH:MM").
// Ported from cycle_sig (dotfiles task/cycle.sh).
func cycleSig(r store.Ref) string {
	var b strings.Builder
	for _, p := range []string{store.Path(r.NoteDir, "state.json"), r.Note, store.Path(r.NoteDir, "acceptance.json"),
		store.Path(r.NoteDir, "map.json"), store.Path(r.NoteDir, "pr.json"), store.Path(r.NoteDir, "pr-seen.json")} {
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%d.%d ", fi.ModTime().UnixNano(), fi.Size())
		} else {
			b.WriteString("- ")
		}
	}
	lines, _, _ := store.Drafts(r.NoteDir)
	b.WriteString(strings.Join(lines, ","))
	return b.String()
}

// runCycle is `cycle`. Ported from cmd_cycle (dotfiles task/cycle.sh): the panel (--watch), the frame once (no
// flag) and the history (loop.py). --json of the state, --key and --tick stay in the bash until Phase 5a.
func runCycle(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	usage := "cycle <id|.> [--watch] | --history [--json]"
	id, watch, hist, asJSON := "", false, false, false
	for _, a := range args {
		switch a {
		case "--watch":
			watch = true
		case "--history":
			hist = true
		case "--json":
			asJSON = true
		default:
			if strings.HasPrefix(a, "-") || id != "" {
				return e.usage(usage)
			}
			id = a
		}
	}
	if asJSON && !hist || watch && hist {
		return e.usage(usage)
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	if hist {
		st, _ := e.st.State(r.NoteDir)
		if asJSON {
			_, err = fmt.Fprintln(out, cycle.HistoryJSON(st, host.Now().Unix()))
			return err
		}
		_, err = io.WriteString(out, cycle.HistoryText(st, host.Now().Unix()))
		return err
	}
	frame := func(cols, _ int) string {
		return cyclepanel.Frame(e.cycleData(r), cols, cyclepanel.Opts{Now: host.Now()})
	}
	cols, lines := atoiOr(host.Getenv("BOARD_COLS"), 0), atoiOr(host.Getenv("BOARD_LINES"), 0)
	fixed := cols > 0 && lines > 0
	if cols == 0 {
		cols = atoiOr(host.Getenv("COLUMNS"), 80)
	}
	if lines == 0 {
		lines = atoiOr(host.Getenv("LINES"), 24)
	}
	if !watch {
		_, err = fmt.Fprintln(out, frame(cols, lines))
		return err
	}
	act := bashtask.Task{Bin: e.taskBin(), Env: append(host.Environ(), "TASK_STAGE_BY=user"), Dir: e.cwd}
	keys := &cyclepanel.Keys{ID: r.ID, Load: func() cyclepanel.Data { return e.cycleData(r) }, Act: act, Now: host.Now}
	m := &panel.Model{Sig: func() string { return cycleSig(r) }, Frame: frame, Key: keys.Key, Cols: cols,
		Lines: lines, Fixed: fixed}
	if t := host.Getenv("PANEL_TRACE"); t != "" {
		m.Trace = func(s string) { host.Append(t, s) }
	}
	return e.screen(m, "this panel needs a terminal")
}
