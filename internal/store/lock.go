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
	unlock, err := s.flock(f, l)
	if err != nil {
		return nil, err
	}
	// the lock file moved away while we waited (doctor migrate moves .task/ into the vault under this lock): the
	// path is stale, and writing there would recreate an old .task/ that the vault's then shadows
	if fi, err1 := os.Stat(l); err1 != nil || !sameFile(f, fi) {
		unlock()
		return nil, fmt.Errorf("%w: %s", errMoved, l)
	}
	return unlock, nil
}

// errMoved: a cycle file's folder moved while its lock was awaited.
var errMoved = errors.New("moved while waiting for its lock")

func sameFile(f *os.File, fi os.FileInfo) bool {
	ffi, err := f.Stat()
	return err == nil && os.SameFile(ffi, fi)
}

// lockCycle locks the cycle file name of the task whose note folder is dir: dir re-resolved by the task's id
// before taking the lock and again when the lock moved while awaited (a migration in between), so a writer that
// resolved the task before `doctor migrate` writes to the vault, never to the old folder. It returns the file's
// path, the unlock and the folder it settled on.
func (s *Store) lockCycle(dir, name string) (string, func(), error) {
	for range 3 {
		dir = s.current(dir)
		p := Path(dir, name)
		unlock, err := s.lock(p)
		if errors.Is(err, errMoved) {
			continue
		}
		return p, unlock, err
	}
	return "", nil, fmt.Errorf("%w: %s", errMoved, Path(dir, name))
}

// current is where the task whose note folder was dir keeps its cycle files now: its vault folder once migrated.
func (s *Store) current(dir string) string {
	id := filepath.Base(dir)
	for _, r := range s.Roots {
		if filepath.Dir(dir) == filepath.Clean(r) {
			if ref, ok := s.lookup(id); ok {
				return ref.NoteDir
			}
		}
	}
	return dir
}

// lockNote takes an exclusive flock(2) on the note itself and returns the path it locked: an old note that
// `doctor migrate` moved into the vault (before or while the lock was awaited) is followed to its vault copy, so the
// write lands there and never recreates the old note.
func (s *Store) lockNote(path string) (string, func(), error) {
	for range 3 {
		f, err := os.Open(path)
		if err != nil {
			if n := s.currentNote(path); n != path && errors.Is(err, os.ErrNotExist) {
				path = n
				continue
			}
			return "", nil, fmt.Errorf("lock %s: %w", path, err)
		}
		unlock, err := s.flock(f, path)
		if err != nil {
			return "", nil, err
		}
		if fi, err := os.Stat(path); err == nil && sameFile(f, fi) {
			return path, unlock, nil
		}
		unlock()
		path = s.currentNote(path)
	}
	return "", nil, fmt.Errorf("%w: %s", errMoved, path)
}

// currentNote is where the old note at path lives now: its vault copy once migrated (else path).
func (s *Store) currentNote(path string) string {
	dir, b := filepath.Dir(path), filepath.Base(path)
	id := filepath.Base(dir)
	for _, r := range s.Roots {
		r = filepath.Clean(r)
		switch {
		case b == "TASK.md" && filepath.Dir(dir) == r:
			if ref, ok := s.lookup(id); ok {
				return ref.Note
			}
		case b == "EPIC.md" && filepath.Dir(dir) == filepath.Join(r, "_epics"):
			if n := s.EpicNote(id); n != "" {
				return n
			}
		}
	}
	return path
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
