package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestSpaces(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
		want []string
	}{
		{"by position", map[string]string{"BATON_ROOTS": "/w:/p:/x/third"}, []string{"work", "personal", "third"}},
		{"named", map[string]string{"BATON_ROOTS": "/w:/p", "BATON_SPACES": "wiipo:home"}, []string{"wiipo", "home"}},
		{"fewer names", map[string]string{"BATON_ROOTS": "/w:/p", "BATON_SPACES": "wiipo"}, []string{"wiipo", "personal"}},
	}
	for _, c := range cases {
		e := FromEnv(env(c.vars), Config{})
		if !reflect.DeepEqual(e.Spaces, c.want) {
			t.Errorf("%s: spaces %v, want %v", c.name, e.Spaces, c.want)
		}
	}
}

func TestClaudeDirsAndHerdr(t *testing.T) {
	e := FromEnv(env(map[string]string{"BATON_ROOTS": "/w", "HOME": "/h"}), Config{})
	if !reflect.DeepEqual(e.ClaudeDirs, []string{"/h/.claude"}) || e.Herdr != "herdr" || e.Mux != "herdr" {
		t.Errorf("defaults: %+v", e)
	}
	e = FromEnv(env(map[string]string{"BATON_ROOTS": "/w", "HOME": "/h", "CLAUDE_CONFIG_DIR": "/h/.claude-work/"}), Config{})
	if !reflect.DeepEqual(e.ClaudeDirs, []string{"/h/.claude", "/h/.claude-work"}) {
		t.Errorf("CLAUDE_CONFIG_DIR: %v", e.ClaudeDirs)
	}
	e = FromEnv(env(map[string]string{"BATON_ROOTS": "/w", "TASK_CLAUDE_DIRS": "/a /b", "HERDR_BIN_PATH": "/bin/h", "BATON_MUX": "none"}), Config{})
	if !reflect.DeepEqual(e.ClaudeDirs, []string{"/a", "/b"}) || e.Herdr != "/bin/h" || e.Mux != "none" {
		t.Errorf("set: %+v", e)
	}
}

func TestScreen(t *testing.T) {
	s := FromEnv(env(map[string]string{"HOME": "/h"}), Config{}).Screen
	if s.Record || !s.Notify || !s.Visual || s.RolesDir != "" || s.AgentKind != "claude" || s.Window1M["reviewer"] {
		t.Errorf("defaults: %+v", s)
	}
	s = FromEnv(env(map[string]string{"HOME": "/h", "BATON_EFFECTS_ONLY": "1", "TASK_NOTIFY": "0", "TASK_VISUAL": "0",
		"TASK_DOTFILES": "/d", "TASK_MODEL_reviewer": "opus", "TASK_EFFORT_tester": "low", "TASK_1M_implementer": "1",
		"TASK_BRIEF_SUFFIX": " ok"}), Config{}).Screen
	if !s.Record || s.Notify || s.Visual || s.RolesDir != "" || s.Model["reviewer"] != "opus" ||
		s.Effort["tester"] != "low" || !s.Window1M["implementer"] || s.BriefSuffix != " ok" {
		t.Errorf("set: %+v", s)
	}
	if s := FromEnv(env(map[string]string{"TASK_ROLES_DIR": "/r", "TASK_DOTFILES": "/d"}), Config{}).Screen; s.RolesDir != "/r" {
		t.Errorf("TASK_ROLES_DIR: %q", s.RolesDir)
	}
}

const full = `
mux = "none"
runtime = "claude"
claude_dirs = ["~/.claude", "$XDG/claude"]
notify = false
[[spaces]]
root = "~/w/tasks"
repos = "~/w/projects"
tracker = "azure"
gh_orgs = ["acme"]
azure = { org = "acme-org", project = "Acme" }
[[spaces]]
root = "/p/tasks"
repos = "${HOME}/p/projects"
tracker = "github"
[[spaces]]
name = "lab"
root = "/x/third"
[limits]
log_keep = 5
[roles.reviewer]
model = "opus"
window_1m = true
[watch]
interval = 30
pr_cache_ttl = 120
`

var vars = env(map[string]string{"HOME": "/h", "XDG": "/xdg"})

func TestParse(t *testing.T) {
	c, err := Parse([]byte(full), "c.toml", vars)
	if err != nil {
		t.Fatal(err)
	}
	if c.File != "c.toml" || c.Mux != "none" || c.Notify == nil || *c.Notify || c.Visual != nil {
		t.Errorf("top: %+v", c)
	}
	if !reflect.DeepEqual(c.ClaudeDirs, []string{"/h/.claude", "/xdg/claude"}) {
		t.Errorf("claude_dirs: %v", c.ClaudeDirs)
	}
	names := []string{c.Spaces[0].Name, c.Spaces[1].Name, c.Spaces[2].Name}
	if !reflect.DeepEqual(names, []string{"work", "personal", "lab"}) {
		t.Errorf("names: %v", names)
	}
	if c.Spaces[0].Root != "/h/w/tasks" || c.Spaces[1].Repos != "/h/p/projects" || c.Spaces[0].Azure.Project != "Acme" {
		t.Errorf("spaces: %+v", c.Spaces)
	}
	if c.Limits.LogKeep != 5 || !c.Roles["reviewer"].Window1M || c.Watch.Interval != 30 {
		t.Errorf("tables: %+v %+v %+v", c.Limits, c.Roles, c.Watch)
	}
}

func TestParseInvalid(t *testing.T) {
	// at: the error starts with the file and the line of the key it is about (4c: "refused with the file/line")
	cases := []struct{ name, at, toml, want string }{
		{"syntax", "c.toml", `mux = `, "c.toml"},
		{"unknown key", "c.toml:2:", "mux = \"none\"\ncolour = 1", "unknown key colour"},
		{"unknown space key", "c.toml:3:", "[[spaces]]\nroot = \"/w\"\nrot = 1", "unknown key spaces.rot"},
		{"mux", "c.toml:1:", `mux = "screen"`, `mux = "screen"`},
		{"mux", "c.toml:1:", `mux = "screen"`, `mux = "screen"`},
		{"preflight without command", "c.toml:1:", "[[preflight]]\nname = \"VPN\"", "preflight[0] (VPN): command is required"},
		{"preflight without name or message", "c.toml:1:", "[[preflight]]\ncommand = \"true\"", "name or message is required"},
		{"preflight negative timeout", "c.toml:4:", "[[preflight]]\nname = \"x\"\ncommand = \"true\"\ntimeout = -1", "timeout = -1"},
		{"preflight unknown space", "c.toml:7:", "[[spaces]]\nname = \"w\"\nroot = \"/a\"\n[[preflight]]\nname = \"x\"\ncommand = \"true\"\nspaces = [\"work\"]", `"work" is not a space`},
		{"relative root", "c.toml:2:", "[[spaces]]\nroot = \"notes\"", `spaces[0].root = "notes": not an absolute path`},
		{"dot root", "c.toml:2:", "[[spaces]]\nroot = \"./notes\"", "not an absolute path"},
		{"unset var root", "c.toml:2:", "[[spaces]]\nroot = \"$UNSET/tasks\"", `spaces[0].root = "$UNSET/tasks": $UNSET not set`},
		{"unset braced var", "c.toml:3:", "[[spaces]]\nroot = \"/a\"\nrepos = \"${NOPE}/p\"", "spaces[0].repos = \"${NOPE}/p\": $NOPE not set"},
		{"relative claude dir", "c.toml:1:", `claude_dirs = ["claude"]`, `claude_dirs = "claude"`},
		{"runtime", "c.toml:1:", `runtime = "codex"`, `runtime = "codex"`},
		{"role", "c.toml:1:", "[roles.boss]\nmodel = \"x\"", "[roles.boss]"},
		{"negative", "c.toml:2:", "[limits]\nlog_keep = -1", "limits.log_keep = -1"},
		{"no root", "c.toml:1:", "[[spaces]]\nname = \"w\"", "root is required"},
		{"same name", "c.toml:5:", "[[spaces]]\nname = \"w\"\nroot = \"/a\"\n[[spaces]]\nname = \"w\"\nroot = \"/b\"", "name is repeated"},
		{"same root", "c.toml:4:", "[[spaces]]\nroot = \"/a\"\n[[spaces]]\nroot = \"/a/\"", "another space's"},
		{"tracker", "c.toml:3:", "[[spaces]]\nroot = \"/a\"\ntracker = \"jira\"", `tracker = "jira"`},
		{"azure without org", "c.toml:3:", "[[spaces]]\nroot = \"/a\"\ntracker = \"azure\"", "needs azure.org"},
		{"azure table elsewhere", "c.toml:3:", "[[spaces]]\nroot = \"/a\"\nazure = { org = \"o\", project = \"p\" }", `needs tracker = "azure"`},
		{"two azure", "c.toml:7:", "[[spaces]]\nroot = \"/a\"\ntracker = \"azure\"\nazure = { org = \"o\", project = \"p\" }\n" +
			"[[spaces]]\nroot = \"/b\"\ntracker = \"azure\"\nazure = { org = \"o\", project = \"q\" }", "only one space may use azure"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(c.toml), "c.toml", vars)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), c.at) {
			t.Errorf("%s: %v, want %s … %q", c.name, err, c.at, c.want)
		}
	}
}

func TestKeyLines(t *testing.T) {
	b := []byte(`# comment
mux = "tmux"
[limits]
task_kb = 12
[[spaces]]
name = "work"
azure.org = "o"
[[spaces]]
root = "/b"
[spaces.azure]
project = "p"
[[preflight]]
command = """
fake = 1
"""
name = "x"
`)
	got := keyLines(b)
	for k, n := range map[string]int{"mux": 2, "limits": 3, "limits.task_kb": 4, "spaces[0]": 5, "spaces": 5,
		"spaces[0].name": 6, "spaces.name": 6, "spaces[0].azure.org": 7, "spaces[1]": 8, "spaces[1].root": 9,
		"spaces.root": 9, "spaces[1].azure": 10, "spaces[1].azure.project": 11, "preflight[0].command": 13,
		"preflight[0].name": 16} {
		if got[k] != n {
			t.Errorf("%s: line %d, want %d", k, got[k], n)
		}
	}
	if _, ok := got["preflight[0].fake"]; ok {
		t.Errorf("a line of a multi-line string is a key: %v", got)
	}
	if w := where(b, "c.toml", "spaces[1].tracker"); w != "c.toml:8" {
		t.Errorf("a key not written points at its table: %s", w)
	}
	if w := where(b, "c.toml", "watch.interval"); w != "c.toml" {
		t.Errorf("nothing written: %s", w)
	}
}

func TestParsePreflightAndTmux(t *testing.T) {
	b := []byte("mux = \"tmux\"\ntmux_socket = \"baton\"\n[[spaces]]\nname = \"work\"\nroot = \"/a\"\n" +
		"[[preflight]]\nname = \"VPN\"\ncommand = \"true\"\nspaces = [\"work\"]\n" +
		"[[preflight]]\ncommand = \"nc -z 127.0.0.1 1\"\nmessage = \"tunnel down\"\ntimeout = 3\n" +
		"[roles.tester]\nbrief = \"use the db tool\"\n")
	c, err := Parse(b, "c.toml", vars)
	if err != nil {
		t.Fatal(err)
	}
	if c.Mux != "tmux" || c.TmuxSocket != "baton" || len(c.Preflight) != 2 || c.Preflight[1].Timeout != 3 {
		t.Errorf("%+v", c)
	}
	e := FromEnv(env(map[string]string{"HOME": "/h", "TASK_BRIEF_reviewer": "from env"}), c)
	if e.Mux != "tmux" || e.TmuxSocket != "baton" || len(e.Preflight.Checks) != 2 || e.Preflight.Off {
		t.Errorf("env: %+v", e)
	}
	if e.Screen.Brief["tester"] != "use the db tool" || e.Screen.Brief["reviewer"] != "from env" {
		t.Errorf("brief: %v", e.Screen.Brief)
	}
	off := FromEnv(env(map[string]string{"HOME": "/h", "TASK_PREFLIGHT": "off", "TASK_PREFLIGHT_FAIL": "VPN off"}), c)
	if !off.Preflight.Off || off.Preflight.Fail != "VPN off" {
		t.Errorf("off: %+v", off.Preflight)
	}
}

func TestFileWithoutSpacesShowsDefault(t *testing.T) {
	c, err := Parse([]byte("notify = false\n"), "c.toml", vars)
	if err != nil || !c.DefaultSpaces {
		t.Fatalf("%+v %v", c, err)
	}
	if e := FromEnv(env(map[string]string{"HOME": "/h"}), c); e.Sources["spaces"] != "default" || e.Sources["notify"] != "file" {
		t.Errorf("sources %v", e.Sources)
	}
}

func TestParseTildeWithoutHome(t *testing.T) {
	_, err := Parse([]byte("[[spaces]]\nroot = \"~/tasks\""), "c.toml", env(map[string]string{}))
	if err == nil || !strings.Contains(err.Error(), "HOME is not set") {
		t.Errorf("~ without HOME: %v", err)
	}
}

func TestParseNoSpacesIsDefault(t *testing.T) {
	c, err := Parse([]byte(`mux = "none"`), "c.toml", vars)
	if err != nil || len(c.Spaces) != 1 || c.Spaces[0].Root != "/h/baton/tasks" || c.Spaces[0].Notes != "/h/baton/notes" {
		t.Fatalf("%v %+v", err, c.Spaces)
	}
}

func TestTemplateParses(t *testing.T) {
	c, err := Parse(Template(), "template.toml", vars)
	if err != nil || len(c.Spaces) != 1 || c.Spaces[0].Root != "/h/Documents/work/tasks" {
		t.Fatalf("%v %+v", err, c)
	}
}

func TestPath(t *testing.T) {
	cases := []struct {
		vars map[string]string
		want string
	}{
		{map[string]string{"BATON_CONFIG": "/c.toml", "XDG_CONFIG_HOME": "/x", "HOME": "/h"}, "/c.toml"},
		{map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"}, "/x/baton/config.toml"},
		{map[string]string{"HOME": "/h"}, "/h/.config/baton/config.toml"},
		{map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := Path(env(c.vars)); got != c.want {
			t.Errorf("%v: %q, want %q", c.vars, got, c.want)
		}
		if want := filepath.Dir(c.want); c.want != "" && Dir(env(c.vars)) != want || c.want == "" && Dir(env(c.vars)) != "" {
			t.Errorf("Dir %v: %q, want %q", c.vars, Dir(env(c.vars)), want)
		}
	}
}

func TestLoadAndInit(t *testing.T) {
	dir := t.TempDir()
	get := env(map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": dir})
	c, err := Load(get)
	if err != nil || c.File != "" || c.Spaces[0].Name != "default" {
		t.Fatalf("missing file: %v %+v", err, c)
	}
	p := Path(get)
	if err := Init(p); err != nil {
		t.Fatal(err)
	}
	if err := Init(p); !errors.Is(err, ErrExists) {
		t.Fatalf("second init: %v", err)
	}
	if c, err = Load(get); err != nil || c.File != p || c.Spaces[0].Name != "work" {
		t.Fatalf("after init: %v %+v", err, c)
	}
	if err := os.WriteFile(p, []byte("mux = 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(get); err == nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("broken file: %v", err)
	}
}

func TestFromEnvFile(t *testing.T) {
	c, err := Parse([]byte(full), "c.toml", vars)
	if err != nil {
		t.Fatal(err)
	}
	e := FromEnv(env(map[string]string{"HOME": "/h"}), c)
	if !reflect.DeepEqual(e.Roots, []string{"/h/w/tasks", "/p/tasks", "/x/third"}) ||
		!reflect.DeepEqual(e.Spaces, []string{"work", "personal", "lab"}) {
		t.Errorf("spaces: %v %v", e.Roots, e.Spaces)
	}
	if e.Mux != "none" || e.LogKeep != 5 || e.TaskKB != 12 || e.Screen.Notify || !e.Screen.Visual ||
		e.Screen.Model["reviewer"] != "opus" || !e.Screen.Window1M["reviewer"] || e.Screen.Window1M["tester"] ||
		e.Watch.Interval != 30 || e.Watch.PRTTL != 120 || e.Tracker.PRCacheTTL != 120 {
		t.Errorf("settings: %+v", e)
	}
	if !reflect.DeepEqual(e.Tracker.WorkGHOrgs, []string{"acme"}) || e.Tracker.PersonalDir != "/h/p/projects" ||
		e.Tracker.AdoOrg != "acme-org" || e.Tracker.AdoProject != "Acme" {
		t.Errorf("tracker: %+v", e.Tracker)
	}
	want := map[string]string{"spaces": "file", "mux": "file", "limits.task_kb": "default", "notify": "file",
		"roles.reviewer.model": "file", "tracker.azure_org": "file", "runtime": "file"}
	for k, v := range want {
		if e.Sources[k] != v {
			t.Errorf("source %s: %q, want %q", k, e.Sources[k], v)
		}
	}
}

func TestFromEnvWins(t *testing.T) {
	c, err := Parse([]byte(full), "c.toml", vars)
	if err != nil {
		t.Fatal(err)
	}
	e := FromEnv(env(map[string]string{"HOME": "/h", "BATON_ROOTS": "/w:/p", "BATON_MUX": "herdr", "TASK_LOG_KEEP": "3",
		"TASK_NOTIFY": "1", "TASK_MODEL_reviewer": "sonnet", "TASK_1M_reviewer": "0", "TASK_WATCH_INTERVAL": "10",
		"TASK_PR_CACHE_TTL": "0"}), c)
	if !reflect.DeepEqual(e.Roots, []string{"/w", "/p"}) || !reflect.DeepEqual(e.Spaces, []string{"work", "personal"}) {
		t.Errorf("roots: %v %v", e.Roots, e.Spaces)
	}
	// with BATON_ROOTS the file's spaces are left out whole: no accounts from them
	if len(e.Tracker.WorkGHOrgs) != 0 || e.Tracker.PersonalDir != "/h" || e.Tracker.AdoOrg != "" {
		t.Errorf("tracker from the file's spaces: %+v", e.Tracker)
	}
	if e.Mux != "herdr" || e.LogKeep != 3 || !e.Screen.Notify || e.Screen.Model["reviewer"] != "sonnet" ||
		e.Screen.Window1M["reviewer"] || e.Watch.Interval != 10 || e.Watch.PRTTL != 0 || e.Tracker.PRCacheTTL != 0 {
		t.Errorf("settings: %+v", e)
	}
	for k, v := range map[string]string{"spaces": "env BATON_ROOTS", "mux": "env BATON_MUX", "limits.log_keep": "env TASK_LOG_KEEP",
		"roles.reviewer.window_1m": "env TASK_1M_reviewer", "watch.interval": "env TASK_WATCH_INTERVAL"} {
		if e.Sources[k] != v {
			t.Errorf("source %s: %q, want %q", k, e.Sources[k], v)
		}
	}
}

func TestSettings(t *testing.T) {
	e := FromEnv(env(map[string]string{"HOME": "/h"}), Default("/h"))
	got := map[string]Setting{}
	for _, s := range e.Settings() {
		got[s.Key] = s
	}
	if s := got["spaces"]; s.Value != "default=/h/baton/tasks" || s.Source != "default" {
		t.Errorf("spaces: %+v", s)
	}
	if s := got["notes"]; s.Value != "default=/h/baton/notes" || s.Source != "default" {
		t.Errorf("notes: %+v", s)
	}
	if s := got["mux"]; s.Value != "herdr" || s.Source != "default" {
		t.Errorf("mux: %+v", s)
	}
	if len(got) != 13+4*len(Roles)+4+4+5 {
		t.Errorf("%d settings", len(got))
	}
}

// The settings config.sh held (layout, WIP, park hours, the work name, the bootstrap, the hub's folders, a space's
// inbox) come from the file; the environment still wins.
func TestScreenSettingsFromFile(t *testing.T) {
	c, err := Parse([]byte(`layout = "tabs"
wip_limit = 5
park_hours = 4
work_name = "acme"
bootstrap = "~/boot.sh"
hub_dirs = ["~/code"]
[[spaces]]
root = "/h/tasks"
inbox = "~/In.md"
`), "c.toml", vars)
	if err != nil {
		t.Fatal(err)
	}
	e := FromEnv(env(map[string]string{"HOME": "/h"}), c)
	if e.Screen.Layout != "tabs" || e.Screen.WIPLimit != 5 || e.UI.WIPLimit != 5 || e.Screen.ParkHours != 4 ||
		e.UI.WorkName != "acme" || e.Life.Bootstrap != "/h/boot.sh" || strings.Join(e.UI.HubDirs, ":") != "/h/code" ||
		e.Life.Inboxes[0] != "/h/In.md" || e.Sources["layout"] != "file" {
		t.Errorf("from the file: %+v %+v %+v", e.Screen, e.UI, e.Life)
	}
	e = FromEnv(env(map[string]string{"HOME": "/h", "TASK_LAYOUT": "auto", "TASK_WIP_LIMIT": "2"}), c)
	if e.Screen.Layout != "auto" || e.UI.WIPLimit != 2 || e.Sources["wip_limit"] != "env TASK_WIP_LIMIT" {
		t.Errorf("the environment wins: %+v %+v", e.Screen, e.UI)
	}
	if _, err := Parse([]byte(`layout = "grid"`), "c.toml", vars); err == nil || !strings.Contains(err.Error(), "layout") {
		t.Errorf("bad layout: %v", err)
	}
}

func TestNotesApartFromRoot(t *testing.T) {
	for _, tc := range []struct {
		notes string
		bad   bool
	}{
		{"/h/notes", false},
		{"/h/tasks", true},       // the same folder
		{"/h/tasks/notes", true}, // the vault inside the code
		{"/h", true},             // the code inside the vault
		{"/h/tasks-notes", false},
	} {
		_, err := Parse([]byte("[[spaces]]\nroot = \"/h/tasks\"\nnotes = \""+tc.notes+"\""), "c.toml", vars)
		if (err != nil) != tc.bad {
			t.Errorf("notes %s: %v", tc.notes, err)
		}
	}
}

func TestNotesByPosition(t *testing.T) {
	e := FromEnv(env(map[string]string{"BATON_ROOTS": "/w:/p", "BATON_NOTES": ":/pn"}), Config{})
	if len(e.Notes) != 2 || e.Notes[0] != "" || e.Notes[1] != "/pn" {
		t.Errorf("notes: %q", e.Notes)
	}
	e = FromEnv(env(map[string]string{"BATON_ROOTS": "/w:"}), Config{}) // a trailing empty root (no personal space)
	if len(e.Roots) != 1 || len(e.Notes) != 1 || e.Notes[0] != "" {
		t.Errorf("roots %q notes %q", e.Roots, e.Notes)
	}
	c, _ := Parse([]byte("[[spaces]]\nroot = \"/w\"\nnotes = \"/wn\""), "c.toml", vars)
	if e := FromEnv(env(map[string]string{}), c); len(e.Notes) != 1 || e.Notes[0] != "/wn" {
		t.Errorf("file notes: %q", e.Notes)
	}
}
