package store

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/KeveenMenezes/baton/internal/memory"
)

// The note writes of memory.py: under the note's own flock, rewritten in place (same inode, so a waiting writer's
// lock stays valid); LOG.md is appended and synced before the note drops the entries it took.

// ReadNote returns a note's text.
func ReadNote(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(b), nil
}

// LogPath is the note's log file: LOG.md beside a TASK.md or EPIC.md, <id>.log.md beside a vault note.
func LogPath(note string) string { return filepath.Join(filepath.Dir(note), memory.LogName(note)) }

// Log adds an entry to the note's Log and rotates the oldest to the log file (LOG.md, or <id>.log.md in a vault), keeping keep.
// Ported from cmd_log (dotfiles task/memory.py).
func (s *Store) Log(note, text string, at time.Time, keep int) error {
	note, unlock, err := s.lockNote(note)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := ReadNote(note)
	if err != nil {
		return err
	}
	txt := memory.AppendLog(old, text, at, memory.LogRef(note), exists(LogPath(note)))
	if err := writeInPlace(note, txt); err != nil {
		return err
	}
	_, err = s.rotateLocked(note, txt, keep, false)
	return err
}

// RotateResult is what a rotation did: sizes in bytes before and after, entries moved.
type RotateResult struct {
	Before, After, Moved int
}

// Rotate moves the Log entries past keep to LOG.md (dry: only counts).
// Ported from rotate_locked (dotfiles task/memory.py).
func (s *Store) Rotate(note string, keep int, dry bool) (RotateResult, error) {
	note, unlock, err := s.lockNote(note)
	if err != nil {
		return RotateResult{}, err
	}
	defer unlock()
	txt, err := ReadNote(note)
	if err != nil {
		return RotateResult{}, err
	}
	return s.rotateLocked(note, txt, keep, dry)
}

func (s *Store) rotateLocked(note, txt string, keep int, dry bool) (RotateResult, error) {
	lp := LogPath(note)
	r := memory.RotateLog(txt, keep, memory.LogRef(note), exists(lp))
	res := RotateResult{Before: len(txt), After: len(r.Text), Moved: r.Count}
	if dry {
		return res, nil
	}
	if r.Count > 0 {
		f, err := os.OpenFile(lp, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		if err != nil {
			return res, fmt.Errorf("append %s: %w", lp, err)
		}
		chunk := r.Moved
		if fi, err := f.Stat(); err == nil && fi.Size() == 0 {
			chunk = memory.LogHeader(filepath.Base(filepath.Dir(abs(note))), filepath.Base(note)) + chunk
		}
		_, err = f.WriteString(chunk)
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return res, fmt.Errorf("append %s: %w", lp, err)
		}
	}
	if r.Text != txt {
		if err := writeInPlace(note, r.Text); err != nil {
			return res, err
		}
	}
	return res, nil
}

// Next rewrites the generated block under the note's "## Next step" (nothing when it has no such section or the
// block is already current).
// Ported from cmd_next (dotfiles task/memory.py).
func (s *Store) Next(note, block string) error {
	note, unlock, err := s.lockNote(note)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := ReadNote(note)
	if err != nil {
		return err
	}
	if txt, ok := memory.Next(old, block); ok && txt != old {
		return writeInPlace(note, txt)
	}
	return nil
}

// SetField sets a front-matter field of the note under its lock; an unchanged note is not written (keeps the mtime).
// Ported from fm_set (dotfiles bin/task).
func (s *Store) SetField(note, key, value string) error {
	return s.editField(note, func(t string) string { return memory.SetFrontMatter(t, key, value) })
}

// DelField drops a front-matter field of the note under its lock. Ported from fm_del (dotfiles bin/task).
func (s *Store) DelField(note, key string) error {
	return s.editField(note, func(t string) string { return memory.DelFrontMatter(t, key) })
}

func (s *Store) editField(note string, edit func(string) string) error {
	note, unlock, err := s.lockNote(note)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := ReadNote(note)
	if err != nil {
		return err
	}
	if txt := edit(old); txt != old {
		return writeInPlace(note, txt)
	}
	return nil
}

// writeInPlace rewrites a note through its open inode (the lock lives on it): write, then truncate.
func writeInPlace(path, text string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, err = f.WriteAt([]byte(text), 0)
	if err == nil {
		err = f.Truncate(int64(len(text)))
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
