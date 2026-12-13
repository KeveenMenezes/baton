package cli

import (
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/store"
)

// The templates the life-cycle commands render (TASK.md, EPIC.md, CLAUDE-task.md, CLAUDE-epic.md, settings.json).
// Seam: until the embedded assets (internal/assets) reach this branch they come from the dotfiles templates folder
// (config Life.Templates); the merge swaps template's body for the embedded set with its overrides.

// template reads a template by name.
func (e *env) template(name string) (string, error) {
	return store.ReadTemplate(e.Life.Templates, name)
}

// render replaces each {{KEY}} of t with its value (kv: KEY, value, …). Ported from render (dotfiles task/epic.sh).
func render(t string, kv ...string) string {
	for i := 0; i+1 < len(kv); i += 2 {
		t = strings.ReplaceAll(t, "{{"+kv[i]+"}}", kv[i+1])
	}
	return t
}

// settingsJSON is a task or epic folder's .claude/settings.json: the hooks (SessionStart brings the note in; Stop;
// PostToolUse; the agent's state). Ported from render_settings (dotfiles task/epic.sh).
func (e *env) settingsJSON() (string, error) {
	t, err := e.template("settings.json")
	if err != nil {
		return "", err
	}
	h := e.Life.Hooks
	return render(t, "HOOK", filepath.Join(h, "session-start.sh"), "STOP_HOOK", filepath.Join(h, "stop-reminder.sh"),
		"POST_HOOK", filepath.Join(h, "post-tool.sh"), "STATE_HOOK", filepath.Join(h, "agent-state.sh")), nil
}
