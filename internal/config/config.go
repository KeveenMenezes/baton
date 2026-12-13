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
	Tracker    Tracker
	Screen     Screen
	Watch      Watch
}

// Watch is what `baton watch` takes from the environment (the bash task watch's names).
type Watch struct {
	Interval      int    // seconds between ticks: TASK_WATCH_INTERVAL, default 60
	SyncEvery     int    // epic sync --all: TASK_WATCH_SYNC_EVERY, default 900
	AutoparkEvery int    // autopark: TASK_AUTOPARK_EVERY, default 900
	PRTTL         int    // a ship task's PR state is refreshed this old: TASK_PR_CACHE_TTL, default 300
	Label         string // the launchd label: TASK_WATCH_LABEL, default dev.task.watch
	LaunchAgents  string // TASK_LAUNCHAGENTS, default ~/Library/LaunchAgents
	Launchctl     bool   // TASK_WATCH_LAUNCHCTL, default 1: install/uninstall load and unload the agent
	Dotfiles      string // the home checkout, the only one that may epic sync: TASK_DOTFILES, default ~/dotfiles
	Task          string // the bash task the steps it still owns run with: TASK_BIN, default task (in PATH)
	Cache         string // ${XDG_CACHE_HOME:-~/.cache}/task: the stamps and watch-blocked.json
	Log           string // the launchd agent's log: ~/Library/Logs/task-watch.log
	Home          string
}

// Screen is what the cycle effects baton runs on the multiplexer take from the environment (the bash names).
type Screen struct {
	Bash        bool   // TASK_BATON_EFFECTS=bash: every effect goes back to the bash (BATON_EFFECTS), none runs here
	Notify      bool   // TASK_NOTIFY, default 1: the ready notification
	Visual      bool   // TASK_VISUAL, default 1: the workspace's stage / needs_you tokens
	RolesDir    string // TASK_ROLES_DIR, default ${TASK_DOTFILES:-~/dotfiles}/task/roles: <role>.md and settings-200k.json
	AgentKind   string // TASK_AGENT_KIND, default claude
	BriefSuffix string // TASK_BRIEF_SUFFIX: appended to every briefing (tests: "reply only OK")
	// Per role (implementer, reviewer, tester, controller): TASK_MODEL_<role>, TASK_EFFORT_<role>, TASK_1M_<role>=1.
	Model, Effort map[string]string
	Window1M      map[string]bool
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
	e.Tracker = trackerEnv(getenv)
	e.Screen = screenEnv(getenv)
	e.Watch = watchEnv(getenv)
	return e
}

func watchEnv(getenv func(string) string) Watch {
	num := func(k string, def int) int {
		if n, err := strconv.Atoi(strings.TrimSpace(getenv(k))); err == nil {
			return n
		}
		return def
	}
	home := getenv("HOME")
	cache := getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(home, ".cache")
	}
	return Watch{
		Interval: num("TASK_WATCH_INTERVAL", 60), SyncEvery: num("TASK_WATCH_SYNC_EVERY", 900),
		AutoparkEvery: num("TASK_AUTOPARK_EVERY", 900), PRTTL: num("TASK_PR_CACHE_TTL", 300),
		Label:        first(getenv("TASK_WATCH_LABEL"), "dev.task.watch"),
		LaunchAgents: first(getenv("TASK_LAUNCHAGENTS"), filepath.Join(home, "Library", "LaunchAgents")),
		Launchctl:    first(getenv("TASK_WATCH_LAUNCHCTL"), "1") == "1",
		Dotfiles:     first(getenv("TASK_DOTFILES"), filepath.Join(home, "dotfiles")),
		Task:         first(getenv("TASK_BIN"), "task"),
		Cache:        filepath.Join(cache, "task"),
		Log:          filepath.Join(home, "Library", "Logs", "task-watch.log"),
		Home:         home,
	}
}

func screenEnv(getenv func(string) string) Screen {
	s := Screen{
		Bash:        getenv("TASK_BATON_EFFECTS") == "bash",
		Notify:      first(getenv("TASK_NOTIFY"), "1") == "1",
		Visual:      first(getenv("TASK_VISUAL"), "1") == "1",
		RolesDir:    getenv("TASK_ROLES_DIR"),
		AgentKind:   first(getenv("TASK_AGENT_KIND"), "claude"),
		BriefSuffix: getenv("TASK_BRIEF_SUFFIX"),
		Model:       map[string]string{},
		Effort:      map[string]string{},
		Window1M:    map[string]bool{},
	}
	if s.RolesDir == "" {
		dot := getenv("TASK_DOTFILES")
		if dot == "" {
			dot = filepath.Join(getenv("HOME"), "dotfiles")
		}
		s.RolesDir = filepath.Join(dot, "task", "roles")
	}
	for _, r := range []string{"implementer", "reviewer", "tester", "controller"} {
		if v := getenv("TASK_MODEL_" + r); v != "" {
			s.Model[r] = v
		}
		if v := getenv("TASK_EFFORT_" + r); v != "" {
			s.Effort[r] = v
		}
		s.Window1M[r] = getenv("TASK_1M_"+r) == "1"
	}
	return s
}

// Tracker is what the tracker adapters and the PR cache take from the environment (the bash task's names).
type Tracker struct {
	GH          string   // TASK_GH, default gh
	Direnv      bool     // gh runs with the folder's account through direnv: TASK_DIRENV, default 1
	WorkGHOrgs  []string // TASK_WORK_GH_ORGS (space-separated): the owners on the work account
	PersonalDir string   // the personal account's folder: TASK_PERSONAL_REPOS_DIR, default HOME
	Az, Curl    string   // TASK_AZ (default az), TASK_CURL ("" = Go's HTTP client)
	AdoOrg      string   // TASK_ADO_ORG
	AdoProject  string   // TASK_ADO_PROJECT
	AzureConfig string   // AZURE_CONFIG_DIR, default ~/.azure
	PRCacheDir  string   // ${XDG_CACHE_HOME:-~/.cache}/task/pr
	PRCacheTTL  int      // TASK_PR_CACHE_TTL seconds; -1 when unset (no cache)
	PRCacheOnly bool     // TASK_PR_CACHE_ONLY set
	PRJobs      int      // TASK_PR_JOBS, default 8
	Home        string
}

func trackerEnv(getenv func(string) string) Tracker {
	home := getenv("HOME")
	cache := getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(home, ".cache")
	}
	t := Tracker{
		GH: first(getenv("TASK_GH"), "gh"), Direnv: first(getenv("TASK_DIRENV"), "1") == "1",
		WorkGHOrgs: strings.Fields(getenv("TASK_WORK_GH_ORGS")), PersonalDir: first(getenv("TASK_PERSONAL_REPOS_DIR"), home),
		Az: first(getenv("TASK_AZ"), "az"), Curl: getenv("TASK_CURL"),
		AdoOrg: getenv("TASK_ADO_ORG"), AdoProject: getenv("TASK_ADO_PROJECT"),
		AzureConfig: first(getenv("AZURE_CONFIG_DIR"), filepath.Join(home, ".azure")),
		PRCacheDir:  filepath.Join(cache, "task", "pr"), PRCacheTTL: -1,
		PRCacheOnly: getenv("TASK_PR_CACHE_ONLY") != "", PRJobs: 8,
		Home: home,
	}
	if v := getenv("TASK_PR_CACHE_TTL"); v != "" {
		t.PRCacheTTL = 0
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			t.PRCacheTTL = n
		}
	}
	if n, err := strconv.Atoi(getenv("TASK_PR_JOBS")); err == nil && n > 0 {
		t.PRJobs = n
	}
	return t
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
