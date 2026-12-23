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
// system prompt, the session named "<label> · <role>", the model and effort when set, the settings with the safe
// commands allowed and the 200k window (the 1M one when the role keeps it), --add-dir for each extra working folder (the vault note's), then --resume for a session with a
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
	// the allowlist travels here, not in the folder's .claude/settings.json: Claude Code ignores a project's allow
	// rules until its trust dialog is accepted, once per folder, and every task is a new folder (ADR 0013)
	settings := "settings-200k.json"
	if s.Window1M {
		settings = "settings-1m.json"
	}
	args = append(args, "--settings", filepath.Join(s.RolesDir, settings))
	for _, d := range s.Dirs {
		args = append(args, "--add-dir", d)
	}
	if s.Resume {
		return append(args, "--resume", s.Session)
	}
	return append(args, "--session-id", s.Session)
}

var _ agent.Runtime = Runtime{}
