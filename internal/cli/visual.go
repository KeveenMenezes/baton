package cli

import (
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tui"
)

func init() {
	register(Command{Name: "visual", Usage: "visual trail [dir]",
		Summary: "the herdr tab bar's cycle trail of the task of dir and the ⚑ count (visual sync stays in the bash task)",
		Run:     runVisual})
}

// runVisual is `visual trail`. Ported from visual_trail (dotfiles task/visual.sh); sync and report stay in the bash
// task until Phase 5c (they rename and group workspaces).
func runVisual(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) < 1 || args[0] != "trail" || len(args) > 2 {
		return e.usage("visual trail [dir]")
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
		if s := memory.FrontMatter(txt, "status"); err == nil && (s == "active" || s == "ativa") {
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
