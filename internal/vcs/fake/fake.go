// Package fake is an in-memory vcs for tests: main clones with branches, worktrees and dirty counts; calls recorded.
package fake

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/KeveenMenezes/baton/internal/vcs"
)

// Repo is one main clone.
type Repo struct {
	Base     string            // DefaultBase ("" = main)
	Local    map[string]bool   // local branches
	Remote   map[string]bool   // origin's branches (Fetch fails for others)
	Trees    map[string]string // worktree path → branch (the main clone's own included when set)
	Origin   string            // Remote's URL
	FailAdd  bool              // AddWorktree fails
	FailRm   bool              // RemoveWorktree fails
	Disabled bool
}

// VCS answers from Repos (main path → repo) and Dirty (worktree → changed files); Mkdir, when set, is called with
// each new worktree's path (the test makes the folder and its .git file); Rmdir, when set, with each removed one.
type VCS struct {
	Repos map[string]*Repo
	Dirt  map[string]int
	In    map[string]bool // worktree → its commits are in origin's default branch
	New   map[string]bool // worktree → it has commits made after its pull request's head
	Mkdir func(path string)
	Rmdir func(path string)
	Mvdir func(from, to string) // called with each moved worktree
	mu    sync.Mutex
	Calls []string
}

var _ vcs.VCS = (*VCS)(nil)

func (f *VCS) call(format string, a ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, fmt.Sprintf(format, a...))
}

func (f *VCS) repo(main string) *Repo {
	if f.Repos == nil {
		return nil
	}
	return f.Repos[filepath.Clean(main)]
}

// DefaultBase implements vcs.VCS.
func (f *VCS) DefaultBase(main string) string {
	if r := f.repo(main); r != nil && r.Base != "" {
		return r.Base
	}
	return "main"
}

// MainOf implements vcs.VCS: the repo with a worktree at dir (or dir itself when it is a main clone).
func (f *VCS) MainOf(dir string) string {
	dir = filepath.Clean(dir)
	if f.repo(dir) != nil {
		return dir
	}
	keys := make([]string, 0, len(f.Repos))
	for k := range f.Repos {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, m := range keys {
		for p := range f.Repos[m].Trees {
			if p == dir {
				return m
			}
		}
	}
	return ""
}

// Branch implements vcs.VCS.
func (f *VCS) Branch(dir string) string {
	if m := f.MainOf(dir); m != "" {
		return f.Repos[m].Trees[filepath.Clean(dir)]
	}
	return ""
}

// Dirty implements vcs.VCS.
func (f *VCS) Dirty(dir string) (int, error) {
	if f.MainOf(dir) == "" {
		return 0, fmt.Errorf("not a repository: %s", dir)
	}
	return f.Dirt[filepath.Clean(dir)], nil
}

// Merged implements vcs.VCS.
func (f *VCS) Merged(dir, head string) bool {
	dir = filepath.Clean(dir)
	return f.In[dir] || head != "" && !f.New[dir]
}

// CheckedOut implements vcs.VCS.
func (f *VCS) CheckedOut(main, branch string) string {
	if r := f.repo(main); r != nil {
		for p, b := range r.Trees {
			if b == branch {
				return p
			}
		}
	}
	return ""
}

// Fetch implements vcs.VCS.
func (f *VCS) Fetch(main, ref string) error {
	f.call("fetch %s %s", filepath.Base(main), ref)
	if r := f.repo(main); r != nil && r.Remote[ref] {
		return nil
	}
	return fmt.Errorf("no %s on origin", ref)
}

// HasLocal implements vcs.VCS.
func (f *VCS) HasLocal(main, branch string) bool {
	r := f.repo(main)
	return r != nil && r.Local[branch]
}

// HasRemote implements vcs.VCS.
func (f *VCS) HasRemote(main, branch string) bool {
	r := f.repo(main)
	return r != nil && r.Remote[branch]
}

// AddWorktree implements vcs.VCS.
func (f *VCS) AddWorktree(main, path string, a vcs.Add) error {
	f.call("add %s %s %s new=%v track=%v start=%s", filepath.Base(main), filepath.Base(path), a.Branch, a.New, a.Track, a.Start)
	r := f.repo(main)
	if r == nil || r.FailAdd {
		return fmt.Errorf("git worktree add %s: failed", path)
	}
	if r.Trees == nil {
		r.Trees = map[string]string{}
	}
	if r.Local == nil {
		r.Local = map[string]bool{}
	}
	r.Trees[filepath.Clean(path)] = a.Branch
	r.Local[a.Branch] = true
	if f.Mkdir != nil {
		f.Mkdir(path)
	}
	return nil
}

// RemoveWorktree implements vcs.VCS.
func (f *VCS) RemoveWorktree(main, path string) error {
	f.call("remove %s %s", filepath.Base(main), filepath.Base(path))
	r := f.repo(main)
	if r == nil || r.FailRm {
		return fmt.Errorf("git worktree remove %s: failed", path)
	}
	delete(r.Trees, filepath.Clean(path))
	if f.Rmdir != nil {
		f.Rmdir(path)
	}
	return nil
}

// MoveWorktree implements vcs.VCS.
func (f *VCS) MoveWorktree(main, from, to string) error {
	f.call("move %s %s %s", filepath.Base(main), from, to)
	r := f.repo(main)
	b, ok := "", false
	if r != nil {
		b, ok = r.Trees[filepath.Clean(from)]
	}
	if !ok || r.FailRm {
		return fmt.Errorf("git worktree move %s: failed", from)
	}
	delete(r.Trees, filepath.Clean(from))
	r.Trees[filepath.Clean(to)] = b
	if f.Mvdir != nil {
		f.Mvdir(from, to)
	}
	return nil
}

// Remote implements vcs.VCS.
func (f *VCS) Remote(dir string) string {
	if m := f.MainOf(dir); m != "" {
		return f.Repos[m].Origin
	}
	return ""
}

// Bootstrap implements vcs.VCS.
func (f *VCS) Bootstrap(script, worktree string, _ io.Writer) error {
	if script != "" {
		f.call("bootstrap %s", filepath.Base(worktree))
	}
	return nil
}

// Trees lists "repo path branch" for every worktree, sorted (tests compare it).
func (f *VCS) Trees() string {
	var out []string
	for m, r := range f.Repos {
		for p, b := range r.Trees {
			out = append(out, filepath.Base(m)+" "+p+" "+b)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}
