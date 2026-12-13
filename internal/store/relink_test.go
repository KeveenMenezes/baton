package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeProject(t *testing.T) {
	for in, want := range map[string]string{"/Users/me/tasks/x.y": "-Users-me-tasks-x-y", "/a/b": "-a-b"} {
		if got := ClaudeProject(in); got != want {
			t.Errorf("ClaudeProject(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenameVaultNote(t *testing.T) {
	v := t.TempDir()
	n := VaultTask(v, "old")
	if err := os.MkdirAll(filepath.Dir(n), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(n, []byte("# old\n\n## Log\nOlder entries: [[old.log]].\n"), 0o644)
	_ = os.WriteFile(filepath.Join(filepath.Dir(n), "old.log.md"), []byte("x\n"), 0o644)
	s := New([]string{t.TempDir()}, v)
	nn, err := s.RenameVaultNote(n, "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(nn)
	if nn != VaultTask(v, "new") || !strings.Contains(string(b), "[[new.log]]") ||
		!exists(filepath.Join(v, "tasks", "new", "new.log.md")) || exists(filepath.Dir(n)) {
		t.Errorf("renamed: %s\n%s", nn, b)
	}
	if _, err := s.RenameVaultNote(nn, "new", "new"); err == nil {
		t.Errorf("renaming onto an existing folder: no error")
	}
}

func TestMoveRestAndTranscripts(t *testing.T) {
	root := t.TempDir()
	dir, nd := filepath.Join(root, "a"), filepath.Join(root, "b")
	_ = os.MkdirAll(filepath.Join(dir, ".task"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "TASK.md"), []byte("x"), 0o644)
	if err := MoveRest(dir, nd); err != nil {
		t.Fatal(err)
	}
	if !IsLink(dir) || !exists(filepath.Join(nd, "TASK.md")) || !exists(filepath.Join(nd, ".task")) {
		t.Errorf("MoveRest left %v", Subdirs(root))
	}
	c := t.TempDir()
	for _, p := range []string{"-x", "-x-api", "-xy"} {
		_ = os.MkdirAll(filepath.Join(c, "projects", p), 0o755)
	}
	got := Transcripts([]string{c, c}, "-x", []string{"api", "web"})
	if len(got) != 2 {
		t.Errorf("Transcripts = %v", got)
	}
	if err := MoveTranscript(got[0], filepath.Join(c, "projects", "-z")); err != nil || !IsLink(got[0]) {
		t.Errorf("MoveTranscript: %v", err)
	}
}
