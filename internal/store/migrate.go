package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/KeveenMenezes/baton/internal/memory"
)

// Migration moves a task's or an epic's note out of its code folder into the vault (ADR 0007): the note, its log
// file, .task/ and analises/ move; the repositories, CLAUDE.md and .claude/ stay, CLAUDE.md and settings.json
// rewritten to point at the note. Every step is idempotent: a step whose source is gone and whose target is there is
// done, so a migration cut short finishes on the next run.

// Move is one step of a migration: a file or folder that moves (To != "") or a file rewritten in place (To == "").
type Move struct {
	What     string // note, log, state, analises, claude, settings
	From, To string
}

// Migration is what migrating one task or epic does.
type Migration struct {
	Kind     string // task | epic
	ID       string
	Dir      string // the code folder (the agent's or the controller's working folder): it stays
	NoteDir  string // the vault folder the note moves to
	Moves    []Move
	Done     bool   // already in the vault, nothing left to move
	Conflict string // why it cannot run ("" when it can)
}

var errNoVault = errors.New("no notes vault for this space (config.toml notes, or BATON_NOTES)")

// PlanTask is the migration of the task id (its root's vault must be set).
func (s *Store) PlanTask(id string) (Migration, error) {
	for i, r := range s.Roots {
		if !isFile(OldTask(r, id)) && (s.Vault(i) == "" || !isFile(VaultTask(s.Vault(i), id))) {
			continue
		}
		v := s.Vault(i)
		if v == "" {
			return Migration{}, fmt.Errorf("%s: %w", id, errNoVault)
		}
		dir := filepath.Join(r, id)
		nd := filepath.Join(v, "tasks", id)
		return plan("task", id, dir, nd, "TASK.md", true), nil
	}
	return Migration{}, fmt.Errorf("task not found: %s", id)
}

// PlanEpic is the migration of the epic id.
func (s *Store) PlanEpic(id string) (Migration, error) {
	for i, r := range s.Roots {
		if !isFile(OldEpic(r, id)) && (s.Vault(i) == "" || !isFile(VaultEpic(s.Vault(i), id))) {
			continue
		}
		v := s.Vault(i)
		if v == "" {
			return Migration{}, fmt.Errorf("%s: %w", id, errNoVault)
		}
		return plan("epic", id, filepath.Join(r, "_epics", id), filepath.Join(v, "epics", id), "EPIC.md", false), nil
	}
	return Migration{}, fmt.Errorf("epic not found: %s", id)
}

// Pending lists what is not in a vault yet: the old tasks and epics of the roots that have one.
func (s *Store) Pending() (tasks, epics []string) {
	for i, r := range s.Roots {
		v := s.Vault(i)
		if v == "" {
			continue
		}
		for _, d := range dirs(r) {
			if id := filepath.Base(d); isFile(OldTask(r, id)) {
				tasks = append(tasks, id)
			}
		}
		for _, d := range dirs(filepath.Join(r, "_epics")) {
			if id := filepath.Base(d); isFile(OldEpic(r, id)) {
				epics = append(epics, id)
			}
		}
	}
	return tasks, epics
}

func plan(kind, id, dir, nd, noteName string, state bool) Migration {
	m := Migration{Kind: kind, ID: id, Dir: dir, NoteDir: nd}
	note := filepath.Join(nd, id+".md")
	moves := []Move{{"log", filepath.Join(dir, memory.LogFile), filepath.Join(nd, memory.LogName(note))}}
	if state {
		moves = append(moves, Move{"state", filepath.Join(dir, ".task"), filepath.Join(nd, ".task")})
	}
	moves = append(moves,
		Move{"analises", filepath.Join(dir, "analises"), filepath.Join(nd, "analises")},
		Move{"note", filepath.Join(dir, noteName), note}, // last: until it moves the task reads as an old one
	)
	for _, mv := range moves {
		from, to := exists(mv.From), exists(mv.To)
		switch {
		case from && to:
			m.Conflict = fmt.Sprintf("%s is in both places: %s and %s (keep one, then run it again)", mv.What, mv.From, mv.To)
			return m
		case from:
			m.Moves = append(m.Moves, mv)
		}
	}
	if c := filepath.Join(dir, "CLAUDE.md"); isFile(c) {
		if b, err := os.ReadFile(c); err == nil && claudeForVault(string(b), kind, note) != string(b) {
			m.Moves = append(m.Moves, Move{What: "claude", From: c})
		}
	}
	if c := filepath.Join(dir, ".claude", "settings.json"); isFile(c) {
		if b, err := os.ReadFile(c); err == nil {
			if out, err := settingsForVault(b, nd); err == nil && string(out) != string(b) {
				m.Moves = append(m.Moves, Move{What: "settings", From: c})
			}
		}
	}
	m.Done = len(m.Moves) == 0
	return m
}

// Migrate runs a migration under the note's lock (and the state's, for a task): the moves in order, the note
// rewritten on its way (epic as a wikilink, the Log pointer to the new log file), then CLAUDE.md and settings.json.
func (s *Store) Migrate(m Migration) error {
	if m.Conflict != "" {
		return fmt.Errorf("%s %s: %s", m.Kind, m.ID, m.Conflict)
	}
	for _, mv := range m.Moves {
		if mv.What != "note" {
			continue
		}
		unlock, err := s.lockNote(mv.From)
		if err != nil {
			return err
		}
		defer unlock()
	}
	if st := filepath.Join(m.Dir, ".task"); exists(st) {
		unlock, err := s.lock(filepath.Join(st, StateFile))
		if err != nil {
			return err
		}
		defer unlock()
	}
	if err := os.MkdirAll(m.NoteDir, 0o755); err != nil {
		return fmt.Errorf("make %s: %w", m.NoteDir, err)
	}
	note := filepath.Join(m.NoteDir, m.ID+".md")
	for _, mv := range m.Moves {
		var err error
		switch mv.What {
		case "note":
			err = moveNote(mv.From, mv.To)
		case "claude":
			err = rewrite(mv.From, func(b []byte) ([]byte, error) { return []byte(claudeForVault(string(b), m.Kind, note)), nil })
		case "settings":
			err = rewrite(mv.From, func(b []byte) ([]byte, error) { return settingsForVault(b, m.NoteDir) })
		default:
			err = move(mv.From, mv.To)
		}
		if err != nil {
			return fmt.Errorf("%s %s: %s: %w", m.Kind, m.ID, mv.What, err)
		}
	}
	return nil
}

// moveNote writes the note at its new place, rewritten for the vault, then removes the old one.
func moveNote(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	fi, err := os.Stat(from)
	if err != nil {
		return err
	}
	if err := writeAtomicMode(to, []byte(NoteForVault(string(b), to)), ".note-", fi.Mode().Perm()); err != nil {
		return err
	}
	return os.Remove(from)
}

var (
	epicLine    = regexp.MustCompile(`(?m)^epic:[ \t]*"?([^"\s\[\]][^"\n\[\]]*?)"?[ \t]*$`)
	pointerLine = regexp.MustCompile("(?m)^Older entries: \\S+ (\\(`task log` adds one and moves the oldest there\\)\\.)$")
)

// NoteForVault is a note's text once it lives at path in the vault: its epic a wikilink (epic: "[[<id>]]", the
// graph's edge in Obsidian) and its Log pointer naming the new log file.
func NoteForVault(text, path string) string {
	if fm, _, ok := strings.Cut(text, "\n---"); ok && strings.HasPrefix(text, "---\n") {
		fm2 := epicLine.ReplaceAllString(fm, `epic: "[[$1]]"`)
		text = fm2 + text[len(fm):]
	}
	return pointerLine.ReplaceAllString(text, "Older entries: "+memory.LogRef(path)+" $1")
}

// claudeForVault is a code folder's CLAUDE.md once its note lives at note: the import of the note (a file outside
// the folder asks for approval on every new folder) becomes the note's path, which the SessionStart hook injects.
// The bash renders the same text from its templates (task hooks); this keeps a folder right without it.
func claudeForVault(text, kind, note string) string {
	imp := "@TASK.md"
	if kind == "epic" {
		imp = "@EPIC.md"
	}
	return strings.Replace(text, "\n"+imp+"\n", "\n"+VaultPointer(note)+"\n", 1)
}

// VaultPointer is the line CLAUDE.md carries in place of the note's import.
func VaultPointer(note string) string {
	return "The note is `" + note + "` (in the notes vault, outside this folder): the SessionStart hook brings it in at\n" +
		"every start; read and edit it there."
}

// settingsForVault adds the note's folder to permissions.additionalDirectories, so the agent edits it without a
// prompt. The rendered file's deny line gets it appended in place (as the bash template renders it); any other file
// is rewritten as JSON.
func settingsForVault(b []byte, noteDir string) ([]byte, error) {
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	perms, _ := v["permissions"].(map[string]any)
	if dirs, _ := perms["additionalDirectories"].([]any); len(dirs) > 0 {
		for _, d := range dirs {
			if d == noteDir {
				return b, nil
			}
		}
	}
	q, _ := json.Marshal(noteDir)
	const deny = `"deny": ["Bash(task close:*)"]`
	if _, has := perms["additionalDirectories"]; !has && strings.Count(string(b), deny) == 1 {
		return []byte(strings.Replace(string(b), deny, deny+",\n    \"additionalDirectories\": ["+string(q)+"]", 1)), nil
	}
	if perms == nil {
		perms = map[string]any{}
		v["permissions"] = perms
	}
	dirs, _ := perms["additionalDirectories"].([]any)
	perms["additionalDirectories"] = append(dirs, noteDir)
	out, err := json.MarshalIndent(v, "", "  ")
	return append(out, '\n'), err
}

func rewrite(path string, fn func([]byte) ([]byte, error)) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := fn(b)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	return writeAtomicMode(path, out, ".rewrite-", fi.Mode().Perm())
}

// move renames from to to; across file systems it copies, then removes from.
func move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	err := os.Rename(from, to)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err := copyTree(from, to); err != nil {
		_ = os.RemoveAll(to)
		return err
	}
	return os.RemoveAll(from)
}

func copyTree(from, to string) error {
	return filepath.Walk(from, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		switch {
		case fi.IsDir():
			return os.MkdirAll(dst, fi.Mode().Perm())
		case fi.Mode()&os.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, dst)
		default:
			return copyFile(p, dst, fi.Mode().Perm())
		}
	})
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
