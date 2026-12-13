// Package claude is the agent runtime for Claude Code.
package claude

import (
	"path/filepath"

	"github.com/KeveenMenezes/baton/internal/agent"
)

// Runtime builds Claude Code's arguments.
type Runtime struct{}

// Name implements agent.Runtime.
func (Runtime) Name() string { return "claude" }

// Args implements agent.Runtime. Ported from role_up (dotfiles task/epic.sh): the role prompt appended to the
// system prompt, the session named "<label> · <role>", the model and effort when set, the 200k window unless the
// role keeps 1M, --add-dir for each extra working folder (the vault note's), then --resume for a session with a
// transcript, else --session-id.
func (Runtime) Args(s agent.Spec) []string {
	role := string(s.Role)
	args := []string{"--append-system-prompt-file", filepath.Join(s.RolesDir, role+".md"), "-n", s.Label + " · " + role}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	if s.Effort != "" {
		args = append(args, "--effort", s.Effort)
	}
	if !s.Window1M {
		args = append(args, "--settings", filepath.Join(s.RolesDir, "settings-200k.json"))
	}
	for _, d := range s.Dirs {
		args = append(args, "--add-dir", d)
	}
	if s.Resume {
		return append(args, "--resume", s.Session)
	}
	return append(args, "--session-id", s.Session)
}

var _ agent.Runtime = Runtime{}
