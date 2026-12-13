package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// What task relink --rename moves besides the worktrees: the rest of the task folder (a symlink stays at the old
// name), the vault note's folder and files (no symlink in the vault) and the Claude transcript folders of the task
// (a symlink stays, so the role sessions resume by id). Ported from cmd_relink (dotfiles task/relink.sh).

// ClaudeProject is the name Claude gives a folder under projects/: every / and . becomes -.
// Ported from relink_enc (dotfiles task/relink.sh).
func ClaudeProject(dir string) string {
	return strings.NewReplacer("/", "-", ".", "-").Replace(dir)
}

// MoveRest moves what is left in dir (after its worktrees moved) to newdir, then leaves a symlink dir → newdir's
// name (task open <old> keeps working).
func MoveRest(dir, newdir string) error {
	if err := os.MkdirAll(newdir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", newdir, err)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	for _, e := range ents {
		if err := rename(filepath.Join(dir, e.Name()), filepath.Join(newdir, e.Name())); err != nil {
			return err
		}
	}
	if err := os.Remove(dir); err != nil {
		return fmt.Errorf("remove %s: %w", dir, err)
	}
	if err := os.Symlink(filepath.Base(newdir), dir); err != nil {
		return fmt.Errorf("link %s: %w", dir, err)
	}
	return nil
}

// RenameVaultNote moves a vault note's folder to the new id, its note and Log files with it, and points the Log at
// the renamed old entries. It returns the new note.
func (s *Store) RenameVaultNote(note, id, newID string) (string, error) {
	nd := filepath.Dir(note)
	nnd := filepath.Join(filepath.Dir(nd), newID)
	if exists(nnd) {
		return "", fmt.Errorf("%s already exists (move the note by hand)", nnd)
	}
	if err := rename(nd, nnd); err != nil {
		return "", err
	}
	nn := filepath.Join(nnd, newID+".md")
	if err := rename(filepath.Join(nnd, id+".md"), nn); err != nil {
		return "", err
	}
	if err := rename(filepath.Join(nnd, id+".log.md"), filepath.Join(nnd, newID+".log.md")); err != nil {
		return "", err
	}
	return nn, s.EditNote(nn, func(t string) string {
		return strings.ReplaceAll(t, "[["+id+".log]]", "[["+newID+".log]]")
	})
}

// Transcripts lists the transcript folders of a task folder (enc is its ClaudeProject name) and of its subfolders
// subs (the worktrees) under each claude dir's projects/, never one that only shares the prefix, each real folder
// once. Ported from relink_transcripts (dotfiles task/relink.sh).
func Transcripts(claudeDirs []string, enc string, subs []string) []string {
	cands := []string{enc}
	for _, s := range subs {
		cands = append(cands, enc+"-"+ClaudeProject(s))
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range claudeDirs {
		for _, c := range cands {
			p := filepath.Join(d, "projects", c)
			fi, err := os.Lstat(p)
			if err != nil || !fi.IsDir() {
				continue
			}
			rp, err := filepath.EvalSymlinks(p)
			if err != nil || seen[rp] {
				continue
			}
			seen[rp] = true
			out = append(out, p)
		}
	}
	return out
}

// MoveTranscript moves a transcript folder to its new name and leaves a symlink at the old one; one already there
// is left alone.
func MoveTranscript(from, to string) error {
	if exists(to) || IsLink(to) {
		return nil
	}
	if err := rename(from, to); err != nil {
		return err
	}
	if err := os.Symlink(filepath.Base(to), from); err != nil {
		return fmt.Errorf("link %s: %w", from, err)
	}
	return nil
}

// Subdirs lists the folders in dir (not the hidden ones).
func Subdirs(dir string) []string {
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}
