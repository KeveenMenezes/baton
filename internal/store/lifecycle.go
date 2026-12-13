package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The files the life-cycle commands (new, add-repo, close, epic new, capture) write besides the cycle state: a new
// note, the code folder's CLAUDE.md and .claude/settings.json, the links to a branch checked out elsewhere, the
// inbox. Each write is atomic; a note already there is never replaced (task new on an existing task only adds).

// NewTask is where a new task id of space i goes: its code folder under the root and its note in the space's vault
// (the old layout's TASK.md when the space has none), unless the task already exists in either layout.
// Ported from task_md and task_dir (dotfiles task/epic.sh, bin/task).
func (s *Store) NewTask(i int, id string) Ref {
	if r, ok := s.lookup(id); ok {
		return r
	}
	d := filepath.Join(s.Roots[i], id)
	if v := s.Vault(i); v != "" {
		n := VaultTask(v, id)
		return Ref{ID: id, Dir: d, NoteDir: filepath.Dir(n), Note: n}
	}
	return Ref{ID: id, Dir: d, NoteDir: d, Note: OldTask(s.Roots[i], id)}
}

// NewEpic is where epic id of space i lives: its code folder (<root>/_epics/<id>, the controller's) and its note
// (the one there, else where a new one goes: the vault's when the space has one).
// Ported from epic_md and epic_dir (dotfiles task/epic.sh).
func (s *Store) NewEpic(i int, id string) (dir, note string) {
	dir = filepath.Join(s.Roots[i], "_epics", id)
	if v := s.Vault(i); v != "" && (isFile(VaultEpic(v, id)) || !isFile(OldEpic(s.Roots[i], id))) {
		return dir, VaultEpic(v, id)
	}
	return dir, OldEpic(s.Roots[i], id)
}

// EditNote rewrites a note under its lock with fn; an unchanged note is not written (keeps the mtime: the task's
// idle clock).
func (s *Store) EditNote(note string, fn func(string) string) error { return s.editField(note, fn) }

// CreateNote writes a new note (and its folders); a note already there is left as it is (false).
func CreateNote(path, text string) (bool, error) {
	if exists(path) {
		return false, nil
	}
	if err := writeAtomicMode(path, []byte(text), ".note-", 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// WriteFile writes a generated file (CLAUDE.md, .claude/settings.json) and its folders, only when it changes.
func WriteFile(path, text string) error {
	if b, err := os.ReadFile(path); err == nil && string(b) == text {
		return nil
	}
	return writeAtomicMode(path, []byte(text), ".gen-", 0o644)
}

// MkdirAll makes a folder and its parents.
func MkdirAll(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	return nil
}

// Exists says whether path exists (a link counts, even a dangling one).
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// IsRepo says whether dir is a repository's folder (a worktree, a main clone or a link to one: it has .git).
func IsRepo(dir string) bool { return exists(filepath.Join(dir, ".git")) }

// IsLink says whether path is a symbolic link (a task's link to a branch checked out elsewhere).
func IsLink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// Link makes path a symbolic link to target (its folder made first).
func Link(target, path string) error {
	if err := MkdirAll(filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.Symlink(target, path); err != nil {
		return fmt.Errorf("link %s: %w", path, err)
	}
	return nil
}

// Unlink removes a symbolic link (never what it points to).
func Unlink(path string) error {
	if !IsLink(path) {
		return fmt.Errorf("not a link: %s", path)
	}
	return os.Remove(path)
}

// AppendInbox appends line to an inbox file, created with a "# Inbox" heading when missing, under its lock.
// Ported from cmd_capture (dotfiles bin/task).
func (s *Store) AppendInbox(file, line string) error {
	if err := MkdirAll(filepath.Dir(file)); err != nil {
		return err
	}
	unlock, err := s.lock(file)
	if err != nil {
		return err
	}
	defer unlock()
	if !exists(file) {
		if err := writeAtomicMode(file, []byte("# Inbox\n\n"), ".inbox-", 0o644); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	_, err = f.WriteString(strings.TrimRight(line, "\n") + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// TaskIDs lists the ids of the tasks of root i (the vault's first, then the old ones), as task_ids does.
func (s *Store) TaskIDs(i int) []string {
	var out []string
	for _, r := range s.Tasks() {
		if s.rootOf(r.Dir) == i {
			out = append(out, r.ID)
		}
	}
	return out
}

// rootOf is the index of the root holding a task's code folder (-1 when none).
func (s *Store) rootOf(dir string) int {
	for i, r := range s.Roots {
		if filepath.Clean(r) == filepath.Dir(dir) {
			return i
		}
	}
	return -1
}

// RootOf is the index of the root holding a task or epic code folder, or a note in a root's vault (-1 when none).
func (s *Store) RootOf(path string) int {
	path = filepath.Clean(path)
	for i, r := range s.Roots {
		if within(path, r) {
			return i
		}
		if v := s.Vault(i); v != "" && within(path, v) {
			return i
		}
	}
	return -1
}

// within says whether path is dir or under it.
func within(path, dir string) bool {
	dir = filepath.Clean(dir)
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// ArchiveEpic moves epic id of space i out of the epic lists: its folder to <root>/_epics/_archive/<id> and, in
// the vault, its note's folder to <vault>/epics/_archive/<id>. It returns the archived folder.
// Ported from epic_close (dotfiles task/epic.sh).
func (s *Store) ArchiveEpic(i int, id string) (string, error) {
	dir, note := s.NewEpic(i, id)
	dst := filepath.Join(s.Roots[i], "_epics", "_archive", id)
	if err := rename(dir, dst); err != nil {
		return "", err
	}
	if v := s.Vault(i); v != "" && note == VaultEpic(v, id) {
		if err := rename(filepath.Dir(note), filepath.Join(v, "epics", "_archive", id)); err != nil {
			return dst, err
		}
	}
	return dst, nil
}

// ArchivedEpics is the code folder of every archived epic (<root>/_epics/_archive/<id>), every root.
func (s *Store) ArchivedEpics() []string {
	var out []string
	for _, r := range s.Roots {
		out = append(out, dirs(filepath.Join(r, "_epics", "_archive"))...)
	}
	return out
}

// Rename moves a folder or file (its parent made when missing; across file systems, a copy); a missing src is
// nothing to do and an existing dst an error.
func Rename(src, dst string) error { return rename(src, dst) }

func rename(src, dst string) error {
	if !exists(src) && !IsLink(src) {
		return nil
	}
	if exists(dst) || IsLink(dst) {
		return fmt.Errorf("move %s: %s already exists", src, dst)
	}
	if err := move(src, dst); err != nil {
		return fmt.Errorf("move %s: %w", src, err)
	}
	return nil
}
