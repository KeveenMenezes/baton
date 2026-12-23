package cli

import "strings"

// The templates the life-cycle commands render (TASK.md, EPIC.md, CLAUDE-task.md, CLAUDE-epic.md, settings.json):
// the embedded set (internal/assets) under the overrides of ~/.config/baton/templates/, the same doctor hooks and
// doctor roles read, so new, add-repo, epic new and doctor hooks never write two versions of one file.

// template reads a template by name.
func (e *env) template(name string) (string, error) {
	t, _, err := assetSet().Template(name)
	return t, err
}

// render replaces each {{KEY}} of t with its value (kv: KEY, value, …). Ported from render (dotfiles task/epic.sh).
func render(t string, kv ...string) string {
	for i := 0; i+1 < len(kv); i += 2 {
		t = strings.ReplaceAll(t, "{{"+kv[i]+"}}", kv[i+1])
	}
	return t
}

// settingsJSON is a task or epic folder's .claude/settings.json: the hooks (SessionStart brings the note in; Stop;
// PostToolUse; the agent's state outside herdr) and the permission rules, as doctor hooks writes it. Ported from render_settings
// (dotfiles task/epic.sh).
func (e *env) settingsJSON() (string, error) {
	b, err := e.renderSettings()
	return string(b), err
}
