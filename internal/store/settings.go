package store

import "path/filepath"

// SettingsFile is where a task's or epic's code folder keeps its Claude Code settings (the hooks).
func SettingsFile(folder string) string { return filepath.Join(folder, ".claude", "settings.json") }

// WriteSettings replaces a code folder's .claude/settings.json (atomically: a session starting meanwhile reads the
// old or the new one).
func WriteSettings(folder string, b []byte) error {
	return writeAtomic(SettingsFile(folder), b, ".settings.")
}
