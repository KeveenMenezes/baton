package cli

// The bash task's command names that baton spells otherwise. `task` is a link to baton since Phase 5c, and the
// agents, the integrations and people's fingers still use the old names: each one runs its baton command.
// Ported from the dispatcher of bin/task (dotfiles).
var legacy = map[string][]string{
	"ls":              {"list"},
	"st":              {"status"},
	"hooks":           {"doctor", "hooks"},
	"compact-memory":  {"doctor", "compact-memory"},
	"migrate-stage":   {"doctor", "migrate-stage"},
	"review":          {"__review"},
	"new-from-issue":  {"__new-from-issue"},
	"new-from-item":   {"__new-from-item"},
	"new-wizard":      {"__new-wizard"},
	"__tracker-start": {"tracker", "start"},
	"__pick-preview":  {"hub", "--preview"},
}

// retired are the bash task's commands with no baton counterpart, and why: run, they say so instead of "unknown".
var retired = map[string]string{
	"migrate": "the one-time move of the old worktrees into task folders (2026) is done; the notes' migration is doctor migrate",
}

// resolveLegacy turns an old command line into baton's; any other line is returned as it is.
func resolveLegacy(args []string) []string {
	if len(args) == 0 {
		return args
	}
	if to, ok := legacy[args[0]]; ok {
		return append(append([]string{}, to...), args[1:]...)
	}
	return args
}
