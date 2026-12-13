package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Store is the notes folder on disk, as the bash task lays it out today: one folder per task (TASK.md, .task/,
// the repositories) and _epics/<id>/EPIC.md, under one or more roots (the spaces).
type Store struct {
	Roots []string
	Wait  time.Duration // how long a lock is waited for (the bash with_lock: 10 s)
}

// New returns a Store over roots.
func New(roots []string) *Store { return &Store{Roots: roots, Wait: 10 * time.Second} }

// Ref names a task: its id (the folder name) and its folder.
type Ref struct {
	ID  string
	Dir string
}

// ErrNotInTask is returned for "." outside every task folder.
var ErrNotInTask = errors.New("not inside a task folder: give the task id")

// Task resolves a task argument: "." or "" is the task folder holding cwd (its name is then looked up in the roots,
// like the bash task_of_path + require_task), anything else an id.
// Ported from cycle_id (dotfiles task/cycle.sh).
func (s *Store) Task(arg, cwd string) (Ref, error) {
	id := arg
	if id == "." || id == "" {
		dir, ok := up(abs(cwd), "TASK.md")
		if !ok {
			return Ref{}, ErrNotInTask
		}
		id = filepath.Base(dir)
	}
	for _, r := range s.Roots {
		d := filepath.Join(r, id)
		if isFile(filepath.Join(d, "TASK.md")) {
			return Ref{ID: id, Dir: d}, nil
		}
	}
	return Ref{}, fmt.Errorf("task not found: %s (task list --all)", id)
}

// Note resolves the memory note of a folder (the nearest TASK.md or EPIC.md above it), a task id or an epic id.
// Ported from mem_file_of (dotfiles bin/task).
func (s *Store) Note(where, cwd string) (string, error) {
	p := where
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	if n := filepath.Base(p); (n == "TASK.md" || n == "EPIC.md") && isFile(p) {
		return p, nil // a note named directly (the hooks pass one)
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		for d := abs(p); d != "/" && d != "."; d = filepath.Dir(d) {
			for _, n := range []string{"TASK.md", "EPIC.md"} {
				if isFile(filepath.Join(d, n)) {
					return filepath.Join(d, n), nil
				}
			}
		}
	} else {
		for _, r := range s.Roots {
			for _, f := range []string{filepath.Join(r, where, "TASK.md"), filepath.Join(r, "_epics", where, "EPIC.md")} {
				if isFile(f) {
					return f, nil
				}
			}
		}
	}
	return "", fmt.Errorf("no TASK.md or EPIC.md for %s", where)
}

// Notes lists every task and epic note of every root (old task names, symlinks to the renamed folder, skipped).
// Ported from mem_files_all (dotfiles bin/task).
func (s *Store) Notes() []string {
	var out []string
	for _, r := range s.Roots {
		for _, pat := range []string{filepath.Join(r, "*"), filepath.Join(r, "_epics", "*")} {
			dirs, _ := filepath.Glob(pat)
			for _, d := range dirs {
				if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
					continue
				}
				for _, n := range []string{"TASK.md", "EPIC.md"} {
					if isFile(filepath.Join(d, n)) {
						out = append(out, filepath.Join(d, n))
					}
				}
			}
		}
	}
	return out
}

// Tasks lists every task folder of every root (the folders holding a TASK.md; symlinks skipped).
func (s *Store) Tasks() []Ref {
	var out []Ref
	for _, r := range s.Roots {
		dirs, _ := filepath.Glob(filepath.Join(r, "*"))
		for _, d := range dirs {
			if fi, err := os.Lstat(d); err == nil && fi.IsDir() && isFile(filepath.Join(d, "TASK.md")) {
				out = append(out, Ref{ID: filepath.Base(d), Dir: d})
			}
		}
	}
	return out
}

// up walks from dir to / and returns the first folder holding name.
func up(dir, name string) (string, bool) {
	for d := dir; ; d = filepath.Dir(d) {
		if isFile(filepath.Join(d, name)) {
			return d, true
		}
		if d == "/" || d == "." || d == filepath.Dir(d) {
			return "", false
		}
	}
}

func abs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
