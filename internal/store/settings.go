package store

import (
	"os"
	"path/filepath"
)

// SettingsFile is where a task's or epic's code folder keeps its Claude Code settings (the hooks).
func SettingsFile(folder string) string { return filepath.Join(folder, ".claude", "settings.json") }

// HookFolders lists the code folders whose .claude/settings.json carries the hooks: every task's (that exists) and
// every vault epic's (task epic new and doctor migrate write its settings; an old epic's folder has none).
// Ported from cmd_hooks (dotfiles task/cycle.sh).
func (s *Store) HookFolders() []string {
	var out []string
	for _, r := range s.Tasks() {
		if fi, err := os.Stat(r.Dir); err == nil && fi.IsDir() {
			out = append(out, r.Dir)
		}
	}
	for i, root := range s.Roots {
		v := s.Vault(i)
		if v == "" {
			continue
		}
		for _, d := range dirs(filepath.Join(v, "epics")) {
			id := filepath.Base(d)
			if isFile(VaultEpic(v, id)) {
				if code := filepath.Join(root, "_epics", id); exists(code) {
					out = append(out, code)
				}
			}
		}
	}
	return out
}

// WriteSettings replaces a code folder's .claude/settings.json (atomically: a session starting meanwhile reads the
// old or the new one).
func WriteSettings(folder string, b []byte) error {
	return writeAtomic(SettingsFile(folder), b, ".settings.")
}
