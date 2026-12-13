package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// vaultFixture is fixture with a vault for the root (BATON_NOTES) and a fake multiplexer.
func vaultFixture(t *testing.T) (dir, vault string, m *fake.Mux, run func(args ...string) (int, string, string)) {
	t.Helper()
	vault = t.TempDir()
	dir, run = fixture(t, map[string]string{"BATON_NOTES": vault})
	m = &fake.Mux{}
	host.Mux = m
	return dir, vault, m, run
}

func TestDoctorMigrate(t *testing.T) {
	dir, vault, m, run := vaultFixture(t)
	ok := must(t)
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte("---\nstatus: active\nepic: e1\n---\n"+taskMD), 0o644); err != nil {
		t.Fatal(err)
	}
	ok(run("stage", "t1", "build"))
	ok(run("accept", "t1", "add", "it works", "--step", "run it"))
	_ = os.MkdirAll(filepath.Join(dir, "repo", "sub"), 0o755)
	nd := filepath.Join(vault, "tasks", "t1")

	if code, _, _ := run("doctor", "migrate"); code == 0 {
		t.Error("an id or --all is needed")
	}
	out := ok(run("doctor", "migrate", "t1"))
	if !strings.Contains(out, "task t1: 2 step(s)") || !strings.Contains(out, "dry run: nothing changed") {
		t.Errorf("dry run:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "TASK.md")); err != nil {
		t.Fatal("the dry run moved the note")
	}

	// an agent working in the task's folder: refused, nothing moves (a3)
	m.Agents = []mux.Agent{{PaneID: "p1", Name: "t1-impl", Status: "working", Cwd: filepath.Join(dir, "repo")}}
	code, out, _ := run("doctor", "migrate", "t1", "--apply")
	if code == 0 || !strings.Contains(out, "t1-impl is working") || !strings.Contains(out, "left as they are: t1") {
		t.Errorf("busy: %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "TASK.md")); err != nil {
		t.Fatal("a busy task moved")
	}

	// an idle live session still holds the old note (f2): refused too, unless --include-idle, which lists it to restart
	m.Agents[0].Status = "idle"
	code, out, _ = run("doctor", "migrate", "--all", "--apply")
	if code == 0 || !strings.Contains(out, "t1-impl is idle") || !strings.Contains(out, "--include-idle") {
		t.Errorf("idle: %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "TASK.md")); err != nil {
		t.Fatal("a task with an idle live agent moved")
	}
	out = ok(run("doctor", "migrate", "--all", "--apply", "--include-idle"))
	if !strings.Contains(out, "restart these sessions now (they still hold the old note): t1-impl is idle") {
		t.Errorf("--include-idle:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(nd, "t1.md")); err != nil {
		t.Fatal("not migrated")
	}
	if _, err := os.Stat(filepath.Join(dir, "TASK.md")); err == nil {
		t.Fatal("the old note stays")
	}
	if out := ok(run("doctor", "migrate", "t1", "--apply")); !strings.Contains(out, "already in the vault") {
		t.Errorf("again:\n%s", out)
	}

	// the cycle works on the migrated task, from its code folder (the fixture's working folder) (a1)
	ok(run("ready", ".", "build", "--note", "plan: x", "--check", "no: small"))
	ok(run("approve", "."))
	ok(run("finding", ".", "add", "minor", "x.go:1", "a nit"))
	ok(run("log", ".", "a line"))
	if s := state(t, nd); s["plan_approved"] != true {
		t.Errorf("state in the vault: %v", s)
	}
	n := readFile(nd, "t1.md")
	for _, want := range []string{"notes moved to the vault", "a line", "- todo a1: it works", "plan approved"} {
		if !strings.Contains(n+readFile(nd, "t1.log.md"), want) {
			t.Errorf("no %q in the vault note:\n%s", want, n)
		}
	}
	if out := ok(run("list", "e1", "--json")); !strings.Contains(out, `"t1"`) {
		t.Errorf("list by the epic (a wikilink now):\n%s", out)
	}
	if !strings.Contains(n, "epic: \"[[e1]]\"") {
		t.Errorf("epic as a wikilink:\n%s", n)
	}
	if out := ok(run("lint", "t1")); !strings.HasPrefix(out, "ok ") {
		t.Errorf("lint: %q", out)
	}
	if out := ok(run("summary", "--line", dir)); !strings.Contains(out, "build") {
		t.Errorf("summary from the code folder: %q", out)
	}
}

// doctor vault writes bases/tasks.base (a dry run first, then nothing to do); doctor migrate --apply writes it too.
func TestDoctorVault(t *testing.T) {
	_, vault, _, run := vaultFixture(t)
	ok := must(t)
	base := filepath.Join(vault, "bases", "tasks.base")
	if out := ok(run("doctor", "vault")); !strings.Contains(out, "vault: write ") {
		t.Errorf("dry run:\n%s", out)
	}
	if _, err := os.Stat(base); err == nil {
		t.Fatal("the dry run wrote")
	}
	ok(run("doctor", "vault", "--apply"))
	if b, err := os.ReadFile(base); err != nil || !strings.Contains(string(b), "name: Open by stage") {
		t.Fatalf("tasks.base: %v\n%s", err, b)
	}
	if out := ok(run("doctor", "vault", "--apply")); !strings.Contains(out, "is up to date") {
		t.Errorf("again:\n%s", out)
	}
	if code, _, _ := run("doctor", "vault", "--all"); code == 0 {
		t.Error("vault takes only --apply")
	}
	_ = os.Remove(base)
	ok(run("doctor", "migrate", "--all", "--apply"))
	if _, err := os.Stat(base); err != nil {
		t.Error("migrate --apply writes the vault's base")
	}
	if out := ok(run("help")); !strings.Contains(out, "doctor vault") {
		t.Errorf("help:\n%s", out)
	}
}
