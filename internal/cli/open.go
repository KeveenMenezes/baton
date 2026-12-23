package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/screen"
	"github.com/KeveenMenezes/baton/internal/store"
)

// The task on screen: open, park, autopark, agent, bg, run-tab, panels (task-v2-lifecycle). The screen work is
// internal/screen's; these parse the arguments and print.

const openUsage = "open <id>|<folder> [--no-agent] [--no-focus]"

func init() {
	register(Command{Name: "open", Usage: openUsage,
		Summary: "the task on screen (its workspace or tab, the panels) with its implementer, unparked; or a folder's workspace", Run: runOpen})
	register(Command{Name: "park", Usage: "park <id> [--force] [--reason TEXT]",
		Summary: "closes the task's screen and keeps its sessions (open brings them back)", Run: runPark})
	register(Command{Name: "autopark", Usage: "autopark [epic…] [--dry-run]",
		Summary: "parks the open tasks done upstream or idle for TASK_PARK_HOURS (never a working agent)", Run: runAutopark})
	register(Command{Name: "agent", Usage: "agent <id> [implementer|reviewer|tester] [--focus]",
		Summary: "finds or starts a role's agent of the task (the same session)", Run: runAgent})
	register(Command{Name: "bg", Usage: "bg [id]",
		Summary: "the root pane of the task's bg tab (made when missing)", Run: runBg})
	register(Command{Name: "run-tab", Usage: "run-tab [id]",
		Summary: "the workspace and the label of the task's run tab, tab-separated", Run: runRunTab})
	register(Command{Name: "panels", Usage: "panels <id|.> [--rearrange]",
		Summary: "adds the cycle and map panels beside a live task's implementer", Run: runPanels})
}

func runOpen(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	o, id := openOpts{Agent: true, Focus: true}, ""
	for _, a := range args {
		switch a {
		case "--no-agent":
			o.Agent = false
		case "--no-focus":
			o.Focus = false
		default:
			id = a
		}
	}
	if id == "" {
		return e.usage(openUsage)
	}
	if strings.Contains(id, "/") { // a folder (the hub's rows): no task id has a slash
		return e.openFolder(id, o.Focus)
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	return e.openOnScreen(r, o)
}

// openFolder focuses the workspace named after a folder, made there when missing; a task's folder opens the task.
// Ported from hub_act's enter on a dir row (dotfiles task/hub.sh).
func (e *env) openFolder(dir string, focus bool) error {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(e.cwd, dir)
	}
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("no folder %s", dir)
	}
	if r, err := e.st.Task(".", dir); err == nil {
		return e.openOnScreen(r, openOpts{Agent: true, Focus: focus})
	}
	made, err := e.folderOnScreen(dir, focus)
	if errors.Is(err, errNotOnScreen) {
		e.info("no screen: the folder is " + dir)
		return nil
	}
	if err != nil {
		return err
	}
	if made {
		e.info("workspace created: " + filepath.Base(dir))
	} else {
		e.info("workspace: " + filepath.Base(dir))
	}
	return nil
}

func runPark(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	id, force, reason := "", false, "manual"
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--force":
			force = true
		case "--reason":
			if i+1 >= len(args) {
				return e.usage("park <id> [--force] [--reason TEXT]")
			}
			reason = args[i+1]
			i++
		default:
			id = args[i]
		}
	}
	if id == "" {
		return e.usage("park <id> [--force] [--reason TEXT]")
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	err = e.screenOf().Park(context.Background(), e.screenTask(r), reason, force)
	var ref screen.Refused
	if errors.As(err, &ref) {
		e.warn(ref.Msg)
		return exitCode(1)
	}
	return err
}

// epicIDs are the epics of every space. Ported from epic_ids (dotfiles task/epic.sh).

func runAutopark(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	dry, epics := false, []string{}
	for _, a := range args {
		if a == "--dry-run" || a == "-n" {
			dry = true
		} else {
			epics = append(epics, a)
		}
	}
	eps := e.allEpics() // every epic of every space (both 0-loose)
	if len(epics) > 0 {
		eps = nil
		for _, a := range epics {
			_, id, ok := e.st.Epic(a)
			if !ok {
				return fmt.Errorf("no epic %s", a)
			}
			eps = append(eps, e.epicOf(id))
		}
	}
	s := e.screenOf()
	for _, ep := range eps {
		lines, _ := s.Autopark(context.Background(), ep, dry)
		for _, l := range lines { // the dry run's list is the output asked for
			if _, err := fmt.Fprintln(out, l); err != nil {
				return err
			}
		}
	}
	return nil
}

// roleOf is a role from its alias. Ported from role_of (dotfiles task/epic.sh).
func roleOf(a string) (model.Role, error) {
	switch a {
	case "impl", "implementer":
		return model.RoleImplementer, nil
	case "test", "tester":
		return model.RoleTester, nil
	case "rev", "review", "reviewer":
		return model.RoleReviewer, nil
	case "ctl", "controller":
		return model.RoleController, nil
	}
	return "", fmt.Errorf("unknown role: %s (implementer, tester, reviewer; controller)", a)
}

func runAgent(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var pos []string
	focus := false
	for _, a := range args {
		if a == "--focus" {
			focus = true
		} else {
			pos = append(pos, a)
		}
	}
	if len(pos) == 0 || len(pos) > 2 {
		return e.usage("agent <id> [implementer|reviewer|tester] [--focus]")
	}
	role := model.RoleImplementer
	if len(pos) == 2 {
		if role, err = roleOf(pos[1]); err != nil {
			return err
		}
	}
	if role == model.RoleController { // the epic's controller
		name, err := e.controllerUp(pos[0], focus)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, name)
		return err
	}
	r, err := e.task(pos[0])
	if err != nil {
		return err
	}
	name, err := e.screenOf().Agent(context.Background(), e.screenTask(r), role, focus)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, name)
	return err
}

// taskHere is the task argument, or the task of the working folder (bg and run-tab run from the task's panes).
func (e *env) taskHere(args []string, cmd string) (store.Ref, error) {
	if len(args) > 0 && args[0] != "" {
		return e.task(args[0])
	}
	if d := host.Getenv("HERDR_ACTIVE_PANE_CWD"); d != "" && cmd == "bg" {
		if r, err := e.st.Task(".", d); err == nil {
			return r, nil
		}
	}
	r, err := e.task(".")
	if err != nil {
		return r, fmt.Errorf("not inside a task folder (%s %s <id>)", e.Prog, cmd)
	}
	return r, nil
}

func runBg(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	r, err := e.taskHere(args, "bg")
	if err != nil {
		return err
	}
	s := e.screenOf()
	if mux.IsHeadless(s.Mux) {
		return fmt.Errorf("%w: mux none has no tabs (run it in a terminal of your own)", errNotOnScreen)
	}
	p, err := s.Bg(context.Background(), e.screenTask(r))
	if errors.Is(err, screen.ErrNotOpen) {
		return fmt.Errorf("%s is not open (%s open %s)", r.ID, e.Prog, r.ID)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, p)
	return err
}

func runRunTab(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	r, err := e.taskHere(args, "run-tab")
	if err != nil {
		return err
	}
	s := e.screenOf()
	if mux.IsHeadless(s.Mux) {
		return fmt.Errorf("%w: mux none has no tabs (run it in a terminal of your own)", errNotOnScreen)
	}
	ws, label, err := s.RunTab(context.Background(), e.screenTask(r))
	if errors.Is(err, screen.ErrNotOpen) {
		return fmt.Errorf("%s is not open (%s open %s)", r.ID, e.Prog, r.ID)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\t%s\n", ws, label)
	return err
}

func runPanels(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	id, rearrange := "", false
	for _, a := range args {
		if a == "--rearrange" {
			rearrange = true
		} else {
			id = a
		}
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	msg, err := e.screenOf().PanelsUp(context.Background(), e.screenTask(r), rearrange)
	if err != nil {
		return err
	}
	e.info(msg)
	return nil
}
