package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
)

// The maintenance of the bash task that doctor absorbs (Phase 5a): compact-memory and migrate-stage.

// doctorCompact rotates the Log of every task and epic note (or of the ones named) into its log file, skipping the
// notes whose agents are working or blocked unless includeBusy. Ported from cmd_compact_memory (dotfiles bin/task).
func doctorCompact(e *env, out io.Writer, args []string) error {
	dry, includeBusy := false, false
	var files []string
	for _, a := range args {
		switch a {
		case "--dry-run":
			dry = true
		case "--include-busy":
			includeBusy = true
		default:
			if strings.HasPrefix(a, "-") {
				return e.usage(doctorUsage)
			}
			n, err := e.st.Note(a, e.cwd)
			if err != nil {
				return err
			}
			files = append(files, n)
		}
	}
	if len(files) == 0 {
		files = e.st.Notes()
	}
	snap, _ := e.muxOf(e.errw).Snapshot(context.Background())
	var ta, tb, n int
	var skipped []string
	fmt.Fprintf(out, "%-8s %-8s %5s  %s\n", "before", "after", "moved", "file")
	for _, f := range files {
		if b := noteBusy(f, snap); len(b) > 0 && !includeBusy {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", tilde(f), strings.Join(b, ",")))
			continue
		}
		r, err := e.st.Rotate(f, e.LogKeep, dry)
		if err != nil {
			return err
		}
		ta, tb, n = ta+r.Before, tb+r.After, n+r.Moved
		fmt.Fprintf(out, "%6.1fK  %6.1fK  %5d  %s\n", float64(r.Before)/1024, float64(r.After)/1024, r.Moved, tilde(f))
	}
	tail := ""
	if dry {
		tail = " — dry run: " + prog() + " doctor compact-memory to apply"
	}
	fmt.Fprintf(out, "%6.1fK  %6.1fK  %5d  total (%d files)%s\n", float64(ta)/1024, float64(tb)/1024, n, len(files), tail)
	if len(skipped) > 0 {
		e.warn("skipped (agent working or blocked; run again later or name it with --include-busy):")
		for _, s := range skipped {
			fmt.Fprintln(e.errw, "  "+s)
		}
	}
	return nil
}

// noteBusy is "role status" of the note's session_* agents that are working or blocked. Ported from mem_busy.
func noteBusy(note string, snap mux.Snapshot) []string {
	text, err := store.ReadNote(note)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range []string{"implementer", "reviewer", "tester", "controller"} {
		u := memory.FrontMatter(text, "session_"+r)
		if u == "" {
			continue
		}
		for _, a := range snap.Agents {
			if a.Session == u {
				if mux.Busy(a.Status) {
					out = append(out, r+" "+a.Status)
				}
				break
			}
		}
	}
	return out
}

func tilde(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && strings.HasPrefix(p, h+"/") {
		return "~" + p[len(h):]
	}
	return p
}

// doctorMigrateStage gives the active tasks without a state an empty one (stage not set): the stage is never
// derived from upstream. Dry run unless apply. Ported from cmd_migrate_stage (dotfiles task/cycle.sh); its
// one-time rewrites (--to-3, --lang-en, --unset-inferred) were done before the bash was retired and only say so
// (baton reads the older stage names as they are).
func doctorMigrateStage(e *env, out io.Writer, args []string) error {
	want, apply, asJSON := "", false, false
	for _, a := range args {
		switch a {
		case "--apply":
			apply = true
		case "--dry-run":
			apply = false
		case "--json":
			asJSON = true
		case "--to-3", "--lang-en", "--unset-inferred":
			return fmt.Errorf("migrate-stage %s is retired: the one-time rewrite of the stages was done (2026) before the bash task went", a)
		default:
			if strings.HasPrefix(a, "-") {
				return e.usage(doctorUsage)
			}
			_, id, ok := e.st.Epic(a)
			if !ok {
				return fmt.Errorf("epic not found: %s", a)
			}
			want = id
		}
	}
	type row struct {
		ID    string  `json:"id"`
		Epic  string  `json:"epic"`
		Stage *string `json:"stage"`
	}
	rows := []row{}
	for _, r := range e.st.Tasks() {
		text, err := store.ReadNote(note(r))
		if err != nil {
			continue
		}
		if s := memory.TaskStatus(text); s != "active" && s != "ativa" {
			continue
		}
		ep := memory.FrontMatter(text, "epic")
		if want != "" && ep != want || store.HasState(r.NoteDir) {
			continue
		}
		rows = append(rows, row{ID: r.ID, Epic: ep})
		if apply {
			if _, err := e.st.UpdateState(r.NoteDir, func(st model.State) (model.State, []string, error) {
				return st, nil, nil
			}); err != nil {
				return err
			}
		}
	}
	if asJSON {
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(b))
		return err
	}
	if len(rows) == 0 {
		e.info("every active task already has a state")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0) // the bash's column -t
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\tstage not set\n", r.Epic, r.ID)
	}
	_ = tw.Flush()
	if apply {
		e.info("empty states written (.task/state.json): set each stage with task stage <id> <stage>")
	} else {
		e.info("dry run: nothing written (" + prog() + " doctor migrate-stage --apply)")
	}
	return nil
}
