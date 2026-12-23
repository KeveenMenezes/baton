package config

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Env is the settings baton runs with: each one from the environment (BATON_*, or the TASK_* names of the retired
// bash task), else the config file, else its default (ADR 0006).
type Env struct {
	Roots []string // BATON_ROOTS (colon-separated); else every space's root
	// Notes is each root's notes vault, in the order of Roots ("" for a root that keeps its notes): BATON_NOTES
	// (colon-separated, by position) with BATON_ROOTS; else every space's notes (ADR 0007).
	Notes    []string
	LogKeep  int    // newest Log entries a note keeps: BATON_LOG_KEEP / TASK_LOG_KEEP, limits.log_keep, default 8
	TaskKB   int    // TASK.md size limit: TASK_MD_MAX_KB, limits.task_kb, default 12
	EpicKB   int    // EPIC.md size limit: EPIC_MD_MAX_KB, limits.epic_kb, default 10
	Prog     string // the name errors carry: BATON_PROG (main sets "task" when run as the task link), default "baton"
	Effects  string // BATON_EFFECTS: file the transitions' effects are appended to (one JSON array a line: id, kind, arguments)
	StageBy  string // who moves a stage: TASK_STAGE_BY, default "user"
	CycleOff bool   // TASK_CYCLE_ROLES=0: no role effects (tests)
	// Spaces names the roots, in their order: BATON_SPACES (colon-separated); else the config's spaces, or with
	// BATON_ROOTS "work" and "personal" (the order the bash task passed them), then the root's folder name.
	Spaces      []string
	ClaudeDirs  []string // the agent runtime's folders (transcripts): TASK_CLAUDE_DIRS (space-separated), claude_dirs, default ~/.claude and $CLAUDE_CONFIG_DIR
	Herdr       string   // the herdr binary: HERDR_BIN_PATH, default herdr
	HerdrGroups string   // HERDR_GROUPS: 1 or 0 says whether herdr has workspace groups without asking it
	HerdrSocket string   // herdr's API socket: HERDR_SOCKET_PATH, default ~/.config/herdr/herdr.sock
	InPopup     bool     // TASK_IN_POPUP=1: the command runs in herdr's popup (gh-dash), which open --focus closes
	Mux         string   // BATON_MUX, mux: herdr (default) | tmux | none
	TmuxSocket  string   // BATON_TMUX_SOCKET, tmux_socket: the tmux server's socket name (tmux -L); "" the default
	Preflight   Preflight
	Tracker     Tracker
	Screen      Screen
	Watch       Watch
	Life        Life // the life-cycle commands' settings per space (lifecycle.go)
	UI          UI
	// File is the config file read ("" without one); Sources says where each setting the file can hold came from
	// (`baton config show`): "env <NAME>", "file" or "default".
	File    string
	Sources map[string]string
}

// Preflight is what runs before the tester starts: the file's checks, which the environment can turn off or fake
// (the bash task's tests).
type Preflight struct {
	Checks []Check
	Off    bool   // TASK_PREFLIGHT=off: no check runs
	Fail   string // TASK_PREFLIGHT_FAIL: a problem reported as is (tests), instead of the checks
}

// Watch is what `baton watch` takes from the environment (the bash task watch's names) and [watch].
type Watch struct {
	Interval      int    // seconds between ticks: TASK_WATCH_INTERVAL, default 60
	SyncEvery     int    // epic sync --all: TASK_WATCH_SYNC_EVERY, default 900
	AutoparkEvery int    // autopark: TASK_AUTOPARK_EVERY, default 900
	PRTTL         int    // a ship task's PR state is refreshed this old: TASK_PR_CACHE_TTL, default 300
	Label         string // the service's name (launchd label, systemd unit): TASK_WATCH_LABEL, default dev.task.watch
	Service       string // what watch install writes: BATON_WATCH_SERVICE, default launchd on macOS, systemd elsewhere
	LaunchAgents  string // TASK_LAUNCHAGENTS, default ~/Library/LaunchAgents
	Launchctl     bool   // TASK_WATCH_LAUNCHCTL, default 1: install/uninstall load and unload the agent (launchctl, systemctl)
	SystemdUser   string // BATON_SYSTEMD_USER, default ${XDG_CONFIG_HOME:-~/.config}/systemd/user
	Cache         string // ${XDG_CACHE_HOME:-~/.cache}/task: the stamps and watch-blocked.json
	Log           string // the service's log: ~/Library/Logs/task-watch.log (launchd), ${XDG_STATE_HOME:-~/.local/state}/baton/watch.log (systemd)
	Home          string
}

// UI is what the screens (board, hub, the cycle and map panels) take from the environment (the bash names).
type UI struct {
	WIPLimit      int    // open tasks the board's WIP counts against: TASK_WIP_LIMIT, wip_limit, default 3
	WorkName      string // the work account's name in the board's header: TASK_WORK_NAME, work_name, default work
	BoardInterval int    // seconds between the board's reloads: TASK_BOARD_INTERVAL, default 30
	HubRefresh    int    // seconds between the hub pane's reloads: TASK_HUB_REFRESH, default 30
	Editor        string // the hub's e: VISUAL, else EDITOR, default vi
	// HubDirs are the folders whose repositories the hub lists: TASK_HUB_DIRS (colon-separated), else hub_dirs,
	// else the spaces' repos.
	HubDirs []string
}

func uiEnv(s sources, c Config, spaces []Space) UI {
	getenv := s.getenv
	num := func(name string, def int) int {
		if n, err := strconv.Atoi(strings.TrimSpace(getenv(name))); err == nil && n > 0 {
			return n
		}
		return def
	}
	return UI{
		WIPLimit:      s.num("wip_limit", []string{"TASK_WIP_LIMIT"}, c.WIPLimit, 3),
		WorkName:      s.str("work_name", []string{"TASK_WORK_NAME"}, c.WorkName, "work"),
		BoardInterval: num("TASK_BOARD_INTERVAL", 30), HubRefresh: num("TASK_HUB_REFRESH", 30),
		Editor: first(getenv("VISUAL"), first(getenv("EDITOR"), "vi")), HubDirs: hubDirs(getenv("TASK_HUB_DIRS"), c.HubDirs, spaces),
	}
}

func hubDirs(v string, file []string, spaces []Space) []string {
	var out []string
	if v != "" {
		for _, d := range strings.Split(v, ":") {
			if d != "" {
				out = append(out, d)
			}
		}
		return out
	}
	if len(file) > 0 {
		return file
	}
	for _, sp := range spaces {
		if sp.Repos != "" {
			out = append(out, sp.Repos)
		}
	}
	return out
}

// Screen is what the cycle effects baton runs on the multiplexer take from the environment (the bash names).
type Screen struct {
	Record      bool   // BATON_EFFECTS_ONLY=1: no effect runs, every one is only appended to BATON_EFFECTS (tests)
	Notify      bool   // TASK_NOTIFY, notify, default 1: the ready notification
	Visual      bool   // TASK_VISUAL, visual, default 1: the workspace's stage / needs_you tokens
	RolesDir    string // TASK_ROLES_DIR (<role>.md, settings-200k.json and settings-1m.json); "": the embedded roles, which cli writes out (assets.Materialize)
	AgentKind   string // TASK_AGENT_KIND, runtime, default claude
	BriefSuffix string // TASK_BRIEF_SUFFIX: appended to every briefing (tests: "reply only OK")
	// Brief is each role's extra instructions, appended to its part of the briefing: TASK_BRIEF_<role>, else
	// [roles.<role>] brief (company tools: what only one place has never goes into the code).
	Brief map[string]string
	// Per role (implementer, reviewer, tester, controller): TASK_MODEL_<role>, TASK_EFFORT_<role>, TASK_1M_<role>=1,
	// else [roles.<role>].
	Model, Effort map[string]string
	Window1M      map[string]bool
	// The task's place on screen (Fase 5a: task open, park, autopark).
	Layout    string // TASK_LAYOUT: auto (workspaces when the multiplexer has groups, else tabs) | tabs
	WIPLimit  int    // TASK_WIP_LIMIT, default 3: tasks of an epic open at once before task open warns
	ParkHours int    // TASK_PARK_HOURS, default 8: idle hours before autopark closes a task's screen
	Panels    bool   // TASK_CYCLE, panels, default 1: open adds the cycle and map panels beside the implementer
}

// Tracker is what the tracker adapters and the PR cache take from the environment (the bash task's names) and the
// spaces.
type Tracker struct {
	GH          string   // TASK_GH, default gh
	Direnv      bool     // gh runs with the folder's account through direnv: TASK_DIRENV, default 1
	WorkGHOrgs  []string // TASK_WORK_GH_ORGS (space-separated), else the first space's gh_orgs: the owners on the work account
	PersonalDir string   // the personal account's folder: TASK_PERSONAL_REPOS_DIR, else the second space's repos, default HOME
	Az, Curl    string   // TASK_AZ (default az), TASK_CURL ("" = Go's HTTP client)
	AdoOrg      string   // TASK_ADO_ORG, else the azure space's azure.org
	AdoProject  string   // TASK_ADO_PROJECT, else the azure space's azure.project
	AzureConfig string   // AZURE_CONFIG_DIR, default ~/.azure
	PRCacheDir  string   // ${XDG_CACHE_HOME:-~/.cache}/task/pr
	PRCacheTTL  int      // TASK_PR_CACHE_TTL seconds, else watch.pr_cache_ttl; -1 when neither (no cache)
	PRCacheOnly bool     // TASK_PR_CACHE_ONLY set
	PRJobs      int      // TASK_PR_JOBS, default 8
	Home        string
}

// sources resolves a setting from the environment, the file or its default, and remembers which one.
type sources struct {
	getenv func(string) string
	m      map[string]string
	goos   string // runtime.GOOS: the defaults that depend on the system
}

// str is the first env name set, else the file's value, else def.
func (s sources) str(key string, envs []string, file, def string) string {
	for _, n := range envs {
		if v := s.getenv(n); v != "" {
			s.m[key] = "env " + n
			return v
		}
	}
	if file != "" {
		s.m[key] = "file"
		return file
	}
	s.m[key] = "default"
	return def
}

// num is the first env name holding an integer, else the file's value when positive, else def.
func (s sources) num(key string, envs []string, file, def int) int {
	for _, n := range envs {
		if v, err := strconv.Atoi(strings.TrimSpace(s.getenv(n))); err == nil {
			s.m[key] = "env " + n
			return v
		}
	}
	if file > 0 {
		s.m[key] = "file"
		return file
	}
	s.m[key] = "default"
	return def
}

// flag is the env name ("1" true, anything else false), else the file's value, else def.
func (s sources) flag(key, env string, file *bool, def bool) bool {
	if v := s.getenv(env); v != "" {
		s.m[key] = "env " + env
		return v == "1"
	}
	if file != nil {
		s.m[key] = "file"
		return *file
	}
	s.m[key] = "default"
	return def
}

// FromEnv resolves Env with getenv (the host's in main; a map in tests) over the config c (Load's; Config{} for no
// file and no default space).
func FromEnv(getenv func(string) string, c Config) Env {
	s := sources{getenv: getenv, m: map[string]string{}, goos: runtime.GOOS}
	e := Env{Prog: "baton", StageBy: "user", File: c.File, Sources: s.m}
	// The spaces are all or nothing: with BATON_ROOTS (the tests, a one-off run) the file's spaces, and what comes from them
	// (gh_orgs, repos, azure), are left out, so roots from one place never mix with accounts from another.
	var spaces []Space
	if r := getenv("BATON_ROOTS"); r != "" {
		notes := strings.Split(getenv("BATON_NOTES"), ":") // by position: a root without a vault has ""
		for i, p := range strings.Split(r, ":") {
			if p != "" {
				e.Roots = append(e.Roots, p)
				e.Notes = append(e.Notes, at(notes, i))
			}
		}
		s.m["spaces"] = "env BATON_ROOTS"
	} else {
		spaces = c.Spaces
		for _, sp := range spaces {
			e.Roots = append(e.Roots, sp.Root)
			e.Notes = append(e.Notes, sp.Notes)
			e.Spaces = append(e.Spaces, sp.Name)
		}
		s.m["spaces"] = "file"
		if c.File == "" || c.DefaultSpaces {
			s.m["spaces"] = "default"
		}
	}
	if v := getenv("BATON_SPACES"); v != "" {
		e.Spaces = strings.Split(v, ":")
	}
	for i := len(e.Spaces); i < len(e.Roots); i++ {
		e.Spaces = append(e.Spaces, positional(i, e.Roots[i]))
	}
	e.LogKeep = s.num("limits.log_keep", []string{"BATON_LOG_KEEP", "TASK_LOG_KEEP"}, c.Limits.LogKeep, 8)
	e.TaskKB = s.num("limits.task_kb", []string{"TASK_MD_MAX_KB"}, c.Limits.TaskKB, 12)
	e.EpicKB = s.num("limits.epic_kb", []string{"EPIC_MD_MAX_KB"}, c.Limits.EpicKB, 10)
	e.Prog = first(getenv("BATON_PROG"), e.Prog)
	e.Effects = getenv("BATON_EFFECTS")
	e.StageBy = first(getenv("TASK_STAGE_BY"), e.StageBy)
	e.CycleOff = getenv("TASK_CYCLE_ROLES") == "0"
	var defDirs []string
	if home := getenv("HOME"); home != "" {
		defDirs = []string{filepath.Join(home, ".claude")}
	}
	if d := getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(d) && (len(defDirs) == 0 || filepath.Clean(d) != defDirs[0]) {
		defDirs = append(defDirs, filepath.Clean(d)) // the account this session runs with (another account's: claude_dirs)
	}
	e.ClaudeDirs = strings.Fields(s.str("claude_dirs", []string{"TASK_CLAUDE_DIRS"}, strings.Join(c.ClaudeDirs, " "), strings.Join(defDirs, " ")))
	e.Herdr = first(getenv("HERDR_BIN_PATH"), "herdr")
	e.HerdrGroups = getenv("HERDR_GROUPS")
	e.HerdrSocket = getenv("HERDR_SOCKET_PATH")
	if home := getenv("HOME"); e.HerdrSocket == "" && home != "" {
		e.HerdrSocket = filepath.Join(home, ".config", "herdr", "herdr.sock")
	}
	e.InPopup = getenv("TASK_IN_POPUP") == "1"
	e.Mux = s.str("mux", []string{"BATON_MUX"}, c.Mux, "herdr")
	e.TmuxSocket = s.str("tmux_socket", []string{"BATON_TMUX_SOCKET"}, c.TmuxSocket, "")
	e.Preflight = Preflight{Checks: c.Preflight, Off: getenv("TASK_PREFLIGHT") == "off", Fail: getenv("TASK_PREFLIGHT_FAIL")}
	e.Tracker = trackerEnv(s, c, spaces)
	e.Screen = screenEnv(s, c)
	e.Watch = watchEnv(s, c)
	e.Life = lifeEnv(getenv, spaces, e.Spaces, e.Roots, s.str("bootstrap", []string{"TASK_BOOTSTRAP"}, c.Bootstrap, ""))
	e.UI = uiEnv(s, c, spaces)
	return e
}

// at is list[i], "" past its end.
func at(list []string, i int) string {
	if i < len(list) {
		return list[i]
	}
	return ""
}

// Setting is one line of `baton config show`.
type Setting struct{ Key, Value, Source string }

// Settings are the values the config file can set, as resolved, with where each came from.
func (e Env) Settings() []Setting {
	src := func(k string) string { return first(e.Sources[k], "default") }
	var out []Setting
	add := func(k string, v any) { out = append(out, Setting{k, fmt.Sprint(v), src(k)}) }
	sp, nt := make([]string, len(e.Roots)), []string{}
	for i, r := range e.Roots {
		name := at(e.Spaces, i)
		sp[i] = name + "=" + r
		if n := at(e.Notes, i); n != "" {
			nt = append(nt, name+"="+n)
		}
	}
	add("spaces", strings.Join(sp, " "))
	out = append(out, Setting{"notes", strings.Join(nt, " "), src("spaces")})
	add("mux", e.Mux)
	add("tmux_socket", e.TmuxSocket)
	add("runtime", e.Screen.AgentKind)
	add("claude_dirs", strings.Join(e.ClaudeDirs, " "))
	add("notify", e.Screen.Notify)
	add("visual", e.Screen.Visual)
	add("panels", e.Screen.Panels)
	add("limits.log_keep", e.LogKeep)
	add("limits.task_kb", e.TaskKB)
	add("limits.epic_kb", e.EpicKB)
	for _, r := range Roles {
		add("roles."+r+".model", e.Screen.Model[r])
		add("roles."+r+".effort", e.Screen.Effort[r])
		add("roles."+r+".window_1m", e.Screen.Window1M[r])
		add("roles."+r+".brief", e.Screen.Brief[r])
	}
	names := make([]string, len(e.Preflight.Checks))
	for i, c := range e.Preflight.Checks {
		names[i] = first(c.Name, c.Message)
	}
	from := "default"
	if len(names) > 0 {
		from = "file"
	}
	out = append(out, Setting{"preflight", strings.Join(names, ", "), from})
	add("watch.interval", e.Watch.Interval)
	add("watch.sync_every", e.Watch.SyncEvery)
	add("watch.autopark_every", e.Watch.AutoparkEvery)
	add("watch.pr_cache_ttl", e.Watch.PRTTL)
	add("tracker.work_gh_orgs", strings.Join(e.Tracker.WorkGHOrgs, " "))
	add("tracker.personal_repos", e.Tracker.PersonalDir)
	add("tracker.azure_org", e.Tracker.AdoOrg)
	add("tracker.azure_project", e.Tracker.AdoProject)
	add("layout", e.Screen.Layout)
	add("wip_limit", e.Screen.WIPLimit)
	add("park_hours", e.Screen.ParkHours)
	add("work_name", e.UI.WorkName)
	add("bootstrap", e.Life.Bootstrap)
	return out
}

func watchEnv(s sources, c Config) Watch {
	getenv := s.getenv
	home := getenv("HOME")
	xdg := func(k, def string) string {
		if d := getenv(k); filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(home, def)
	}
	cache := getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(home, ".cache")
	}
	service := getenv("BATON_WATCH_SERVICE")
	if service == "" {
		service = "systemd"
		if s.goos == "darwin" {
			service = "launchd"
		}
	}
	log := filepath.Join(home, "Library", "Logs", "task-watch.log")
	if service == "systemd" {
		log = filepath.Join(xdg("XDG_STATE_HOME", ".local/state"), "baton", "watch.log")
	}
	return Watch{
		Interval:      s.num("watch.interval", []string{"TASK_WATCH_INTERVAL"}, c.Watch.Interval, 60),
		SyncEvery:     s.num("watch.sync_every", []string{"TASK_WATCH_SYNC_EVERY"}, c.Watch.SyncEvery, 900),
		AutoparkEvery: s.num("watch.autopark_every", []string{"TASK_AUTOPARK_EVERY"}, c.Watch.AutoparkEvery, 900),
		PRTTL:         s.num("watch.pr_cache_ttl", []string{"TASK_PR_CACHE_TTL"}, c.Watch.PRCacheTTL, 300),
		Label:         first(getenv("TASK_WATCH_LABEL"), "dev.task.watch"),
		Service:       service,
		LaunchAgents:  first(getenv("TASK_LAUNCHAGENTS"), filepath.Join(home, "Library", "LaunchAgents")),
		SystemdUser:   first(getenv("BATON_SYSTEMD_USER"), filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "systemd", "user")),
		Launchctl:     first(getenv("TASK_WATCH_LAUNCHCTL"), "1") == "1",
		Cache:         filepath.Join(cache, "task"),
		Log:           log,
		Home:          home,
	}
}

func screenEnv(s sources, c Config) Screen {
	getenv := s.getenv
	sc := Screen{
		Record:      getenv("BATON_EFFECTS_ONLY") == "1",
		Notify:      s.flag("notify", "TASK_NOTIFY", c.Notify, true),
		Visual:      s.flag("visual", "TASK_VISUAL", c.Visual, true),
		RolesDir:    getenv("TASK_ROLES_DIR"),
		AgentKind:   s.str("runtime", []string{"TASK_AGENT_KIND"}, c.Runtime, "claude"),
		BriefSuffix: getenv("TASK_BRIEF_SUFFIX"),
		Model:       map[string]string{},
		Effort:      map[string]string{},
		Window1M:    map[string]bool{},
		Brief:       map[string]string{},
	}
	for _, r := range Roles {
		role := c.Roles[r]
		if v := s.str("roles."+r+".model", []string{"TASK_MODEL_" + r}, role.Model, ""); v != "" {
			sc.Model[r] = v
		}
		if v := s.str("roles."+r+".effort", []string{"TASK_EFFORT_" + r}, role.Effort, ""); v != "" {
			sc.Effort[r] = v
		}
		var w *bool
		if _, ok := c.Roles[r]; ok {
			w = &role.Window1M
		}
		if v := s.str("roles."+r+".brief", []string{"TASK_BRIEF_" + r}, role.Brief, ""); v != "" {
			sc.Brief[r] = v
		}
		sc.Window1M[r] = s.flag("roles."+r+".window_1m", "TASK_1M_"+r, w, false)
	}
	sc.Layout = s.str("layout", []string{"TASK_LAYOUT"}, c.Layout, "auto")
	sc.WIPLimit = s.num("wip_limit", []string{"TASK_WIP_LIMIT"}, c.WIPLimit, 3)
	sc.ParkHours = s.num("park_hours", []string{"TASK_PARK_HOURS"}, c.ParkHours, 8)
	sc.Panels = s.flag("panels", "TASK_CYCLE", c.Panels, true)
	return sc
}

// trackerEnv: the settings that come from spaces (gh_orgs, repos, azure) read only the spaces in use (FromEnv).
func trackerEnv(s sources, c Config, spaces []Space) Tracker {
	getenv := s.getenv
	home := getenv("HOME")
	cache := getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(home, ".cache")
	}
	var orgs []string
	var personal string
	var az Azure
	if len(spaces) > 0 {
		orgs = spaces[0].GHOrgs
	}
	if len(spaces) > 1 {
		personal = spaces[1].Repos
	}
	for _, sp := range spaces {
		if sp.Tracker == "azure" {
			az = sp.Azure
		}
	}
	t := Tracker{
		GH: first(getenv("TASK_GH"), "gh"), Direnv: first(getenv("TASK_DIRENV"), "1") == "1",
		WorkGHOrgs:  strings.Fields(s.str("tracker.work_gh_orgs", []string{"TASK_WORK_GH_ORGS"}, strings.Join(orgs, " "), "")),
		PersonalDir: s.str("tracker.personal_repos", []string{"TASK_PERSONAL_REPOS_DIR"}, personal, home),
		Az:          first(getenv("TASK_AZ"), "az"), Curl: getenv("TASK_CURL"),
		AdoOrg:      s.str("tracker.azure_org", []string{"TASK_ADO_ORG"}, az.Org, ""),
		AdoProject:  s.str("tracker.azure_project", []string{"TASK_ADO_PROJECT"}, az.Project, ""),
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
	} else if c.Watch.PRCacheTTL > 0 {
		t.PRCacheTTL = c.Watch.PRCacheTTL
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
