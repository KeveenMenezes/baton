package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/KeveenMenezes/baton/internal/watch"
	"github.com/KeveenMenezes/baton/internal/watch/bash"
	"github.com/KeveenMenezes/baton/internal/watch/launchd"
	"github.com/KeveenMenezes/baton/internal/watch/systemd"
)

func init() {
	register(Command{Name: "watch", Usage: "watch [--once] [--interval S] | install | uninstall | status",
		Summary: "the daemon: epic sync, autopark, blocked-agent notifications and the PRs of tasks in ship (install: launchd on macOS, systemd --user on Linux)",
		Run:     runWatch})
}

// watchSteps replaces the bash steps in tests (nil: the task commands).
var watchSteps watch.Steps

// goSteps run the watch's steps in this binary when they are ported (autopark; epic sync and the ship tick once
// epicSync and cycleTick are set) and fall back to the bash task's commands for the rest.
type goSteps struct {
	e *env
	bash.Task
}

// epicSync and cycleTick are the Go epic sync --all (autopark off) and __cycle-tick, set by the commands that port
// them; nil runs the bash task's.
var (
	epicSync  func(ctx context.Context, e *env) error
	cycleTick func(ctx context.Context, e *env, id string, sync bool) error
)

func (g goSteps) EpicSync(ctx context.Context) error {
	if epicSync != nil {
		return epicSync(ctx, g.e)
	}
	return g.Task.EpicSync(ctx)
}

func (g goSteps) CycleTick(ctx context.Context, id string, sync bool) error {
	if cycleTick != nil {
		return cycleTick(ctx, g.e, id, sync)
	}
	return g.Task.CycleTick(ctx, id, sync)
}

// Autopark parks in every epic, as `autopark` does, and returns its lines.
func (g goSteps) Autopark(ctx context.Context) (string, error) {
	var b strings.Builder
	s := g.e.screenOf()
	s.Info = func(l string) { b.WriteString(l + "\n") } // the kept lines, as the bash printed them
	for _, id := range g.e.epicIDs() {
		lines, _ := s.Autopark(ctx, g.e.epicOf(id), false)
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	return b.String(), nil
}

// launchRun replaces plutil, launchctl and systemctl in tests (nil: the real ones).
var launchRun func(ctx context.Context, name string, args ...string) (string, error)

// taskBin is the bash task the watch's bash steps run with, as an absolute path when it can be found.
func (e *env) taskBin() string {
	b := e.Watch.Task
	if !strings.Contains(b, "/") {
		if p, err := exec.LookPath(b); err == nil {
			b = p
		}
	}
	if p, err := filepath.Abs(b); err == nil {
		b = p
	}
	return b
}

func realDir(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// checkout is the dotfiles checkout of the task binary (bin/task's parent), and whether it is the home one.
// Ported from watch_home (dotfiles task/watch.sh).
func (e *env) checkout() (string, bool) {
	dot := filepath.Dir(filepath.Dir(realDir(e.taskBin())))
	return dot, realDir(dot) == realDir(e.Watch.Dotfiles)
}

func (e *env) shown(p string) string {
	if h := e.Watch.Home; h != "" && strings.HasPrefix(p, h+"/") {
		return "~/" + strings.TrimPrefix(p, h+"/")
	}
	return p
}

func (e *env) agent() launchd.Agent {
	return launchd.Agent{Label: e.Watch.Label, Dir: e.Watch.LaunchAgents, Launchctl: e.Watch.Launchctl, Run: launchRun}
}

func (e *env) unit() systemd.Agent {
	return systemd.Agent{Name: e.Watch.Label, Dir: e.Watch.SystemdUser, Systemctl: e.Watch.Launchctl, Run: launchRun}
}

// watchService is the service watch install writes: a launchd agent (macOS) or a systemd user unit (Linux).
type watchService interface {
	Path() string
	Uninstall(ctx context.Context) error
	Status(ctx context.Context) (installed bool, lines []string, loaded bool)
}

func (e *env) service() (watchService, error) {
	switch e.Watch.Service {
	case "launchd":
		return e.agent(), nil
	case "systemd":
		return e.unit(), nil
	}
	return nil, fmt.Errorf("BATON_WATCH_SERVICE=%q: launchd or systemd", e.Watch.Service)
}

func runWatch(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if len(args) > 0 {
		switch args[0] {
		case "install":
			return e.watchInstall(ctx)
		case "uninstall":
			svc, err := e.service()
			if err != nil {
				return err
			}
			if err := svc.Uninstall(ctx); err != nil {
				return err
			}
			e.info(e.Prog + " watch: uninstalled")
			return nil
		case "status":
			return e.watchStatus(ctx)
		}
	}
	once, interval := false, e.Watch.Interval
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--once":
			once = true
		case "--interval":
			if i+1 >= len(args) {
				return fmt.Errorf("--interval needs seconds")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil {
				return fmt.Errorf("--interval: whole seconds, at least 5")
			}
			interval = n
		default:
			return e.usage("watch [--once] [--interval S] | install | uninstall | status")
		}
	}
	if interval < 5 {
		return fmt.Errorf("--interval: whole seconds, at least 5")
	}
	dot, home := e.checkout()
	steps := watchSteps
	if steps == nil {
		steps = goSteps{e: e, Task: bash.Task{Bin: e.taskBin()}}
	}
	w := &watch.Watcher{Env: e.Watch, Mux: e.muxOf(io.Discard), Store: e.st, Steps: steps, Home: home, Self: dot,
		Notify: e.Screen.Notify, Now: host.Now, Out: out}
	if w.Env.Dotfiles = host.Getenv("TASK_DOTFILES"); w.Env.Dotfiles == "" { // as the bash says it
		w.Env.Dotfiles = "~/dotfiles"
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	w.Loop(ctx, time.Duration(interval)*time.Second, once)
	return nil
}

// watchInstall renders the service (launchd agent or systemd user unit) for this baton, with the roots (when the environment gave them; else the
// config file's path), the task binary and the PATH of the shell that installed it. Ported from cmd_watch install (dotfiles task/watch.sh).
func (e *env) watchInstall(ctx context.Context) error {
	dot, home := e.checkout()
	if !home {
		return fmt.Errorf("%s watch install: run it with the task of %s (this one is %s; its epic sync would re-point every task folder's hooks here)",
			e.Prog, e.shown(e.Watch.Dotfiles), dot)
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("this binary: %w", err)
	}
	env := map[string]string{"PATH": host.Getenv("PATH"), "HOME": e.Watch.Home, "TASK_BIN": e.taskBin(), "BATON_PROG": e.Prog}
	// Roots that came from config.toml stay out: the daemon reads the same file (BATON_CONFIG / XDG_CONFIG_HOME go
	// along), so its spaces keep their names and accounts and a later edit of the file reaches it.
	if strings.HasPrefix(e.Sources["spaces"], "env") {
		env["BATON_ROOTS"] = strings.Join(e.st.Roots, ":")
		if strings.Join(e.st.Vaults, "") != "" {
			env["BATON_NOTES"] = strings.Join(e.st.Vaults, ":")
		}
	}
	// The timings from the environment (config.sh through BATON_PASS) go too: the daemon does not source config.sh
	// as the bash task watch did. [watch] in config.toml reaches it by the file itself. So do the agent registry's
	// folder (the hooks write it, the daemon reads it: mux tmux/none) and the multiplexer the environment chose.
	for _, k := range []string{"TASK_DOTFILES", "TASK_CONFIG", "HERDR_BIN_PATH", "XDG_CACHE_HOME", "TASK_NOTIFY", "TASK_WATCH_LABEL",
		"TASK_WORK_GH_ORGS", "TASK_PERSONAL_REPOS_DIR", "BATON_SPACES", "BATON_CONFIG", "XDG_CONFIG_HOME",
		"TASK_WATCH_INTERVAL", "TASK_WATCH_SYNC_EVERY", "TASK_AUTOPARK_EVERY", "TASK_PR_CACHE_TTL",
		"XDG_STATE_HOME", "BATON_STATE_DIR", "BATON_MUX", "BATON_TMUX_SOCKET"} {
		if v := host.Getenv(k); v != "" {
			env[k] = v
		}
	}
	svc, err := e.service()
	if err != nil {
		return err
	}
	switch a := svc.(type) {
	case launchd.Agent:
		p := launchd.Plist{Label: e.Watch.Label, Program: realDir(self), Args: []string{"watch"}, Env: env,
			Home: e.Watch.Home, Log: e.Watch.Log}
		err = a.Install(ctx, launchd.Render(p))
	case systemd.Agent:
		u := systemd.Unit{Description: e.Prog + " watch: the task cycle's daemon (baton)", Program: realDir(self),
			Args: []string{"watch"}, Env: env, Home: e.Watch.Home, Log: e.Watch.Log}
		err = a.Install(ctx, systemd.Render(u), e.Watch.Log)
	}
	if err != nil {
		return err
	}
	e.info(fmt.Sprintf("%s watch: installed (%s); log in %s", e.Prog, svc.Path(), e.shown(e.Watch.Log)))
	return nil
}

// watchStatus says whether the service is installed and what launchd or systemd says of it.
func (e *env) watchStatus(ctx context.Context) error {
	a, err := e.service()
	if err != nil {
		return err
	}
	installed, lines, loaded := a.Status(ctx)
	if !installed {
		e.info(fmt.Sprintf("%s watch: not installed (%s watch install)", e.Prog, e.Prog))
		return nil
	}
	e.info(fmt.Sprintf("%s watch: installed (%s)", e.Prog, a.Path()))
	if b, err := os.ReadFile(a.Path()); err == nil && e.Watch.Service == "launchd" {
		if prog := launchd.Program(string(b)); len(prog) > 0 && filepath.Base(prog[0]) != "baton" {
			e.warn("it runs the bash task watch (" + strings.Join(prog, " ") + "); baton watch install replaces it")
		}
	}
	for _, l := range lines {
		fmt.Fprintln(e.out, l)
	}
	if !loaded {
		e.warn("not loaded")
	}
	return nil
}
