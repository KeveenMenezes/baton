package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
)

// doctor: repairs and migrations of the folders on disk. Today one: migrate, the notes out of the code folders into
// the vault (ADR 0007).

const doctorUsage = "doctor migrate [<id>…|--all] [--apply] [--include-idle]"

func init() {
	register(Command{Name: "doctor", Usage: doctorUsage,
		Summary: "migrate: move task and epic notes into the vault (a dry run unless --apply; ADR 0007)", Run: runDoctor})
}

func runDoctor(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] != "migrate" {
		return e.usage(doctorUsage)
	}
	var ids []string
	apply, all, idle := false, false, false
	for _, a := range args[1:] {
		switch a {
		case "--apply":
			apply = true
		case "--include-idle":
			idle = true
		case "--all":
			all = true
		default:
			if strings.HasPrefix(a, "-") {
				return e.usage(doctorUsage)
			}
			ids = append(ids, a)
		}
	}
	if all == (len(ids) > 0) {
		return e.usage(doctorUsage)
	}
	var plans []store.Migration
	if all {
		tasks, epics := e.st.Pending()
		for _, id := range epics {
			m, err := e.st.PlanEpic(id)
			if err != nil {
				return err
			}
			plans = append(plans, m)
		}
		for _, id := range tasks {
			m, err := e.st.PlanTask(id)
			if err != nil {
				return err
			}
			plans = append(plans, m)
		}
	} else {
		for _, id := range ids {
			m, err := e.st.PlanTask(id)
			if err != nil && strings.HasPrefix(err.Error(), "task not found") {
				m, err = e.st.PlanEpic(id)
				if err != nil && strings.HasPrefix(err.Error(), "epic not found") {
					err = fmt.Errorf("no task or epic %s", id)
				}
			}
			if err != nil {
				return err
			}
			plans = append(plans, m)
		}
	}
	snap, serr := e.muxOf().Snapshot(context.Background())
	var left, restart []string
	for _, m := range plans {
		label := m.Kind + " " + m.ID
		switch {
		case m.Done:
			fmt.Fprintf(out, "%s: already in the vault\n", label)
			continue
		case m.Conflict != "":
			fmt.Fprintf(out, "%s: left as it is: %s\n", label, m.Conflict)
			left = append(left, m.ID)
			continue
		}
		busy, live := liveAgents(snap, m)
		if len(busy) > 0 {
			fmt.Fprintf(out, "%s: left as it is: %s (migrate it once the agent is idle)\n", label, strings.Join(busy, ", "))
			left = append(left, m.ID)
			continue
		}
		if len(live) > 0 && !idle {
			// a live idle session keeps the old note in its context and would edit it there, its edit lost under the
			// vault's copy: refused unless --include-idle (then those sessions are listed to restart)
			fmt.Fprintf(out, "%s: left as it is: %s (its session holds the old note: quit it, or --include-idle and restart it right after)\n",
				label, strings.Join(live, ", "))
			left = append(left, m.ID)
			continue
		}
		if apply && serr != nil {
			fmt.Fprintf(out, "%s: left as it is: the multiplexer could not be read (%v), so a working agent cannot be ruled out\n", label, serr)
			left = append(left, m.ID)
			continue
		}
		fmt.Fprintf(out, "%s: %d step(s) → %s\n", label, len(m.Moves), e.shown(m.NoteDir))
		for _, mv := range m.Moves {
			if mv.To == "" {
				fmt.Fprintf(out, "  rewrite %-8s %s\n", mv.What, e.shown(mv.From))
			} else {
				fmt.Fprintf(out, "  move    %-8s %s → %s\n", mv.What, e.shown(mv.From), e.shown(mv.To))
			}
		}
		if !apply {
			continue
		}
		if err := e.st.Migrate(m); err != nil {
			e.warn(err.Error())
			left = append(left, m.ID)
			continue
		}
		note := filepath.Join(m.NoteDir, m.ID+".md")
		if err := e.st.Log(note, "notes moved to the vault ("+e.shown(m.NoteDir)+"); the code stays in "+e.shown(m.Dir), host.Now(), e.LogKeep); err != nil {
			e.warn("could not write the log of " + note + ": " + err.Error())
		}
		e.info(label + ": migrated")
		restart = append(restart, live...)
	}
	if len(restart) > 0 {
		fmt.Fprintf(out, "restart these sessions now (they still hold the old note): %s\n", strings.Join(restart, ", "))
	}
	if !apply {
		fmt.Fprintln(out, "dry run: nothing changed (--apply to migrate)")
	}
	if len(left) > 0 {
		fmt.Fprintf(out, "left as they are: %s\n", strings.Join(left, " "))
		if apply {
			return exitCode(1)
		}
	}
	return nil
}

// liveAgents names the agents in the migration's folders: busy, working or waiting on the user; live, any other
// agent the multiplexer shows (idle, done…), whose session still holds the old note.
func liveAgents(s mux.Snapshot, m store.Migration) (busy, live []string) {
	for _, a := range s.Agents {
		if a.Cwd == "" || a.Status == "" {
			continue
		}
		for _, d := range []string{m.Dir, m.NoteDir} {
			if a.Cwd == d || strings.HasPrefix(a.Cwd, d+"/") {
				name := a.Name
				if name == "" {
					name = a.PaneID
				}
				if mux.Busy(a.Status) {
					busy = append(busy, fmt.Sprintf("%s is %s", name, a.Status))
				} else {
					live = append(live, fmt.Sprintf("%s is %s", name, a.Status))
				}
				break
			}
		}
	}
	return busy, live
}
