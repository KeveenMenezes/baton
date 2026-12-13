package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Store is where the tasks live, in either of two layouts (ADR 0007), under one or more roots (the spaces):
//
//	old:   <root>/<id>/TASK.md, LOG.md, .task/, analises/ + the repositories; <root>/_epics/<id>/EPIC.md
//	vault: <vault>/tasks/<id>/<id>.md, <id>.log.md, .task/, analises/; <vault>/epics/<id>/<id>.md
//	       with the code still in <root>/<id>/ (and the controller's folder in <root>/_epics/<id>/)
//
// A root's vault is Vaults[i] ("" or missing: none). When a task has a note in both, the vault's wins.
type Store struct {
	Roots  []string
	Vaults []string      // per root, by position: the vault of that root's space ("" when none)
	Wait   time.Duration // how long a lock is waited for (the bash with_lock: 10 s)
	// Prefer is the root looked in first when an id is found by name (a task, an epic): two spaces may share one
	// (each has its 0-loose), and the space the command runs in wins. The others follow in order.
	Prefer int
}

// order is the roots' indexes, Prefer first.
func (s *Store) order() []int {
	out := make([]int, 0, len(s.Roots))
	if s.Prefer > 0 && s.Prefer < len(s.Roots) {
		out = append(out, s.Prefer)
	}
	for i := range s.Roots {
		if len(out) == 0 || i != out[0] {
			out = append(out, i)
		}
	}
	return out
}

// New returns a Store over roots (vaults: the vault of each root by position, none when left out).
func New(roots []string, vaults ...string) *Store {
	return &Store{Roots: roots, Vaults: vaults, Wait: 10 * time.Second}
}

// Ref names a task: its id, its code folder (the repositories, CLAUDE.md, the agent's working folder), the folder of
// its note (.task/, analises/, the log file) and the note itself. In the old layout Dir and NoteDir are the same.
type Ref struct {
	ID      string
	Dir     string
	NoteDir string
	Note    string
}

// Migrated says whether the task's note lives in a vault.
func (r Ref) Migrated() bool { return r.NoteDir != r.Dir }

// Vault is the vault of root i ("" when none).
func (s *Store) Vault(i int) string {
	if i < len(s.Vaults) {
		return s.Vaults[i]
	}
	return ""
}

// VaultTask is where a vault keeps a task's note.
func VaultTask(vault, id string) string { return filepath.Join(vault, "tasks", id, id+".md") }

// VaultEpic is where a vault keeps an epic's note.
func VaultEpic(vault, id string) string { return filepath.Join(vault, "epics", id, id+".md") }

// OldTask is where the old layout keeps a task's note.
func OldTask(root, id string) string { return filepath.Join(root, id, "TASK.md") }

// OldEpic is where the old layout keeps an epic's note.
func OldEpic(root, id string) string { return filepath.Join(root, "_epics", id, "EPIC.md") }

// ErrNotInTask is returned for "." outside every task folder.
var ErrNotInTask = errors.New("not inside a task folder: give the task id")

// lookup finds the task id in the roots: the vault's note first, then the old one.
func (s *Store) lookup(id string) (Ref, bool) {
	if id == "" || id == "_epics" || strings.ContainsAny(id, "/\\") {
		return Ref{}, false
	}
	id = s.renamed(id)
	for _, i := range s.order() {
		r := s.Roots[i]
		d := filepath.Join(r, id)
		if v := s.Vault(i); v != "" {
			if n := VaultTask(v, id); isFile(n) {
				return Ref{ID: id, Dir: d, NoteDir: filepath.Dir(n), Note: n}, true
			}
		}
		if n := OldTask(r, id); isFile(n) {
			return Ref{ID: id, Dir: d, NoteDir: d, Note: n}, true
		}
	}
	return Ref{}, false
}

// renamed is the task an old name stands for: task relink --rename leaves a symlink at <root>/<old> to the new
// folder. Any other id is returned as it is. Ported from the argument rewrite of bin/task (dotfiles).
func (s *Store) renamed(id string) string {
	for _, r := range s.Roots {
		p := filepath.Join(r, id)
		if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if t, err := os.Readlink(p); err == nil && isDir(p) {
			return filepath.Base(t)
		}
	}
	return id
}

// EpicNote is the note of the epic id: the vault's first, then the old EPIC.md ("" when none).
func (s *Store) EpicNote(id string) string {
	if id == "" || strings.ContainsAny(id, "/\\") {
		return ""
	}
	for _, i := range s.order() {
		r := s.Roots[i]
		if v := s.Vault(i); v != "" && isFile(VaultEpic(v, id)) {
			return VaultEpic(v, id)
		}
		if isFile(OldEpic(r, id)) {
			return OldEpic(r, id)
		}
	}
	return ""
}

// idAt is the task id dir stands for: a folder with a TASK.md, a task folder under a root or a vault note's folder.
func (s *Store) idAt(dir string) (string, bool) {
	if isFile(filepath.Join(dir, "TASK.md")) {
		return filepath.Base(dir), true
	}
	parent, id := filepath.Dir(dir), filepath.Base(dir)
	for i, r := range s.Roots {
		if parent == filepath.Clean(r) {
			_, ok := s.lookup(id)
			return id, ok
		}
		if v := s.Vault(i); v != "" && parent == filepath.Join(filepath.Clean(v), "tasks") && isFile(VaultTask(v, id)) {
			return id, true
		}
	}
	return "", false
}

// Task resolves a task argument: "." or "" is the task holding cwd (its code folder, its note's folder or an old
// task folder; its id is then looked up in the roots, like the bash task_of_path + require_task), anything else an
// id. Ported from cycle_id (dotfiles task/cycle.sh).
func (s *Store) Task(arg, cwd string) (Ref, error) {
	id := arg
	if id == "." || id == "" {
		id = ""
		for d := abs(cwd); ; d = filepath.Dir(d) {
			if i, ok := s.idAt(d); ok {
				id = i
				break
			}
			if d == "/" || d == "." || d == filepath.Dir(d) {
				return Ref{}, ErrNotInTask
			}
		}
	}
	if r, ok := s.lookup(id); ok {
		return r, nil
	}
	return Ref{}, fmt.Errorf("task not found: %s (task list --all)", id)
}

// isNote says whether p is a note's file: TASK.md, EPIC.md, or a vault note — <id>.md only at
// <vault>/tasks/<id>/ or <vault>/epics/<id>/ of a configured vault, so a repo's docs/docs.md or a code root's
// tasks/<id>/<id>.md is never taken for one.
func (s *Store) isNote(p string) bool {
	if !isFile(p) {
		return false
	}
	b, dir := filepath.Base(p), filepath.Dir(p)
	if b == "TASK.md" || b == "EPIC.md" {
		return true
	}
	if b != filepath.Base(dir)+".md" {
		return false
	}
	for _, v := range s.Vaults {
		if v == "" {
			continue
		}
		if parent := filepath.Dir(dir); parent == filepath.Join(filepath.Clean(v), "tasks") ||
			parent == filepath.Join(filepath.Clean(v), "epics") {
			return true
		}
	}
	return false
}

// namedVaultNote says whether p, named directly, has a vault note's shape: …/tasks|epics/<id>/<id>.md. The hooks
// pass the note they found (from the code folder's CLAUDE.md) to a baton without config; walking up from a folder
// never uses this looser test (isNote's: only the configured vault).
func namedVaultNote(p string) bool {
	dir := filepath.Dir(p)
	g := filepath.Base(filepath.Dir(dir))
	return filepath.Base(p) == filepath.Base(dir)+".md" && (g == "tasks" || g == "epics") && isFile(p)
}

// noteAt is the note of dir: its own (TASK.md, EPIC.md, <dir>/<name>.md), or the vault's for a code folder.
func (s *Store) noteAt(dir string) string {
	for _, n := range []string{"TASK.md", "EPIC.md", filepath.Base(dir) + ".md"} {
		if p := filepath.Join(dir, n); s.isNote(p) {
			return p
		}
	}
	parent, id := filepath.Dir(dir), filepath.Base(dir)
	for _, r := range s.Roots {
		switch parent {
		case filepath.Clean(r):
			if t, ok := s.lookup(id); ok {
				return t.Note
			}
		case filepath.Join(filepath.Clean(r), "_epics"):
			return s.EpicNote(id)
		}
	}
	return ""
}

// Note resolves the memory note of a folder (the nearest note above it: TASK.md, EPIC.md, a vault note, or the one
// a code folder stands for), a note named directly, a task id or an epic id.
// Ported from mem_file_of (dotfiles bin/task).
func (s *Store) Note(where, cwd string) (string, error) {
	p := where
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	if strings.HasSuffix(p, ".md") && (s.isNote(p) || namedVaultNote(p)) {
		return p, nil // a note named directly (the hooks pass one)
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		for d := abs(p); d != "/" && d != "."; d = filepath.Dir(d) {
			if n := s.noteAt(d); n != "" {
				return n, nil
			}
		}
	} else {
		if r, ok := s.lookup(where); ok {
			return r.Note, nil
		}
		if n := s.EpicNote(where); n != "" {
			return n, nil
		}
	}
	return "", fmt.Errorf("no task or epic note for %s", where)
}

// Notes lists every task and epic note of every root (old task names, symlinks to the renamed folder, skipped; an
// old note shadowed by its vault copy too). Ported from mem_files_all (dotfiles bin/task).
func (s *Store) Notes() []string {
	var out []string
	for _, r := range s.Tasks() {
		out = append(out, r.Note)
	}
	return append(out, s.Epics()...)
}

// EpicFolder is an epic's note and its code folder (<root>/_epics/<id>, which may not exist).
type EpicFolder struct {
	ID, Note, Dir string
	Vault         bool // the note is in the vault
}

// EpicFolders lists every epic of every root as Epics does, each with the code folder of its own root.
func (s *Store) EpicFolders() []EpicFolder {
	var out []EpicFolder
	for i, r := range s.Roots {
		seen := map[string]bool{}
		if v := s.Vault(i); v != "" {
			for _, d := range dirs(filepath.Join(v, "epics")) {
				id := filepath.Base(d)
				if n := VaultEpic(v, id); isFile(n) {
					out = append(out, EpicFolder{ID: id, Note: n, Dir: filepath.Join(r, "_epics", id), Vault: true})
					seen[id] = true
				}
			}
		}
		for _, d := range dirs(filepath.Join(r, "_epics")) {
			if n := filepath.Join(d, "EPIC.md"); !seen[filepath.Base(d)] && isFile(n) {
				out = append(out, EpicFolder{ID: filepath.Base(d), Note: n, Dir: d})
			}
		}
	}
	return out
}

// Epics lists every epic note of every root, the vault's first.
func (s *Store) Epics() []string {
	var out []string
	for _, f := range s.EpicFolders() {
		out = append(out, f.Note)
	}
	return out
}

// Tasks lists every task of every root: the vault's notes, then the old task folders not yet moved (symlinks
// skipped).
func (s *Store) Tasks() []Ref {
	var out []Ref
	for i, r := range s.Roots {
		seen := map[string]bool{}
		if v := s.Vault(i); v != "" {
			for _, d := range dirs(filepath.Join(v, "tasks")) {
				id := filepath.Base(d)
				if n := VaultTask(v, id); isFile(n) {
					out = append(out, Ref{ID: id, Dir: filepath.Join(r, id), NoteDir: d, Note: n})
					seen[id] = true
				}
			}
		}
		for _, d := range dirs(r) {
			id := filepath.Base(d)
			if n := filepath.Join(d, "TASK.md"); !seen[id] && isFile(n) {
				out = append(out, Ref{ID: id, Dir: d, NoteDir: d, Note: n})
			}
		}
	}
	return out
}

// dirs are the folders right under dir, in glob order (symlinks skipped).
func dirs(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "*"))
	var out []string
	for _, d := range m {
		if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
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

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
