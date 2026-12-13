// Package config loads ~/.config/baton/config.toml: spaces (work, personal), their roots, trackers and accounts,
// the multiplexer and the agent runtime. Anything specific to one company (VPN checks, ports) is config, never code.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// Env is what baton takes from the environment while the bash `task` still calls it (the config file comes later).
type Env struct {
	Roots    []string // BATON_ROOTS (colon-separated); else every space's root
	LogKeep  int      // newest Log entries a note keeps: BATON_LOG_KEEP / TASK_LOG_KEEP, default 8
	TaskKB   int      // TASK.md size limit: TASK_MD_MAX_KB, default 12
	EpicKB   int      // EPIC.md size limit: EPIC_MD_MAX_KB, default 10
	Prog     string   // the name errors carry: BATON_PROG (the bash task sets "task"), default "baton"
	Effects  string   // BATON_EFFECTS: file the transitions' effects are appended to (one JSON array a line: id, kind, arguments)
	StageBy  string   // who moves a stage: TASK_STAGE_BY, default "user"
	CycleOff bool     // TASK_CYCLE_ROLES=0: no role effects (tests)
	// Spaces names the roots, in their order: BATON_SPACES (colon-separated); else the config's spaces, or with
	// BATON_ROOTS "work" and "personal" (the order the bash task passes them), then the root's folder name.
	Spaces     []string
	ClaudeDirs []string // the agent runtime's folders (transcripts): TASK_CLAUDE_DIRS (space-separated), default ~/.claude ~/.claude-wiipo
	Herdr      string   // the herdr binary: HERDR_BIN_PATH, default herdr
	Mux        string   // BATON_MUX: herdr (default while the bash task calls) | none
}

// FromEnv reads Env with getenv (os.Getenv in main; a map in tests).
func FromEnv(getenv func(string) string, c Config) Env {
	e := Env{LogKeep: 8, TaskKB: 12, EpicKB: 10, Prog: "baton", StageBy: "user"}
	if r := getenv("BATON_ROOTS"); r != "" {
		for _, p := range filepath.SplitList(r) {
			if p != "" {
				e.Roots = append(e.Roots, p)
			}
		}
	} else {
		for _, s := range c.Spaces {
			e.Roots = append(e.Roots, s.Root)
		}
	}
	num := func(v string, def int) int {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
		return def
	}
	e.LogKeep = num(first(getenv("BATON_LOG_KEEP"), getenv("TASK_LOG_KEEP")), e.LogKeep)
	e.TaskKB = num(getenv("TASK_MD_MAX_KB"), e.TaskKB)
	e.EpicKB = num(getenv("EPIC_MD_MAX_KB"), e.EpicKB)
	e.Prog = first(getenv("BATON_PROG"), e.Prog)
	e.Effects = getenv("BATON_EFFECTS")
	e.StageBy = first(getenv("TASK_STAGE_BY"), e.StageBy)
	e.CycleOff = getenv("TASK_CYCLE_ROLES") == "0"
	if v := getenv("BATON_SPACES"); v != "" {
		e.Spaces = strings.Split(v, ":")
	} else if getenv("BATON_ROOTS") == "" {
		for _, s := range c.Spaces {
			e.Spaces = append(e.Spaces, s.Name)
		}
	}
	for i := len(e.Spaces); i < len(e.Roots); i++ {
		switch i {
		case 0:
			e.Spaces = append(e.Spaces, "work")
		case 1:
			e.Spaces = append(e.Spaces, "personal")
		default:
			e.Spaces = append(e.Spaces, filepath.Base(e.Roots[i]))
		}
	}
	if v := getenv("TASK_CLAUDE_DIRS"); v != "" {
		e.ClaudeDirs = strings.Fields(v)
	} else if home := getenv("HOME"); home != "" {
		e.ClaudeDirs = []string{filepath.Join(home, ".claude"), filepath.Join(home, ".claude-wiipo")}
	}
	e.Herdr = first(getenv("HERDR_BIN_PATH"), "herdr")
	e.Mux = first(getenv("BATON_MUX"), "herdr")
	return e
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
