package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/screen"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tui"
)

func init() {
	register(Command{Name: "visual", Usage: visualUsage,
		Summary: "the sidebar: re-report every live workspace's stage and group WIP (sync, --names also renames and regroups), one task's tokens (report), the tab bar's trail",
		Run:     runVisual})
}

const visualUsage = "visual sync [--dry-run] [--names] | report <id> | trail [dir]"

// runVisual is `visual sync|report|trail`. Ported from cmd_visual (dotfiles task/visual.sh).
func runVisual(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if value(args, 0) == "sync" {
		return e.visualSync(args[1:])
	}
	if args, err = e.parse(visualUsage, args, 2, nil); err != nil {
		return err
	}
	switch {
	case len(args) == 2 && args[0] == "report":
		r, err := e.task(args[1])
		if err != nil {
			return err
		}
		e.screenOf().Relabel(context.Background(), e.screenTask(r))
		return nil
	case len(args) < 1 || args[0] != "trail" || len(args) > 2:
		return e.usage(visualUsage)
	}
	dir := e.cwd
	if len(args) == 2 {
		dir = args[1]
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(e.cwd, dir)
		}
	}
	in, stage := false, model.StageNone
	if r, err := e.st.Task(".", dir); err == nil {
		in = true
		st, _ := e.st.State(r.NoteDir)
		switch s := cycle.Normalize(string(st.Stage)); s {
		case model.StageBuild, model.StageCheck, model.StageShip, model.StagePaused:
			stage = s
		}
	}
	_, err = io.WriteString(out, tui.Trail(in, stage, e.flags()))
	return err
}

// visualSync re-reports every live task workspace and epic group; --names also moves them to the standard names and
// groups; --dry-run says what it would do. Ported from visual_sync (dotfiles task/visual.sh).
func (e *env) visualSync(args []string) error {
	dry, names := false, false
	if _, err := e.parse(visualUsage, args, 0, opts{"--dry-run": &dry, "--names": &names}); err != nil {
		return err
	}
	ctx, s := context.Background(), e.screenOf()
	var tasks []screen.Task
	for _, r := range e.st.Tasks() {
		tasks = append(tasks, e.screenTask(r))
	}
	var epics []screen.Epic
	for _, ep := range e.allEpics() {
		if ep.ID != "" {
			epics = append(epics, ep)
		}
	}
	plan, err := s.VisualPlan(ctx, tasks, epics)
	if mux.IsHeadless(s.Mux) || err != nil {
		if dry {
			e.info("no screen (mux " + e.Mux + "): nothing to sync")
		}
		return nil
	}
	if dry {
		for _, l := range s.VisualDry(ctx, plan, epics) {
			fmt.Fprintln(e.out, l)
		}
		e.info("\nDry run. Metadata only: " + e.Prog + " visual sync · names and groups too: " + e.Prog + " visual sync --names")
		return nil
	}
	n := s.VisualSync(ctx, plan, epics, names)
	if names {
		e.info(fmt.Sprintf("visual sync: %d workspace(s) renamed; metadata reported", n))
	}
	return nil
}

// flags is the ⚑ count: agents blocked in a task or epic folder (one under a root) and the active tasks with a
// proposal waiting for the user.
func (e *env) flags() int {
	n := blockedUnder(e.snapshotMux().Agents, e.st.Roots)
	for _, r := range e.st.Tasks() {
		if !store.HasState(r.NoteDir) {
			continue
		}
		if st, err := e.st.State(r.NoteDir); err != nil || st.Ready == nil {
			continue
		}
		txt, err := store.ReadNote(r.Note)
		if err == nil && memory.OpenTask(txt) {
			n++
		}
	}
	return n
}

func blockedUnder(agents []mux.Agent, roots []string) int {
	n := 0
	for _, a := range agents {
		if a.Status != string(mux.StatusBlocked) {
			continue
		}
		for _, r := range roots {
			if r != "" && strings.HasPrefix(a.Cwd, r+"/") {
				n++
				break
			}
		}
	}
	return n
}
