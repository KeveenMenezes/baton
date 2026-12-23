package stats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The goldens come from stats.py on the same fixture (testdata/golden.sh): the port is checked against the source.

const frozen = 1797163200 // 2026-12-13 12:00 UTC

// fixture copies testdata/fixture into a temporary root (paths in it as @ROOT@) with the mtimes golden.sh sets.
func fixture(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	src := filepath.Join("testdata", "fixture")
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		dst := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(strings.ReplaceAll(string(b), "@ROOT@", tmp)), 0o644); err != nil {
			return err
		}
		mt := time.Unix(frozen-3600, 0)
		if d.Name() == "old.jsonl" {
			mt = time.Unix(frozen-10*86400, 0)
		}
		return os.Chtimes(dst, mt, mt)
	})
	if err != nil {
		t.Fatal(err)
	}
	return tmp
}

func TestCollectMatchesStatsPy(t *testing.T) {
	sp, err := time.LoadLocation("America/Sao_Paulo") // golden.sh runs with this TZ: the date and naive stamps
	if err != nil {
		t.Skip("no tz database")
	}
	root := fixture(t)
	for _, c := range []struct {
		golden    string
		days      float64
		given, js bool
	}{
		{"statsjson", 7, false, true},
		{"stats", 7, false, false},
		{"statsdays0.05", 0.05, true, false},
	} {
		r := Collect(Options{Roots: []string{root + "/work", root + "/personal"}, ClaudeDirs: []string{root + "/claude"},
			Home: "/home/x", Days: c.days, DaysGiven: c.given, Now: time.Unix(frozen, 0).In(sp)})
		got := r.Text()
		if c.js {
			got = r.JSON() + "\n"
		}
		got = strings.ReplaceAll(got, root, "@ROOT@")
		want, err := os.ReadFile(filepath.Join("testdata", c.golden+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: differs from stats.py\n--- got\n%s\n--- want\n%s", c.golden, got, want)
		}
	}
}

func TestTaskCalls(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		want string
	}{
		{"task log x", "log"},
		{"task accept . list && task log \"d\"", "accept list|log"},
		{"FOO=1 task stage . build", "stage"},
		{"cd x && /usr/bin/task epic sync e1", "epic sync"},
		{"echo task nope", ""},
		{"task map . set api done; task pr . open", "map set|pr open"},
		{"task accept .", "accept"},
		{"task review-finding . X", "review-finding"},
		{"(task status --json)", "status"},
		{"x | task  list", "list"},
		{"tasks list", ""},
		{"baton ready . check && baton finding . set f1 fixed", "ready|finding set"},
		{"cd ~/baton && make check", ""},
	} {
		if got := strings.Join(TaskCalls(c.cmd), "|"); got != c.want {
			t.Errorf("TaskCalls(%q) = %q, want %q", c.cmd, got, c.want)
		}
	}
}

func TestPython(t *testing.T) {
	for f, want := range map[float64]string{7: "7.0", 0.8: "0.8", 1e-5: "1e-05", 1e16: "1e+16", 1234567: "1234567.0", -2.5: "-2.5", 0: "0.0"} {
		if got := repr(f); got != want {
			t.Errorf("repr(%v) = %q, want %q", f, got, want)
		}
	}
	for _, c := range []struct {
		x    float64
		n    int
		want float64
	}{{0.25, 1, 0.2}, {0.35, 1, 0.3}, {2.675, 2, 2.67}, {1.5, 0, 2}, {0.125, 2, 0.12}} {
		if got := round(c.x, c.n); got != c.want {
			t.Errorf("round(%v, %d) = %v, want %v", c.x, c.n, got, c.want)
		}
	}
	if got := quote("\u00e9 \"x\"\n\U0001F600\x7f"); got != `"\u00e9 \"x\"\n\ud83d\ude00\u007f"` {
		t.Errorf("quote = %s", got)
	}
	if got := dump(obj{{"a", obj{}}, {"b", []any{}}, {"c", []any{1, pyFloat(2)}}}); got != "{\n \"a\": {},\n \"b\": [],\n \"c\": [\n  1,\n  2.0\n ]\n}" {
		t.Errorf("dump = %q", got)
	}
}

// decodeFile skips what json.load(open(…, encoding="utf-8")) raises on (f2): data after the value, bytes that are
// not UTF-8; whitespace after the value is fine.
func TestDecodeFile(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		body string
		ok   bool
	}{
		{`{"stage": "build"}`, true},
		{"{\"stage\": \"build\"}\n \t\r\n", true},
		{`{"stage": "build"}{"stage": "ship"}`, false},
		{"{\"stage\": \"build\"}\nx", false},
		{"{\"stage\": \"bu\xffild\"}", false},
		{``, false},
	} {
		p := filepath.Join(dir, "state.json")
		if err := os.WriteFile(p, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := decodeFile(p, &v); (err == nil) != c.ok {
			t.Errorf("%q: err = %v, want ok %v", c.body, err, c.ok)
		}
	}
}
