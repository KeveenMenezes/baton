package cli

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/bashtask"
)

// ported are the commands of the bash task this binary runs itself (Phase 5a); a screen's action on one runs this
// binary, the rest still go to the bash task. Each ported command adds its name in its init.
var ported = map[string]bool{}

func portedHere(names ...string) {
	for _, n := range names {
		ported[n] = true
	}
}

// goActions is the tui.Actions adapter of the life cycle: this binary for a ported command, else the bash task
// (TASK_BATON=0 sends every action to the bash task, as the bash's own switch).
type goActions struct {
	bash bashtask.Task
	self string // this binary ("": the bash task for everything)
}

func (a goActions) to(args []string) bashtask.Task {
	t := a.bash
	if a.self != "" && len(args) > 0 && ported[args[0]] && host.Getenv("TASK_BATON") != "0" {
		t.Bin = a.self
	}
	return t
}

func (a goActions) Run(ctx context.Context, args ...string) (string, error) {
	return a.to(args).Run(ctx, args...)
}

func (a goActions) Interactive(args ...string) tea.ExecCommand {
	return a.to(args).Interactive(args...)
}

// actionsWith is what the screens act through, with extra environment (TASK_STAGE_BY=user).
func (e *env) actionsWith(extra ...string) tui.Actions {
	self := ""
	if host.Self != nil {
		self, _ = host.Self()
	}
	env := append(host.Environ(), "BATON_PROG="+e.Prog)
	return goActions{bash: bashtask.Task{Bin: e.taskBin(), Env: append(env, extra...), Dir: e.cwd}, self: self}
}
