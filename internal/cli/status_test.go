package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const activeMD = "---\ntitle: \"A task\"\nstatus: active\nepic: env\nsession_implementer: s-impl\n---\n" + taskMD

func statusFixture(t *testing.T, herdr string) (string, func(args ...string) (int, string, string)) {
	t.Helper()
	bin, _ := filepath.Abs(herdr)
	dir, run := fixture(t, map[string]string{"HERDR_BIN_PATH": bin, "BATON_SPACES": "work"})
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(activeMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "api", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, run
}

func TestListJSON(t *testing.T) {
	dir, run := statusFixture(t, "../mux/herdr/testdata/herdr")
	code, out, errw := run("list", "--json")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	for _, want := range []string{`"id": "t1"`, `"title": "A task"`, `"space": "work"`, `"dir": "` + dir + `"`,
		`"repos": [` + "\n      \"api\"\n    ]", `"tab": "t1"`, `"workspace": "w1"`, `"open": true`,
		`"implementer": "idle"`, `"tester": null`, `"agents": "working"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	_, txt, _ := run("list")
	if txt != "●  env  t1  impl:idle  A task\n" {
		t.Errorf("list text %q", txt)
	}
}

func TestStatusJSONHerdrMissing(t *testing.T) {
	_, run := statusFixture(t, "testdata/no-herdr")
	code, out, errw := run("status", "--json")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errw)
	}
	for _, want := range []string{`"open": false`, `"roles": {}`, `"next": "Write the code."`, `"stage": null`, `"column": "planned"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
}

func TestStatusFilters(t *testing.T) {
	_, run := statusFixture(t, "../mux/herdr/testdata/herdr")
	if code, _, errw := run("status", "nope"); code == 0 || !strings.Contains(errw, "epic not found: nope (task epic list)") {
		t.Errorf("code %d: %s", code, errw)
	}
	if _, out, _ := run("status", "--json", "--all"); !strings.Contains(out, `"id": "t1"`) {
		t.Errorf("--all: %s", out)
	}
	_, txt, _ := run("status")
	if !strings.Contains(txt, "▸ env") || !strings.Contains(txt, "(1 open)") || !strings.Contains(txt, "next: Write the code.") {
		t.Errorf("status text %q", txt)
	}
}
