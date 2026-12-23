// Package config loads ~/.config/baton/config.toml: spaces (work, personal), their roots, trackers and accounts,
// the multiplexer, the agent runtime and its roles, the notes' limits and the watch daemon. Anything specific to one
// company (organizations, projects, paths) is config, never code.
//
// The environment wins over the file (env > config.toml > default, per setting): a test or a one-off run sets a
// value without touching the file (ADR 0006). The TASK_* names are the bash task's, kept since `task` became a link
// to baton (ADR 0012).
package config

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Space is one place where tasks live, with its own tracker and accounts. The first space is the work one: its
// gh_orgs are the work account's organizations; the second space's repos folder holds the personal account.
type Space struct {
	Name         string   `toml:"name"`          // default by position: work, personal, then the root's folder
	Root         string   `toml:"root"`          // one folder per task: its worktrees, the agents' working folder (and its note until it moves to notes)
	Repos        string   `toml:"repos"`         // where the main clones live (its .envrc picks the account)
	Notes        string   `toml:"notes"`         // the notes vault (tasks/<id>/<id>.md, epics/<id>/<id>.md); "" keeps the notes in root (ADR 0007)
	Tracker      string   `toml:"tracker"`       // github | azure | none
	BranchPrefix string   `toml:"branch_prefix"` // the branch task new creates: <prefix>/<ticket>/<slug>
	GHOrgs       []string `toml:"gh_orgs"`       // GitHub organizations of this space's account
	Azure        Azure    `toml:"azure"`         // Azure Boards, when tracker = "azure"
	Inbox        string   `toml:"inbox"`         // task capture's file outside a task; default the root's parent's Inbox.md
}

// Azure is a space's Azure Boards project.
type Azure struct {
	Org     string `toml:"org"`
	Project string `toml:"project"`
}

// Role is one role agent's runtime settings (implementer, reviewer, tester, controller); empty: the account default.
type Role struct {
	Model    string `toml:"model"`
	Effort   string `toml:"effort"`
	Window1M bool   `toml:"window_1m"` // keep the 1M context window (role agents run with 200k)
	Brief    string `toml:"brief"`     // appended to the role's part of its briefing (company tools, house rules)
}

// Check is one preflight check: a shell command run before the tester starts; when it fails (non-zero exit, or it
// runs past its timeout) Message is a problem only the user can fix, and the tester waits (blocked: env).
type Check struct {
	Name    string   `toml:"name"`    // what it checks ("VPN"); the message's default
	Command string   `toml:"command"` // run with sh -c in the task's folder
	Message string   `toml:"message"` // the line the user sees when it fails; default: "<name> failed"
	Spaces  []string `toml:"spaces"`  // the spaces it runs in (by name); empty: every space
	Timeout int      `toml:"timeout"` // seconds; 0: 10
}

// Limits are the notes' sizes; 0: the default.
type Limits struct {
	LogKeep int `toml:"log_keep"` // newest Log entries a note keeps
	TaskKB  int `toml:"task_kb"`  // TASK.md size limit
	EpicKB  int `toml:"epic_kb"`  // EPIC.md size limit
}

// WatchConfig is the watch daemon's timing in seconds; 0: the default.
type WatchConfig struct {
	Interval      int `toml:"interval"`
	SyncEvery     int `toml:"sync_every"`
	AutoparkEvery int `toml:"autopark_every"`
	PRCacheTTL    int `toml:"pr_cache_ttl"`
}

// Config is the whole configuration file. A zero value is a setting the file leaves out: the environment or the
// default decides it.
type Config struct {
	File string `toml:"-"` // the file it was read from; "" without one
	// DefaultSpaces: the file names no space, Spaces are Default's (config show tells the source).
	DefaultSpaces bool            `toml:"-"`
	Mux           string          `toml:"mux"`         // herdr | tmux | none
	TmuxSocket    string          `toml:"tmux_socket"` // mux = "tmux": the server's socket name (tmux -L); "" the default server
	Runtime       string          `toml:"runtime"`     // claude
	ClaudeDirs    []string        `toml:"claude_dirs"`
	Notify        *bool           `toml:"notify"`
	Visual        *bool           `toml:"visual"`
	Panels        *bool           `toml:"panels"`
	Limits        Limits          `toml:"limits"`
	Roles         map[string]Role `toml:"roles"`
	Watch         WatchConfig     `toml:"watch"`
	Layout        string          `toml:"layout"`     // auto (workspaces when the multiplexer has groups, else tabs) | tabs
	WIPLimit      int             `toml:"wip_limit"`  // tasks of an epic open at once before open warns; 0: 3
	ParkHours     int             `toml:"park_hours"` // idle hours before autopark closes a task's screen; 0: 8
	WorkName      string          `toml:"work_name"`  // the work account's name in the board's header; default work
	Bootstrap     string          `toml:"bootstrap"`  // run in every new worktree (dependencies, .env links); "" none
	HubDirs       []string        `toml:"hub_dirs"`   // the folders whose repositories the hub lists; default the spaces' repos
	Spaces        []Space         `toml:"spaces"`
	Preflight     []Check         `toml:"preflight"`
}

// Roles are the role agents a [roles.<name>] table may name.
var Roles = []string{"implementer", "reviewer", "tester", "controller"}

//go:embed template.toml
var template []byte

// Template is the commented config.toml `baton config init` writes.
func Template() []byte { return bytes.Clone(template) }

// ErrExists is Init's answer when the file is already there.
var ErrExists = errors.New("already exists")

// Init writes the Template to path, creating its folder; it never overwrites a file.
func Init(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s %w (baton config check validates it)", path, ErrExists)
	}
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	_, err = f.Write(template)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path) // never leave half a template that later fails to parse
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// Default is what baton uses without a config file: one space under ~/baton.
func Default(home string) Config {
	return Config{Spaces: []Space{{
		Name: "default", Root: filepath.Join(home, "baton", "tasks"),
		Notes: filepath.Join(home, "baton", "notes"), Tracker: "none", BranchPrefix: "feature",
	}}}
}

// Path is the config file's location: BATON_CONFIG, else $XDG_CONFIG_HOME/baton/config.toml, else
// ~/.config/baton/config.toml; "" when none can be named (no HOME).
func Path(getenv func(string) string) string {
	if p := getenv("BATON_CONFIG"); p != "" {
		return p
	}
	if d := getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "baton", "config.toml")
	}
	if h := getenv("HOME"); h != "" {
		return filepath.Join(h, ".config", "baton", "config.toml")
	}
	return ""
}

// Dir is baton's config folder, the one holding the config file Path names (its roles/ and templates/ override the
// embedded ones); "" when Path is.
func Dir(getenv func(string) string) string {
	if p := Path(getenv); p != "" {
		return filepath.Dir(p)
	}
	return ""
}

// Load reads the config file Path names. A missing file is Default; a file that does not parse or is not valid is an
// error (never a silent fall back: other roots would take the notes).
func Load(getenv func(string) string) (Config, error) {
	p := Path(getenv)
	if p == "" {
		return Default(getenv("HOME")), nil
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(getenv("HOME")), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", p, err)
	}
	return Parse(b, p, getenv)
}

// Parse decodes and validates a config file's bytes; file names it in errors. Paths get ~ and $VARS expanded, spaces
// without a name get one by position, and a file without spaces gets Default's.
func Parse(b []byte, file string, getenv func(string) string) (Config, error) {
	var c Config
	md, err := toml.Decode(string(b), &c)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", file, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		keys := make([]string, len(und))
		for i, k := range und {
			keys[i] = k.String()
		}
		return Config{}, fmt.Errorf("%s: unknown key %s", where(b, file, und[0].String()), strings.Join(keys, ", "))
	}
	c.File = file
	home := getenv("HOME")
	var bad error // the first path that does not expand to an absolute one: a relative root follows the cwd
	badKey := ""
	exp := func(key, p string) string {
		x, err := expand(p, home, getenv)
		if err != nil && bad == nil {
			bad, badKey = fmt.Errorf("%s = %q: %w", key, p, err), key
		}
		return x
	}
	for i := range c.ClaudeDirs {
		c.ClaudeDirs[i] = exp("claude_dirs", c.ClaudeDirs[i])
	}
	for i := range c.HubDirs {
		c.HubDirs[i] = exp("hub_dirs", c.HubDirs[i])
	}
	c.Bootstrap = exp("bootstrap", c.Bootstrap)
	for i := range c.Spaces {
		s := &c.Spaces[i]
		at := fmt.Sprintf("spaces[%d].", i)
		s.Root, s.Repos, s.Notes = exp(at+"root", s.Root), exp(at+"repos", s.Repos), exp(at+"notes", s.Notes)
		s.Inbox = exp(at+"inbox", s.Inbox)
		if s.Name == "" {
			s.Name = positional(i, s.Root)
		}
	}
	if bad != nil {
		return Config{}, fmt.Errorf("%s: %w", where(b, file, badKey), bad)
	}
	if err := c.validate(); err != nil {
		var ke keyErr
		_ = errors.As(err, &ke)
		return Config{}, fmt.Errorf("%s: %w", where(b, file, ke.key), err)
	}
	if len(c.Spaces) == 0 {
		c.Spaces, c.DefaultSpaces = Default(home).Spaces, true
	}
	return c, nil
}

func (c Config) validate() error {
	oneOf := func(key, what, v string, ok ...string) error {
		if v == "" {
			return nil
		}
		for _, o := range ok {
			if v == o {
				return nil
			}
		}
		return keyErr{key, fmt.Errorf("%s = %q: want one of %s", what, v, strings.Join(ok, ", "))}
	}
	if err := oneOf("mux", "mux", c.Mux, "herdr", "tmux", "none"); err != nil {
		return err
	}
	if err := oneOf("layout", "layout", c.Layout, "auto", "tabs"); err != nil {
		return err
	}
	if err := oneOf("runtime", "runtime", c.Runtime, "claude"); err != nil {
		return err
	}
	names := make([]string, 0, len(c.Roles))
	for n := range c.Roles {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := oneOf("roles."+n, "[roles."+n+"]", n, Roles...); err != nil {
			return err
		}
	}
	for k, v := range map[string]int{"limits.log_keep": c.Limits.LogKeep, "limits.task_kb": c.Limits.TaskKB,
		"limits.epic_kb": c.Limits.EpicKB, "watch.interval": c.Watch.Interval, "watch.sync_every": c.Watch.SyncEvery,
		"watch.autopark_every": c.Watch.AutoparkEvery, "watch.pr_cache_ttl": c.Watch.PRCacheTTL} {
		if v < 0 {
			return keyErr{k, fmt.Errorf("%s = %d: must not be negative", k, v)}
		}
	}
	for i, p := range c.Preflight {
		at := fmt.Sprintf("preflight[%d]", i)
		key := at
		if p.Name != "" {
			at += " (" + p.Name + ")"
		}
		if strings.TrimSpace(p.Command) == "" {
			return keyErr{key + ".command", fmt.Errorf("%s: command is required", at)}
		}
		if p.Name == "" && p.Message == "" {
			return keyErr{key, fmt.Errorf("%s: name or message is required (the line the user sees when it fails)", at)}
		}
		for _, sp := range p.Spaces {
			if !c.hasSpace(sp) {
				return keyErr{key + ".spaces", fmt.Errorf("%s: spaces: %q is not a space of this file", at, sp)}
			}
		}
		if p.Timeout < 0 {
			return keyErr{key + ".timeout", fmt.Errorf("%s: timeout = %d: must not be negative", at, p.Timeout)}
		}
	}
	seen, roots, azure := map[string]bool{}, map[string]bool{}, ""
	for i, s := range c.Spaces {
		at, key := fmt.Sprintf("spaces[%d] (%s)", i, s.Name), fmt.Sprintf("spaces[%d]", i)
		if s.Root == "" {
			return keyErr{key + ".root", fmt.Errorf("%s: root is required", at)}
		}
		if seen[s.Name] {
			return keyErr{key + ".name", fmt.Errorf("%s: the name is repeated", at)}
		}
		if roots[filepath.Clean(s.Root)] {
			return keyErr{key + ".root", fmt.Errorf("%s: root %s is another space's", at, s.Root)}
		}
		seen[s.Name], roots[filepath.Clean(s.Root)] = true, true
		if s.Notes != "" {
			// the vault holds notes only: code under it would be indexed, notes under root mix with the worktrees
			n, r := filepath.Clean(s.Notes), filepath.Clean(s.Root)
			if n == r || within(n, r) || within(r, n) {
				return keyErr{key + ".notes", fmt.Errorf("%s: notes %s and root %s must be apart (neither inside the other)", at, s.Notes, s.Root)}
			}
			if roots[n] {
				return keyErr{key + ".notes", fmt.Errorf("%s: notes %s is another space's", at, s.Notes)}
			}
			roots[n] = true
		}
		if err := oneOf(key+".tracker", at+": tracker", s.Tracker, "github", "azure", "none"); err != nil {
			return err
		}
		if (s.Azure != Azure{}) && s.Tracker != "azure" {
			return keyErr{key + ".azure", fmt.Errorf("%s: [azure] needs tracker = \"azure\"", at)}
		}
		if s.Tracker != "azure" {
			continue
		}
		if s.Azure.Org == "" || s.Azure.Project == "" {
			return keyErr{key + ".tracker", fmt.Errorf("%s: tracker = \"azure\" needs azure.org and azure.project", at)}
		}
		if azure != "" {
			return keyErr{key + ".tracker", fmt.Errorf("%s: only one space may use azure (%s does)", at, azure)}
		}
		azure = s.Name
	}
	return nil
}

// within says whether path p is inside folder dir.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, "../")
}

// hasSpace says whether a preflight check may name the space: one of the file's spaces, or, when the file has none
// (the roots come from BATON_ROOTS or the default), any name.
func (c Config) hasSpace(name string) bool {
	if len(c.Spaces) == 0 {
		return true
	}
	for _, s := range c.Spaces {
		if s.Name == name {
			return true
		}
	}
	return false
}

// positional is a space's name when the file or BATON_SPACES gives none: the order the bash task passes the roots.
func positional(i int, root string) string {
	switch i {
	case 0:
		return "work"
	case 1:
		return "personal"
	}
	return filepath.Base(root)
}

// expand turns a leading ~ into home and $VAR / ${VAR} into their values. An empty path stays empty (not set); any
// other must come out absolute, and an unset or empty variable (HOME for ~ too) is an error, never a shorter path.
func expand(p, home string, getenv func(string) string) (string, error) {
	if p == "" {
		return "", nil
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home == "" {
			return "", errors.New("HOME is not set")
		}
		p = home + p[1:]
	}
	var unset []string
	x := os.Expand(p, func(k string) string {
		v := getenv(k)
		if v == "" {
			unset = append(unset, "$"+k)
		}
		return v
	})
	if len(unset) > 0 {
		return "", fmt.Errorf("%s not set", strings.Join(unset, ", "))
	}
	if !filepath.IsAbs(x) {
		return "", errors.New("not an absolute path (start it with /, ~ or $HOME)")
	}
	return x, nil
}

// keyErr is a config error and the key it is about ("spaces[1].root", "mux"): Parse puts the key's line in front.
type keyErr struct {
	key string
	err error
}

func (e keyErr) Error() string { return e.err.Error() }
func (e keyErr) Unwrap() error { return e.err }

// where is "file:line" for the key's line in the file (b), or its table's when the key is not written (a required
// one missing), or the file alone when neither is found.
func where(b []byte, file, key string) string {
	lines := keyLines(b)
	for k := key; k != ""; {
		if n, ok := lines[k]; ok {
			return fmt.Sprintf("%s:%d", file, n)
		}
		i := strings.LastIndexAny(k, ".[")
		if i < 0 {
			break
		}
		k = k[:i]
	}
	return file
}

// keyLines maps the keys of a TOML file to their line: "mux", "limits.task_kb", "spaces[1]" (the table's header),
// "spaces[1].root", "spaces[1].azure.org" (dotted key or sub-table), and each also without its index ("spaces.root":
// its first line), the way the decoder names an unknown key. A line inside a multi-line string is not a key.
func keyLines(b []byte) map[string]int {
	m := map[string]int{}
	set := func(k string, n int) {
		if _, ok := m[k]; !ok {
			m[k] = n
		}
	}
	join := func(t, k string) string {
		if t == "" {
			return k
		}
		return t + "." + k
	}
	count := map[string]int{} // arrays of tables: how many elements so far
	table, plain, quote := "", "", ""
	for i, l := range strings.Split(string(b), "\n") {
		n, t := i+1, strings.TrimSpace(l)
		if quote != "" {
			if strings.Count(t, quote)%2 == 1 {
				quote = ""
			}
			continue
		}
		switch {
		case t == "" || strings.HasPrefix(t, "#"):
		case strings.HasPrefix(t, "[["):
			name, _, _ := strings.Cut(strings.TrimPrefix(t, "[["), "]]")
			name = strings.TrimSpace(name)
			table, plain = fmt.Sprintf("%s[%d]", name, count[name]), name
			count[name]++
			set(table, n)
			set(plain, n)
		case strings.HasPrefix(t, "["):
			name, _, _ := strings.Cut(strings.TrimPrefix(t, "["), "]")
			name = strings.TrimSpace(name)
			table, plain = name, name
			best := ""
			for arr := range count { // a sub-table of the last element: [spaces.azure] after [[spaces]]
				if strings.HasPrefix(name, arr+".") && len(arr) > len(best) {
					best = arr
				}
			}
			if best != "" {
				table = fmt.Sprintf("%s[%d]%s", best, count[best]-1, name[len(best):])
			}
			set(table, n)
			set(plain, n)
		default:
			k, v, ok := strings.Cut(t, "=")
			k = strings.TrimSpace(k)
			if !ok || k == "" || strings.Trim(k, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-.") != "" {
				continue
			}
			set(join(table, k), n)
			set(join(plain, k), n)
			for _, q := range []string{`"""`, "'''"} {
				if strings.Count(v, q)%2 == 1 {
					quote = q
				}
			}
		}
	}
	return m
}
