// Package vcs is the port to the version control the tasks' worktrees live in (git): the life-cycle commands
// create, inspect and remove worktrees through it. The adapter is vcs/git; vcs/fake stands in for it in tests.
package vcs

import "io"

// Add says how a worktree is created: on Branch, which exists already (New false) or is created from Start
// (New true); Track sets Start as its upstream (a branch only the remote had).
type Add struct {
	Branch string
	Start  string
	New    bool
	Track  bool
}

// VCS is what the life-cycle commands ask of git. Paths are absolute; main is a main clone (not a worktree).
type VCS interface {
	// DefaultBase is origin's default branch of a main clone (develop, main…; "main" when nothing says).
	DefaultBase(main string) string
	// MainOf is the main clone of a worktree ("" when dir is not in a repository).
	MainOf(dir string) string
	// Branch is the branch checked out in a worktree ("" when detached or not a repository).
	Branch(dir string) string
	// Dirty counts the worktree's changed and untracked files (git status --porcelain lines).
	Dirty(dir string) (int, error)
	// Merged reports whether every commit of the worktree is in origin's default branch or in head, the last commit of
	// its merged pull request ("": none; a squash leaves no other trace). Both are fetched when they can be.
	Merged(dir, head string) bool
	// CheckedOut is the worktree of main that has branch checked out ("" when none).
	CheckedOut(main, branch string) string
	// Fetch fetches ref from origin into main; an error when the remote does not have it.
	Fetch(main, ref string) error
	// HasLocal / HasRemote say whether main has refs/heads/<branch> / refs/remotes/origin/<branch>.
	HasLocal(main, branch string) bool
	HasRemote(main, branch string) bool
	// AddWorktree creates a worktree of main at path.
	AddWorktree(main, path string, a Add) error
	// RemoveWorktree removes the worktree at path (git refuses one with changes).
	RemoveWorktree(main, path string) error
	// MoveWorktree moves the worktree at from to to (the branch stays).
	MoveWorktree(main, from, to string) error
	// Remote is origin's URL of a repository ("" when none).
	Remote(dir string) string
	// Bootstrap runs script with the new worktree as its argument, its output to w.
	Bootstrap(script, worktree string, w io.Writer) error
}

// BranchName is the branch task new creates: <prefix>/<ticket>/<slug>[-<variant>] (no ticket: <prefix>/<slug>).
// Ported from add_worktree (dotfiles bin/task).
func BranchName(prefix, ticket, slug, variant string) string {
	b := prefix + "/"
	if ticket != "" {
		b += ticket + "/"
	}
	b += slug
	if variant != "" {
		b += "-" + variant
	}
	return b
}
