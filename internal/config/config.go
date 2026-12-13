// Package config loads ~/.config/baton/config.toml: spaces (work, personal), their roots, trackers and accounts,
// the multiplexer and the agent runtime. Anything specific to one company (VPN checks, ports) is config, never code.
package config

import (
	"os"
	"path/filepath"
)

// Space is one place where tasks live, with its own tracker and accounts.
type Space struct {
	Name         string
	Root         string // the notes folder
	Worktrees    string // where repositories are checked out, apart from the notes
	Tracker      string // github | azure | none
	BranchPrefix string
}

// Config is the whole configuration.
type Config struct {
	Mux     string // herdr | tmux | none
	Runtime string // claude
	Spaces  []Space
}

// Default is what baton uses without a config file.
func Default() Config {
	home, _ := os.UserHomeDir()
	return Config{Mux: "none", Runtime: "claude", Spaces: []Space{{
		Name: "default", Root: filepath.Join(home, "baton", "notes"),
		Worktrees: filepath.Join(home, "baton", "worktrees"), Tracker: "none", BranchPrefix: "feature/",
	}}}
}

// Path is the config file's location ($XDG_CONFIG_HOME/baton/config.toml).
func Path() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "baton", "config.toml")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "baton", "config.toml")
}
