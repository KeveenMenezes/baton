package store

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/KeveenMenezes/baton/internal/memory"
)

// Repos lists the subfolders of a task folder that are repositories (a worktree or a link to the main clone), in
// the order the bash glob gives them. Ported from task_repos (dotfiles bin/task).
func Repos(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, ".") {
			continue
		}
		p := filepath.Join(dir, n)
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() || !exists(filepath.Join(p, ".git")) {
			continue
		}
		out = append(out, n)
	}
	SortLikeGlob(out)
	return out
}

// SortLikeGlob sorts names as bash's glob does under en_US.UTF-8 on macOS: case ignored, "_" then "-" then "."
// then other punctuation, digits, letters; other characters after, by code point.
func SortLikeGlob(names []string) {
	sort.SliceStable(names, func(i, j int) bool {
		a, b := collate(names[i]), collate(names[j])
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return names[i] < names[j]
	})
}

func collate(s string) []int {
	out := make([]int, 0, len(s))
	for _, r := range s {
		switch {
		case r == '_':
			out = append(out, 1)
		case r == '-':
			out = append(out, 2)
		case r == '.':
			out = append(out, 3)
		case r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r):
			out = append(out, 10+int(r))
		case r >= '0' && r <= '9':
			out = append(out, 1000+int(r))
		case r < 0x80:
			out = append(out, 2000+int(unicode.ToLower(r)))
		default:
			out = append(out, 10000+int(r))
		}
	}
	return out
}

// MTime is a file's modification time in Unix seconds (0 when it cannot be read, as the bash mtime).
func MTime(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.ModTime().Unix()
}

// SessionFile is the transcript of an agent session under one of the agent runtime's folders ("" when none).
// Ported from session_file (dotfiles task/layout.sh).
func SessionFile(claudeDirs []string, uuid string) string {
	if uuid == "" {
		return ""
	}
	for _, d := range claudeDirs {
		m, _ := filepath.Glob(filepath.Join(d, "projects", "*", uuid+".jsonl"))
		for _, f := range m {
			if isFile(f) {
				return f
			}
		}
	}
	return ""
}

// AcceptCount is "N/M" criteria passing ("" when the task has none or the file cannot be read).
// Ported from accept_count (dotfiles task/cycle.sh).
func (s *Store) AcceptCount(dir string) string {
	acc, err := s.Acceptance(dir)
	if err != nil || len(acc) == 0 {
		return ""
	}
	n := 0
	for _, c := range acc {
		if c.Passes {
			n++
		}
	}
	return strconv.Itoa(n) + "/" + strconv.Itoa(len(acc))
}

// EpicIn is Epic within the space i alone: two spaces may share an epic's id (each has its 0-loose).
func (s *Store) EpicIn(i int, want string) (string, bool) {
	one := s.only(i)
	if one == nil {
		return "", false
	}
	_, id, ok := one.Epic(want)
	return id, ok
}

// EpicNoteIn is EpicNote within the space i alone ("" when it has no such epic).
func (s *Store) EpicNoteIn(i int, id string) string {
	if one := s.only(i); one != nil {
		return one.EpicNote(id)
	}
	return ""
}

// only is the store of root i alone (nil when there is no root i).
func (s *Store) only(i int) *Store {
	if i < 0 || i >= len(s.Roots) {
		return nil
	}
	one := New(s.Roots[i:i+1], s.Vault(i))
	one.Wait = s.Wait
	return one
}

// Epic finds an epic by its id or its upstream ref (the epic note's front matter ref): the root index and the id.
// Ported from require_epic (dotfiles task/epic.sh).
func (s *Store) Epic(want string) (int, string, bool) {
	for _, i := range s.order() {
		if v, r := s.Vault(i), s.Roots[i]; (v != "" && isFile(VaultEpic(v, want))) || isFile(OldEpic(r, want)) {
			return i, want, true
		}
	}
	for _, i := range s.order() {
		one := &Store{Roots: s.Roots[i : i+1], Vaults: []string{s.Vault(i)}}
		for _, f := range one.Epics() {
			if b, err := os.ReadFile(f); err == nil && memory.FrontMatter(string(b), "ref") == want {
				return i, filepath.Base(filepath.Dir(f)), true
			}
		}
	}
	return 0, "", false
}
