package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
)

// doctor: repairs and migrations of the folders on disk. migrate: the notes out of the code folders into the vault
// (ADR 0007) and into the front matter of ADR 0008; vault: the vault's generated Bases views (ADR 0008); hooks: the
// folders' .claude/settings.json; roles: where each role and template comes from; relayout: an epic's tasks moved to
// the current screen layout.

const doctorUsage = "doctor migrate [<id>…|--all] [--yes] [--include-idle] | doctor vault [--yes] | " +
	"doctor hooks [--yes] | doctor roles | doctor relayout <epic> [--yes] | " +
	"doctor compact-memory [--dry-run] [--include-busy] [id…] | doctor migrate-stage [epic] [--yes] [--json] | " +
	"doctor panels <id|.>"

func init() {
	register(Command{Name: "doctor", Usage: doctorUsage,
		Summary: "migrate: notes into the vault and its front matter (ADR 0007, 0008); vault: its Bases views; " +
			"hooks: every folder's .claude/settings.json; relayout: an epic's tasks to the current screen layout " +
			"(dry runs unless --yes); roles: where each role and template comes from; compact-memory: every Log into " +
			"its log file; migrate-stage: an empty state for active tasks without one; panels: rearrange a task's panels",
		Run: runDoctor})
}

func runDoctor(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	sub, rest := value(args, 0), tail(args, 1)
	switch sub { // the ones with flags of their own
	case "compact-memory":
		return doctorCompact(e, out, rest)
	case "migrate-stage":
		return doctorMigrateStage(e, out, rest)
	case "panels", "roles":
		if rest, err = e.parse(doctorUsage, rest, 1, nil); err != nil {
			return err
		}
		if sub == "panels" && len(rest) == 1 {
			return runPanels([]string{rest[0], "--rearrange"}, out, errw)
		}
		if sub == "roles" && len(rest) == 0 {
			return doctorRoles(e, out)
		}
		return e.usage(doctorUsage)
	case "hooks", "vault", "relayout", "migrate":
	default:
		return e.usage(doctorUsage)
	}
	var all, idle bool
	o := opts{}
	if sub == "migrate" {
		o = opts{"--include-idle": &idle, "--all": &all}
	}
	apply, ids, err := e.parseApply(doctorUsage, rest, -1, o)
	if err != nil {
		return err
	}
	switch n := len(ids); {
	case sub == "hooks" && n == 0:
		return doctorHooks(e, out, apply)
	case sub == "vault" && n == 0:
		return doctorVault(e, out, apply)
	case sub == "relayout" && n == 1:
		return e.relayout(out, ids[0], apply)
	case sub != "migrate" || all == (n > 0):
		return e.usage(doctorUsage)
	}
	var plans []store.Migration
	if all {
		ps, err := e.st.PlanAll()
		if err != nil {
			return err
		}
		plans = ps
	} else {
		for _, id := range ids {
			ps, err := e.st.PlanEach(id)
			if err != nil {
				return err
			}
			plans = append(plans, ps...)
		}
	}
	n := map[string]int{} // an id two spaces share: its label names the folder
	for _, m := range plans {
		n[m.Kind+" "+m.ID]++
	}
	snap, serr := e.muxOf(io.Discard).Snapshot(context.Background())
	var left, restart []string
	for _, m := range plans {
		label := m.Kind + " " + m.ID
		if n[label] > 1 {
			label += " (" + e.shown(m.Dir) + ")"
		}
		switch {
		case m.Done && all:
			continue // --all: only what has something to do
		case m.Done:
			fmt.Fprintf(out, "%s: already in the vault, in the current format\n", label)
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
	if err := doctorVault(e, out, apply); err != nil && !errors.Is(err, errNoVaults) {
		return err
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

var errNoVaults = errors.New("no notes vault for these spaces (config.toml notes, or BATON_NOTES)")

// doctorVault shows (and with apply writes) the files baton keeps in each vault: bases/tasks.base.
func doctorVault(e *env, out io.Writer, apply bool) error {
	files := e.st.VaultFiles()
	if len(files) == 0 {
		return errNoVaults
	}
	for _, g := range files {
		switch {
		case g.Fresh:
			fmt.Fprintf(out, "vault: %s is up to date\n", e.shown(g.Path))
		case !apply:
			fmt.Fprintf(out, "vault: write %s\n", e.shown(g.Path))
		default:
			if err := g.Write(); err != nil {
				return err
			}
			e.info("vault: wrote " + e.shown(g.Path))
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
