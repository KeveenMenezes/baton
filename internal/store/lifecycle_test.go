package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewTaskAndEpic(t *testing.T) {
	work, home := t.TempDir(), t.TempDir()
	vault := filepath.Join(home, "vault")
	s := New([]string{work, home}, vault) // root 0 has a vault, root 1 not
	r := s.NewTask(0, "t1")
	if r.Dir != filepath.Join(work, "t1") || r.Note != VaultTask(vault, "t1") || r.NoteDir != filepath.Dir(r.Note) {
		t.Errorf("vault task: %+v", r)
	}
	r = s.NewTask(1, "t2")
	if r.Note != OldTask(home, "t2") || r.NoteDir != r.Dir {
		t.Errorf("old task: %+v", r)
	}
	// an existing task wins, wherever it is
	if _, err := CreateNote(OldTask(work, "t3"), "# t3\n"); err != nil {
		t.Fatal(err)
	}
	if r := s.NewTask(0, "t3"); r.Note != OldTask(work, "t3") {
		t.Errorf("existing task: %+v", r)
	}
	if d, n := s.NewEpic(0, "e1"); d != filepath.Join(work, "_epics", "e1") || n != VaultEpic(vault, "e1") {
		t.Errorf("vault epic: %s %s", d, n)
	}
	if _, err := CreateNote(OldEpic(work, "e2"), "# e2\n"); err != nil {
		t.Fatal(err)
	}
	if _, n := s.NewEpic(0, "e2"); n != OldEpic(work, "e2") {
		t.Errorf("old epic in a vault space: %s", n)
	}
	if _, n := s.NewEpic(1, "e3"); n != OldEpic(home, "e3") {
		t.Errorf("old epic: %s", n)
	}
	if got := s.RootOf(VaultTask(vault, "t1")); got != 0 {
		t.Errorf("RootOf vault note = %d", got)
	}
	if got := s.RootOf(filepath.Join(home, "t2", "app")); got != 1 {
		t.Errorf("RootOf worktree = %d", got)
	}
	if got := s.RootOf(t.TempDir()); got != -1 {
		t.Errorf("RootOf elsewhere = %d", got)
	}
	if ids := s.TaskIDs(0); len(ids) != 1 || ids[0] != "t3" {
		t.Errorf("TaskIDs = %v", ids)
	}
}

func TestLifeFiles(t *testing.T) {
	d := t.TempDir()
	n := filepath.Join(d, "a", "n.md")
	if ok, err := CreateNote(n, "one\n"); !ok || err != nil {
		t.Fatalf("create: %v %v", ok, err)
	}
	if ok, err := CreateNote(n, "two\n"); ok || err != nil || mustRead(t, n) != "one\n" {
		t.Errorf("an existing note was replaced: %v %v", ok, err)
	}
	g := filepath.Join(d, ".claude", "settings.json")
	if err := WriteFile(g, "{}\n"); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1, 0)
	if err := os.Chtimes(g, old, old); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(g, "{}\n"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(g); !fi.ModTime().Equal(old) {
		t.Error("an unchanged file was written")
	}
	l := filepath.Join(d, "t1", "app")
	if err := Link(d, l); err != nil || !IsLink(l) || !Exists(l) {
		t.Fatalf("link: %v", err)
	}
	if err := Unlink(d); err == nil {
		t.Error("Unlink removed a folder")
	}
	if err := Unlink(l); err != nil || Exists(l) {
		t.Errorf("unlink: %v", err)
	}
	if IsRepo(d) {
		t.Error("a plain folder is a repo")
	}
	s := New([]string{d})
	in := filepath.Join(d, "Inbox.md")
	for _, x := range []string{"- a", "- b\n"} {
		if err := s.AppendInbox(in, x); err != nil {
			t.Fatal(err)
		}
	}
	if got := mustRead(t, in); got != "# Inbox\n\n- a\n- b\n" {
		t.Errorf("inbox: %q", got)
	}
	if err := s.EditNote(n, func(x string) string { return x + "two\n" }); err != nil || mustRead(t, n) != "one\ntwo\n" {
		t.Errorf("EditNote: %v", err)
	}
}
