package memory

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateVault = flag.Bool("update-vault", false, "rewrite the golden files of the vault's views")

func goldenVault(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", "vault", name)
	if *updateVault {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the golden file (go test -update-vault):\n%s", name, got)
	}
}

func TestTasksBaseGolden(t *testing.T) {
	goldenVault(t, "tasks.base", TasksBase())
	goldenVault(t, "epic-tasks.base.md", EpicTasksView)
	for _, want := range []string{"name: Open by stage", "name: Open by epic", "name: Parked", "name: Closed", `file.inFolder("tasks")`} {
		if !strings.Contains(TasksBase(), want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(TasksBase(), "\t") || strings.Contains(EpicTasksView, "\t") {
		t.Error("YAML takes no tabs")
	}
}

func TestEpicWithView(t *testing.T) {
	block := "## Tasks\n<!-- tasks:start -->\n- `t1` active — x\n<!-- tasks:end -->\n\n## Shared decisions\n"
	for _, c := range []struct{ in, want string }{
		{"# e\n\n" + block, "# e\n\n## Tasks\n" + EpicTasksView + "\n## Shared decisions\n"},
		{"# e\n\n## Tasks\n<!-- tasks:start -->\n<!-- tasks:end -->", "# e\n\n## Tasks\n" + EpicTasksView},
		{"# e\nno block\n", "# e\nno block\n"},
		{"# e\n<!-- tasks:start -->\nno end\n", "# e\n<!-- tasks:start -->\nno end\n"},
		{"# e\nsee <!-- tasks:start --> inline <!-- tasks:end -->\n", "# e\nsee <!-- tasks:start --> inline <!-- tasks:end -->\n"},
	} {
		got := EpicWithView(c.in)
		if got != c.want {
			t.Errorf("%q →\n%q\nwant\n%q", c.in, got, c.want)
		}
		if EpicWithView(got) != got {
			t.Errorf("not idempotent: %q", got)
		}
	}
}

// Ported from fm_list and fm_list_add (dotfiles bin/task): their cases in task/tests/unit.sh.
func TestLists(t *testing.T) {
	n := "---\ntitle: x\n---\n# x\n"
	n1 := AddToList(n, "repos", false, "api", "", "web", "api")
	if n1 != "---\ntitle: x\nrepos: [api, web]\n---\n# x\n" {
		t.Errorf("add: %q", n1)
	}
	if AddToList(n1, "repos", false, "web") != n1 || AddToList(n, "repos", false) != n {
		t.Error("an unchanged or empty list is not written")
	}
	n2 := AddToList(n1, "prs", true, "https://g/o/r/pull/7")
	if !strings.Contains(n2, "\nprs: [\"https://g/o/r/pull/7\"]\n") {
		t.Errorf("quoted: %q", n2)
	}
	if got := FrontMatterList(AddToList(n2, "prs", true, "https://g/o/r/pull/8"), "prs"); strings.Join(got, " ") != "https://g/o/r/pull/7 https://g/o/r/pull/8" {
		t.Errorf("list: %v", got)
	}
	if FrontMatterList("# none\n", "repos") != nil || AddToList("# none\n", "repos", false, "a") != "# none\n" {
		t.Error("a note without front matter")
	}
}

func TestTaskForVault(t *testing.T) {
	for _, c := range []struct {
		in, state string
		repos     []string
		want      string
	}{
		{"---\nstatus: active\nepic: e\n---\n", "check", []string{"api"}, "---\nstage: check\nepic: e\nrepos: [api]\n---\n"},
		{"---\nstatus: active\n---\n", "", nil, "---\nstage: \"\"\n---\n"},
		{"---\nstatus: done\n---\n", "discarded", nil, "---\nstage: discarded\n---\n"},
		{"---\nstatus: closed\nclosed: 2026-01-02\n---\n", "ship", nil, "---\nstage: done\nclosed: 2026-01-02\n---\n"},
		{"---\nstage: build\nrepos: [a]\n---\n", "ship", []string{"a", "b"}, "---\nstage: build\nrepos: [a, b]\n---\n"},
		{"# no front matter\n", "build", []string{"a"}, "# no front matter\n"},
	} {
		got := TaskForVault(c.in, c.state, c.repos)
		if got != c.want {
			t.Errorf("%q →\n%q\nwant %q", c.in, got, c.want)
		}
		if TaskForVault(got, "other", c.repos) != got {
			t.Errorf("not idempotent: %q", got)
		}
	}
}

// f1: a note whose properties Obsidian rewrote (a bare "stage:", block lists) gets each key once on the next CLI
// write, and its list items are kept.
func TestObsidianRewrittenFrontMatter(t *testing.T) {
	note := "---\ntitle: x\nstage:\nrepos:\n  - baton\n  - dotfiles\nprs:\n- \"https://x/pull/1\"\ntags: [task]\n---\n# x\n- not front matter\n"
	if got := FrontMatterList(note, "repos"); strings.Join(got, ",") != "baton,dotfiles" {
		t.Errorf("repos read as %q", got)
	}
	if got := FrontMatterList(note, "prs"); strings.Join(got, ",") != "https://x/pull/1" {
		t.Errorf("prs read as %q", got)
	}
	got := AddToList(SetTaskStage(note, "build"), "repos", false, "api")
	got = AddToList(got, "prs", true, "https://x/pull/2")
	want := "---\ntitle: x\nstage: build\nrepos: [baton, dotfiles, api]\nprs: [\"https://x/pull/1\", \"https://x/pull/2\"]\ntags: [task]\n---\n# x\n- not front matter\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if d := DelFrontMatter(note, "repos"); strings.Contains(d, "baton") || !strings.Contains(d, "prs:\n") {
		t.Errorf("del of a block list:\n%s", d)
	}
}
