package store

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The order bash's glob gives under en_US.UTF-8 on macOS (checked with `for e in ./*`).
func TestSortLikeGlob(t *testing.T) {
	got := []string{"Zeta", "baton", "a.c", "DuckStore.AWS", "_x", "ab", "a-b", "A1", "a_d", "alpha"}
	SortLikeGlob(got)
	want := []string{"_x", "a_d", "a-b", "a.c", "A1", "ab", "alpha", "baton", "DuckStore.AWS", "Zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestRepos(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"wiipo-b/.git", "Api/.git", "notes", ".hidden/.git"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "linked.git"), nil, 0o644)
	if err := os.MkdirAll(filepath.Join(dir, "wt"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "wt", ".git"), []byte("gitdir: x"), 0o644) // a worktree's .git is a file
	if got := Repos(dir); !reflect.DeepEqual(got, []string{"Api", "wiipo-b", "wt"}) {
		t.Errorf("Repos = %v", got)
	}
}

func TestSessionFile(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	f := filepath.Join(b, "projects", "-x", "u1.jsonl")
	_ = os.MkdirAll(filepath.Dir(f), 0o755)
	_ = os.WriteFile(f, nil, 0o644)
	if got := SessionFile([]string{a, b}, "u1"); got != f {
		t.Errorf("got %q", got)
	}
	if SessionFile([]string{a, b}, "") != "" || SessionFile([]string{a}, "u1") != "" {
		t.Error("expected none")
	}
}

func TestEpic(t *testing.T) {
	r1, r2 := t.TempDir(), t.TempDir()
	_ = os.MkdirAll(filepath.Join(r2, "_epics", "6608-fees"), 0o755)
	_ = os.WriteFile(filepath.Join(r2, "_epics", "6608-fees", "EPIC.md"), []byte("---\nref: 6608\n---\n# e\n"), 0o644)
	s := &Store{Roots: []string{r1, r2}}
	if i, id, ok := s.Epic("6608-fees"); !ok || i != 1 || id != "6608-fees" {
		t.Errorf("by id: %d %q %v", i, id, ok)
	}
	if i, id, ok := s.Epic("6608"); !ok || i != 1 || id != "6608-fees" {
		t.Errorf("by ref: %d %q %v", i, id, ok)
	}
	if _, _, ok := s.Epic("nope"); ok {
		t.Error("nope found")
	}
}
