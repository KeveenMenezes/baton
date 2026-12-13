package store

import (
	"os"
	"path/filepath"
	"testing"
)

// Ported from note.sh's cases (dotfiles task/hooks): the note of a folder in either layout, never a bare <X>/<X>.md.
func TestHookNote(t *testing.T) {
	root := t.TempDir()
	vnote := VaultTask(filepath.Join(root, "vault"), "t2")
	files := map[string]string{
		"code/t1/TASK.md":            "# t1\n",
		"code/t1/docs/docs.md":       "# not a note\n",
		"code/t2/CLAUDE.md":          "x\n" + VaultPointer(vnote) + "\n",
		"vault/tasks/t2/t2.md":       "# t2\n",
		"vault/epics/e2/e2.md":       "# e2\n",
		"code/_epics/e1/EPIC.md":     "# e1\n",
		"code/t3/CLAUDE.md":          VaultPointer(filepath.Join(root, "vault/tasks/other/other.md")) + "\n",
		"code/t3/TASK.md":            "# t3\n",
		"code/t4/repo/.git/HEAD":     "ref: refs/heads/feature/x\n",
		"code/t4/wt/.git":            "gitdir: ../repo/.git\n",
		"code/t4/detached/.git/HEAD": "0123456789abcdef0123456789abcdef01234567\n",
	}
	for p, s := range files {
		p = filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(p string) string { return filepath.Join(root, p) }
	cases := []struct{ folder, project, note, code string }{
		{"code/t1", "", "code/t1/TASK.md", "code/t1"},
		{"code/t1/docs", "", "code/t1/TASK.md", "code/t1"},
		{"code/t2", "", "vault/tasks/t2/t2.md", "code/t2"},
		{"vault/tasks/t2", "", "", ""},
		{"vault/tasks/t2", "code/t2", "vault/tasks/t2/t2.md", "code/t2"},
		{"code/t3", "", "code/t3/TASK.md", "code/t3"}, // the pointer names another id: the old note
		{"code", "", "", ""},
	}
	for _, c := range cases {
		project := ""
		if c.project != "" {
			project = at(c.project)
		}
		n, code := HookNote(at(c.folder), project)
		want, wantCode := "", ""
		if c.note != "" {
			want, wantCode = at(c.note), at(c.code)
		}
		if n != want || code != wantCode {
			t.Errorf("HookNote(%s, %q) = %s %s, want %s %s", c.folder, c.project, n, code, want, wantCode)
		}
	}
	for n, epic := range map[string]bool{"code/t1/TASK.md": false, "code/_epics/e1/EPIC.md": true,
		"vault/epics/e2/e2.md": true, "vault/tasks/t2/t2.md": false} {
		if HookIsEpic(at(n)) != epic {
			t.Errorf("HookIsEpic(%s) != %v", n, epic)
		}
	}
	epics := []struct{ epic, note, code, want string }{
		{"e2", "vault/tasks/t2/t2.md", "code/t2", "vault/epics/e2/e2.md"},
		{"e1", "code/t1/TASK.md", "", "code/_epics/e1/EPIC.md"},
		{"e1", "code/t1/TASK.md", "code/t1", "code/_epics/e1/EPIC.md"},
		{"e9", "code/t1/TASK.md", "", ""},
		{"", "code/t1/TASK.md", "", ""},
	}
	for _, c := range epics {
		code := ""
		if c.code != "" {
			code = at(c.code)
		}
		want := ""
		if c.want != "" {
			want = at(c.want)
		}
		if got := HookEpicNote(c.epic, at(c.note), code); got != want {
			t.Errorf("HookEpicNote(%q, %s) = %q, want %q", c.epic, c.note, got, want)
		}
	}
	if got := Toplevel(at("code/t4/wt/sub/dir")); got != at("code/t4/wt") {
		t.Errorf("Toplevel = %q", got)
	}
	if got := Toplevel(at("code/t1")); got != "" {
		t.Errorf("Toplevel outside a repo = %q", got)
	}
	if b := Branch(at("code/t4/wt")); b != "feature/x" {
		t.Errorf("Branch through a .git file = %q", b)
	}
	if b := Branch(at("code/t4/detached")); b != "" {
		t.Errorf("Branch detached = %q", b)
	}
}

func TestMark(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".task"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		if first, err := Mark(dir, "m"); err != nil || first != want {
			t.Fatalf("Mark %d: %v %v", i, first, err)
		}
	}
	if err := Unmark(dir, "m"); err != nil {
		t.Fatal(err)
	}
	if err := Unmark(dir, "m"); err != nil {
		t.Fatal("Unmark twice:", err)
	}
	if first, _ := Mark(dir, "m"); !first {
		t.Fatal("Mark after Unmark")
	}
}
