package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// The locks are the bash task's, so both writers serialize while the bash still writes (ADR 0004): a cycle file
// (state, acceptance, review, map) is locked through "<file>.lock" (with_lock in dotfiles task/cycle.sh), a note
// (TASK.md, EPIC.md) through itself, opened read-only (memory.py's Lock and fm_write's flock).

// lock takes an exclusive flock(2) on path+".lock"; the returned func releases it.
func (s *Store) lock(path string) (func(), error) {
	l := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(l), 0o755); err != nil {
		return nil, fmt.Errorf("lock %s: %w", l, err)
	}
	f, err := os.OpenFile(l, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", l, err)
	}
	return s.flock(f, l)
}

// lockNote takes an exclusive flock(2) on the note itself.
func (s *Store) lockNote(path string) (func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return s.flock(f, path)
}

func (s *Store) flock(f *os.File, name string) (func(), error) {
	deadline := time.Now().Add(s.Wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil // closing the descriptor releases the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", name, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("busy: %s", name)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// writeAtomic replaces path with data: a temp file in the same folder (mode 0600, like mktemp), then rename (call
// it under the lock).
func writeAtomic(path string, data []byte, prefix string) error {
	return writeAtomicMode(path, data, prefix, 0)
}

// writeAtomicMode is writeAtomic with the file's mode set (0: CreateTemp's 0600, as the bash's mktemp leaves the
// notes' state files).
func writeAtomicMode(path string, data []byte, prefix string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(dir, prefix)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	var werr error
	if mode != 0 {
		werr = tmp.Chmod(mode)
	}
	if werr == nil {
		_, werr = tmp.Write(data)
	}
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", path, werr)
	}
	return nil
}
