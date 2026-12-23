package e2e

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// baton and fakeClaude (testdata/fakeclaude, the claude of the worlds) are built once for the package (TestMain).
var baton, fakeClaude string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "baton-e2e-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	baton = filepath.Join(dir, "baton")
	_, here, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(here), "..", "..")
	fakeClaude = filepath.Join(dir, "fakeclaude")
	for bin, pkg := range map[string]string{baton: "./cmd/baton", fakeClaude: "./internal/e2e/testdata/fakeclaude"} {
		b := exec.Command("go", "build", "-o", bin, pkg)
		b.Dir = root
		if out, err := b.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: build %s: %v\n%s", pkg, err, out)
			return 1
		}
	}
	return m.Run()
}

// world is one temp folder with everything a run needs: the task root, a home, a cache, a bin folder with fakes.
type world struct {
	t    *testing.T
	T    string // the temp folder, symlinks resolved (macOS /var → /private/var)
	Root string // the task root (the work space)
	Bin  string
	env  map[string]string
}

// newWorld lays out the folders and the environment every run shares: never this machine's config, cache, herdr or
// gh; the effects that need a screen off.
func newWorld(t *testing.T) *world {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, T: d, Root: filepath.Join(d, "root"), Bin: filepath.Join(d, "bin")}
	for _, p := range []string{w.Root, w.Bin, filepath.Join(d, "home"), filepath.Join(d, "cache"), filepath.Join(d, "projects")} {
		must(t, os.MkdirAll(p, 0o755))
	}
	w.script("herdr", "#!/bin/sh\nexit 1\n") // herdr down unless a test says otherwise
	must(t, os.Symlink(fakeClaude, filepath.Join(w.Bin, "claude")))
	must(t, os.Symlink(baton, filepath.Join(w.Bin, "baton"))) // what the hooks and the agents call
	must(t, os.Symlink(baton, filepath.Join(w.Bin, "task")))
	must(t, os.MkdirAll(filepath.Join(d, "tmp"), 0o755))
	w.env = map[string]string{
		"HOME":              filepath.Join(d, "home"),
		"XDG_CACHE_HOME":    filepath.Join(d, "cache"),
		"XDG_CONFIG_HOME":   filepath.Join(d, "home", ".config"),
		"PATH":              w.Bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HERDR_BIN_PATH":    filepath.Join(w.Bin, "herdr"),
		"BATON_CONFIG":      filepath.Join(d, "no-config.toml"),
		"BATON_ROOTS":       w.Root,
		"BATON_PROG":        "task",
		"TASK_DIRENV":       "0",
		"TASK_NOTIFY":       "0",
		"TASK_CYCLE_ROLES":  "0",
		"TASK_VISUAL":       "0",
		"TASK_LOG_KEEP":     "4",
		"TASK_PREFLIGHT":    "off",
		"TASK_CLAUDE_DIRS":  filepath.Join(d, "claude"),
		"COLUMNS":           "1000",
		"TMPDIR":            filepath.Join(d, "tmp"),
		"XDG_STATE_HOME":    filepath.Join(d, "state"),
		"FAKE_CLAUDE_LOG":   filepath.Join(d, "claude.log"),
		"SHELL":             "/bin/sh",
		"TZ":                "UTC",
		"GIT_CONFIG_GLOBAL": filepath.Join(d, "home", ".gitconfig"),
		"GIT_AUTHOR_NAME":   "e2e", "GIT_AUTHOR_EMAIL": "e2e@example.com",
		"GIT_COMMITTER_NAME": "e2e", "GIT_COMMITTER_EMAIL": "e2e@example.com",
		// fixed dates: the fixture's commits get the same sha in every run (the findings record it)
		"GIT_AUTHOR_DATE": "2026-12-12T10:00:00Z", "GIT_COMMITTER_DATE": "2026-12-12T10:00:00Z",
	}
	return w
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// script writes an executable into the world's bin folder.
func (w *world) script(name, body string) string {
	p := filepath.Join(w.Bin, name)
	must(w.t, os.WriteFile(p, []byte(body), 0o755))
	return p
}

// write writes a file under the world (folders made).
func (w *world) write(rel, body string) string {
	p := filepath.Join(w.T, rel)
	must(w.t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(w.t, os.WriteFile(p, []byte(body), 0o644))
	return p
}

// copyFixture copies testdata/fixture/<name> to dst.
func (w *world) copyFixture(name, dst string) {
	w.t.Helper()
	src := filepath.Join("testdata", "fixture", name)
	must(w.t, filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	}))
}

// gitRepo makes a git repository at dir on branch with one empty commit.
func (w *world) gitRepo(dir, branch string) {
	w.t.Helper()
	for _, args := range [][]string{{"init", "-q", "-b", branch, dir}, {"-C", dir, "commit", "-q", "--allow-empty", "-m", "init"}} {
		c := exec.Command("git", args...)
		c.Env = w.environ(nil)
		if out, err := c.CombinedOutput(); err != nil {
			w.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func (w *world) environ(extra map[string]string) []string {
	m := map[string]string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		// nothing of the caller's task, herdr or baton setup leaks in
		if strings.HasPrefix(k, "TASK_") || strings.HasPrefix(k, "BATON_") || strings.HasPrefix(k, "HERDR") ||
			strings.HasPrefix(k, "TMUX") || k == "GH_TOKEN" || k == "CLAUDE_PROJECT_DIR" || k == "CLAUDECODE" || k == "CLAUDE_CODE_SESSION_ID" {
			continue
		}
		m[k] = kv[len(k)+1:]
	}
	for k, v := range w.env {
		m[k] = v
	}
	for k, v := range extra {
		if v == "\x00" {
			delete(m, k)
			continue
		}
		m[k] = v
	}
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// result is one run.
type result struct {
	Out, Err string
	Code     int
}

// exec runs prog with args in dir, the world's environment plus extra ("\x00" unsets a variable).
func (w *world) exec(dir string, extra map[string]string, prog string, args ...string) result {
	w.t.Helper()
	c := exec.Command(prog, args...)
	c.Dir = dir
	c.Env = w.environ(extra)
	c.Stdin = strings.NewReader("")
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	err := c.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			w.t.Fatalf("run %s %v: %v", prog, args, err)
		}
		code = ee.ExitCode()
	}
	return result{Out: o.String(), Err: e.String(), Code: code}
}

// baton runs the binary under test.
func (w *world) baton(dir string, extra map[string]string, args ...string) result {
	w.t.Helper()
	return w.exec(dir, extra, baton, args...)
}

var masks = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:]{8}([+-][0-9]{4}|Z)`), "AT"},
	{regexp.MustCompile(`"ts": ?[0-9]+`), `"ts":TS`},
	{regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}`), "STAMP"},
	{regexp.MustCompile(`"idle_s": [0-9]+`), `"idle_s": N`},
	{regexp.MustCompile(`"date": "[0-9]{4}-[0-9]{2}-[0-9]{2}"`), `"date": "DAY"`}, // stats: today
}

// mask replaces the world's folder with ROOTDIR and the clock's values with fixed words, so two runs at different
// times and places compare.
func (w *world) mask(s string) string {
	s = strings.ReplaceAll(s, w.T, "ROOTDIR")
	for _, m := range masks {
		s = m.re.ReplaceAllString(s, m.with)
	}
	return s
}

// sortedLines is s's lines in order (stderr is compared as a set: an effect's message may come before or after).
func sortedLines(s string) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	sort.Strings(l)
	return strings.Join(l, "\n")
}
