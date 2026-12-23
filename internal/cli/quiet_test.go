package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

func TestQuietLine(t *testing.T) {
	const blue, amber, off = "\x1b[38;2;41;184;219m", "\x1b[33m", "\x1b[0m"
	info := func(s string) string { return blue + "▸" + off + " " + s + "\n" }
	warn := func(s string) string { return amber + "!" + off + " " + s + "\n" }
	for _, c := range []struct {
		name, in  string
		code      int
		err, outw string
	}{
		{"nothing", "", 0, "", ""},
		{"the last info", info("a") + info("b"), 0, "▸ b\n", ""},
		{"warnings first", info("a") + warn("w") + warn("v") + info("b"), 0, "! w · v · b\n", ""},
		{"an error", info("a") + warn("w") + "task: no\n  because\n", 1, "task: no because · w\n", ""},
		{"a refusal", warn("busy"), 1, "! busy\n", ""},
		{"commands to run", "# start it\ncd x\n" + info("ready"), 0, "▸ ready\n", "# start it\ncd x\n"},
	} {
		fixture(t, nil)
		q := &quietWriter{}
		_, _ = q.Write([]byte(c.in))
		var out, errw bytes.Buffer
		q.flush(c.code, &out, &errw)
		if errw.String() != c.err || out.String() != c.outw {
			t.Errorf("%s: stderr %q, want %q; stdout %q, want %q", c.name, errw.String(), c.err, out.String(), c.outw)
		}
	}
}

// BATON_QUIET is for one command: it is dropped from the process, so what the command starts is not quiet.
func TestQuietRun(t *testing.T) {
	_, run := fixture(t, map[string]string{"BATON_QUIET": "1"})
	var gone []string
	host.Unsetenv = func(k string) { gone = append(gone, k) }
	if code, _, errw := run("stage", "t1", "build"); code != 0 || strings.Count(errw, "\n") != 1 || strings.Contains(errw, "\x1b") {
		t.Errorf("quiet stage: %d %q", code, errw)
	}
	if len(gone) != 1 || gone[0] != "BATON_QUIET" {
		t.Errorf("dropped from the environment: %v", gone)
	}
	if code, _, errw := run("stage", "nope"); code == 0 || strings.Count(errw, "\n") != 1 || !strings.HasPrefix(errw, "task: ") {
		t.Errorf("quiet error: %d %q", code, errw)
	}
}

func TestNoColorsOffTerminal(t *testing.T) {
	_, run := fixture(t, nil)
	if _, _, errw := run("stage", "t1", "build"); !strings.HasPrefix(errw, "▸ t1: build") {
		t.Errorf("stderr: %q", errw)
	}
}

// Enter on a folder of the hub: its workspace, made once; the folder of a task opens the task.
func TestOpenFolder(t *testing.T) {
	dir, run := fixture(t, nil)
	m := &fake.Mux{Workspaces: []mux.Workspace{{ID: "w1", Label: "other"}}}
	host.Mux = m
	p := filepath.Join(t.TempDir(), "proj")
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	ok := must(t)
	if out := ok(run("open", p)); !strings.Contains(out, "workspace created: proj") {
		t.Errorf("open a folder: %q", out)
	}
	ok(run("open", p))
	calls := strings.Join(m.Calls, "\n")
	if strings.Count(calls, "workspace proj") != 1 || strings.Count(calls, "focus w10") != 2 {
		t.Errorf("calls:\n%s", calls)
	}
	// another folder with the same name: its own workspace, not the first one's
	p2 := filepath.Join(t.TempDir(), "personal", "proj")
	if err := os.MkdirAll(p2, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"workspace created: personal/proj", "workspace: personal/proj"} {
		if out := ok(run("open", p2)); !strings.Contains(out, want) {
			t.Errorf("open the namesake: %q, want %q", out, want)
		}
	}
	if out := ok(run("open", p)); !strings.Contains(out, "workspace: proj") {
		t.Errorf("open the first again: %q", out)
	}
	if code, _, errw := run("open", p+"/none"); code == 0 || !strings.Contains(errw, "no folder") {
		t.Errorf("a missing folder: %d %q", code, errw)
	}
	ok(run("open", dir, "--no-agent"))
	if calls := strings.Join(m.Calls, "\n"); strings.Count(calls, "workspace proj") != 1 || !strings.Contains(calls, "t1") {
		t.Errorf("a task's folder:\n%s", calls)
	}
}
