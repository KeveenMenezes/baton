package cli

import (
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/proc"
)

// selfBin is this binary's path (host.Self), baton in PATH when it cannot be told.
func selfBin() string {
	if host.Self != nil {
		if p, err := host.Self(); err == nil && p != "" {
			return p
		}
	}
	return "baton"
}

// actionsWith is what the screens act through: this binary, with extra environment (TASK_STAGE_BY=user). What
// runs off screen prints one status line (BATON_QUIET), the line the screen shows.
func (e *env) actionsWith(extra ...string) tui.Actions {
	env := append(host.Environ(), "BATON_PROG="+e.Prog)
	return proc.Task{Bin: selfBin(), Env: append(env, extra...), Dir: e.cwd, RunEnv: []string{quietVar + "=1"}}
}
