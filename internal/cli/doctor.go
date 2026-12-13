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

const doctorUsage = "doctor migrate [<id>…|--all] [--apply]"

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
	apply, all := false, false
	for _, a := range args[1:] {
		switch a {
		case "--apply":
			apply = true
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
	var left []string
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
		if busy := busyAgents(snap, m); busy != "" {
			fmt.Fprintf(out, "%s: left as it is: %s (migrate it once the agent is idle)\n", label, busy)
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

// busyAgents names the agents working or waiting on the user in the migration's folders ("" when none).
func busyAgents(s mux.Snapshot, m store.Migration) string {
	var out []string
	for _, a := range s.Agents {
		if !mux.Busy(a.Status) || a.Cwd == "" {
			continue
		}
		for _, d := range []string{m.Dir, m.NoteDir} {
			if a.Cwd == d || strings.HasPrefix(a.Cwd, d+"/") {
				name := a.Name
				if name == "" {
					name = a.PaneID
				}
				out = append(out, fmt.Sprintf("%s is %s", name, a.Status))
				break
			}
		}
	}
	return strings.Join(out, ", ")
}
