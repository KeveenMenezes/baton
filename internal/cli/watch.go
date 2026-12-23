package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/KeveenMenezes/baton/internal/watch"
	"github.com/KeveenMenezes/baton/internal/watch/launchd"
	"github.com/KeveenMenezes/baton/internal/watch/systemd"
)

func init() {
	register(Command{Name: "watch", Usage: "watch [--once] [--interval S] | install | uninstall | status",
		Summary: "the daemon: epic sync, autopark, notifications, the PRs of tasks in ship (merged: done and closed) and the testers waiting on the preflight (install: launchd on macOS, systemd --user on Linux)",
		Run:     runWatch})
}

// watchSteps replaces the steps in tests (nil: goSteps).
var watchSteps watch.Steps

// goSteps are the watch's steps in this binary: epic sync --all (autopark off), autopark and __cycle-tick.
type goSteps struct{ e *env }

func (g goSteps) EpicSync(ctx context.Context) error {
	g.e.autoClose = true
	g.e.epicSync(ctx, g.e.st.Tasks(), false)
	return nil
}

// Settle moves what waits on nobody (settle.go).
func (g goSteps) Settle(ctx context.Context) []watch.Notice { return g.e.settle(ctx) }

func (g goSteps) CycleTick(ctx context.Context, id string, sync bool) error {
	return g.e.cycleTickStep(ctx, id, sync)
}

// Autopark parks in every epic, as `autopark` does, and returns its lines.
func (g goSteps) Autopark(ctx context.Context) (string, error) {
	var b strings.Builder
	s := g.e.screenOf()
	s.Info = func(l string) { b.WriteString(l + "\n") } // the kept lines, as the bash printed them
	// every epic of every space, each from its own root
	for _, ep := range g.e.allEpics() {
		lines, _ := s.Autopark(ctx, ep, false)
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	return b.String(), nil
}

// launchRun replaces plutil, launchctl and systemctl in tests (nil: the real ones).
var launchRun func(ctx context.Context, name string, args ...string) (string, error)

func realDir(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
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
	if sub := value(args, 0); sub == "install" || sub == "uninstall" || sub == "status" {
		if _, err := e.parse("watch "+sub, args[1:], 0, nil); err != nil {
			return err
		}
		switch sub {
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
	once, secs, interval := false, "", e.Watch.Interval
	if _, err := e.parse("watch [--once] [--interval S] | install | uninstall | status", args, 0,
		opts{"--once": &once, "--interval": &secs}); err != nil {
		return err
	}
	if secs != "" {
		if interval, err = strconv.Atoi(secs); err != nil {
			interval = 0
		}
	}
	if interval < 5 {
		return fmt.Errorf("--interval: whole seconds, at least 5")
	}
	steps := watchSteps
	if steps == nil {
		steps = goSteps{e: e}
	}
	w := &watch.Watcher{Env: e.Watch, Mux: e.muxOf(io.Discard), Store: e.st, Steps: steps,
		Notify: e.Screen.Notify, Now: host.Now, Out: out}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	w.Loop(ctx, time.Duration(interval)*time.Second, once)
	return nil
}

// watchInstall renders the service (launchd agent or systemd user unit) for this baton, with the roots (when the
// environment gave them; else the config file's path) and the PATH of the shell that installed it.
// Ported from cmd_watch install (dotfiles task/watch.sh).
func (e *env) watchInstall(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("this binary: %w", err)
	}
	env := map[string]string{"PATH": host.Getenv("PATH"), "HOME": e.Watch.Home, "BATON_PROG": e.Prog}
	// Roots that came from config.toml stay out: the daemon reads the same file (BATON_CONFIG / XDG_CONFIG_HOME go
	// along), so its spaces keep their names and accounts and a later edit of the file reaches it.
	if strings.HasPrefix(e.Sources["spaces"], "env") {
		env["BATON_ROOTS"] = strings.Join(e.st.Roots, ":")
		if strings.Join(e.st.Vaults, "") != "" {
			env["BATON_NOTES"] = strings.Join(e.st.Vaults, ":")
		}
	}
	// The timings set in the environment go too; [watch] in config.toml reaches the daemon by the file itself. So
	// do the agent registry's folder (the hooks write it, the daemon reads it: mux tmux/none) and the multiplexer
	// the environment chose.
	for _, k := range []string{"HERDR_BIN_PATH", "XDG_CACHE_HOME", "TASK_NOTIFY", "TASK_WATCH_LABEL",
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
