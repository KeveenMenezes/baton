package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
)

// undoFile is the task's last move that can be taken back (.task/undo.json): the next one replaces it.
const undoFile = "undo.json"

type undoJSON struct {
	Verb   string          `json:"verb"`
	At     time.Time       `json:"at"`
	Parked bool            `json:"parked"`
	Screen bool            `json:"screen"`
	Roles  []string        `json:"roles"`
	Before json.RawMessage `json:"before"` // state.json's shape, with the stage
	After  json.RawMessage `json:"after"`
}

// WriteUndo keeps u as the task's last move.
func (s *Store) WriteUndo(dir string, u cycle.Undo) error {
	return s.writeJSON(dir, undoFile, undoOf(u))
}

func undoOf(u cycle.Undo) undoJSON {
	return undoJSON{Verb: u.Verb, At: u.At, Parked: u.Parked, Screen: u.Screen, Roles: u.Roles,
		Before: json.RawMessage(stateValue(u.Before, true).indent()), After: json.RawMessage(stateValue(u.After, true).indent())}
}

// SwapUndo puts u (nil: nothing) in the place of the move kept at was. When that one is no longer the last move
// (another screen moved the task, or took it back, meanwhile) it changes nothing.
func (s *Store) SwapUndo(dir string, was time.Time, u *cycle.Undo) error {
	p, unlock, err := s.lockCycle(dir, undoFile)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var now undoJSON
	if err == nil {
		err = json.Unmarshal(b, &now)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", p, err)
	}
	if !now.At.Equal(was) {
		return nil
	}
	if u == nil {
		if err := os.Remove(p); err != nil {
			return fmt.Errorf("remove %s: %w", p, err)
		}
		return nil
	}
	if b, err = json.MarshalIndent(undoOf(*u), "", "  "); err != nil {
		return fmt.Errorf("write %s: %w", p, err)
	}
	return writeAtomicMode(p, append(b, '\n'), ".undo.", 0o644)
}

// Undo reads the task's last move: cycle.ErrNoUndo when there is none.
func (s *Store) Undo(dir string) (cycle.Undo, error) {
	p := Path(dir, undoFile)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return cycle.Undo{}, cycle.ErrNoUndo
	}
	var j undoJSON
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	if err != nil {
		return cycle.Undo{}, fmt.Errorf("read %s: %w", p, err)
	}
	u := cycle.Undo{Verb: j.Verb, At: j.At, Parked: j.Parked, Screen: j.Screen, Roles: j.Roles}
	for _, x := range []struct {
		raw json.RawMessage
		to  *model.State
	}{{j.Before, &u.Before}, {j.After, &u.After}} {
		v, err := parse(x.raw)
		if err != nil {
			return cycle.Undo{}, fmt.Errorf("read %s: %w", p, err)
		}
		if *x.to, err = stateOf(p, v); err != nil {
			return cycle.Undo{}, err
		}
	}
	return u, nil
}

// ClearUndo forgets the last move (taken back, or the task closed).
func ClearUndo(dir string) { _ = os.Remove(Path(dir, undoFile)) }
