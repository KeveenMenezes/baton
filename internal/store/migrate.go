package store

import (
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
// file, .task/ and analises/ move; the repositories, CLAUDE.md and .claude/ stay, CLAUDE.md rewritten to name
// the note (.claude/settings.json is left as it is: permissions.additionalDirectories there would bring back Claude's
// trust prompt in every task folder; the agent gets the note's folder with --add-dir instead). Every step is idempotent: a step whose source is gone and whose target is there is
// done, so a migration cut short finishes on the next run.

// Move is one step of a migration: a file or folder that moves (To != "") or a file rewritten in place (To == "").
// The in-place ones also bring a note already in the vault to ADR 0008: fields (a task's stage: in place of
// status:, its repos:), view (an epic's Tasks block becomes a Bases view), stage (state.json drops its stage).
type Move struct {
	What     string // note, log, state, analises, claude, fields, view, stage
	From, To string
}

// Migration is what migrating one task or epic does.
type Migration struct {
	Kind     string // task | epic
	ID       string
	Dir      string // the code folder (the agent's or the controller's working folder): it stays
	NoteDir  string // the vault folder the note moves to
	Moves    []Move
	Done     bool   // already in the vault in the current format: nothing left to do
	Conflict string // why it cannot run ("" when it can)
}

var errNoVault = errors.New("no notes vault for this space (config.toml notes, or BATON_NOTES)")

// PlanTask is the migration of the task id, in the first space that has it (its root's vault must be set).
func (s *Store) PlanTask(id string) (Migration, error) { return s.planFirst("task", id) }

// PlanEpic is the migration of the epic id, in the first space that has it.
func (s *Store) PlanEpic(id string) (Migration, error) { return s.planFirst("epic", id) }

func (s *Store) planFirst(kind, id string) (Migration, error) {
	for i := range s.Roots {
		if m, ok, err := s.planIn(kind, i, id); ok {
			return m, err
		}
	}
	return Migration{}, fmt.Errorf("%s not found: %s", kind, id)
}

// PlanEach is the migration of id in every space that has it: a task of that name, else an epic. Two spaces may
// share an id (each has its 0-loose epic), and each copy moves to its own space's vault.
func (s *Store) PlanEach(id string) ([]Migration, error) {
	for _, kind := range []string{"task", "epic"} {
		var plans []Migration
		for i := range s.Roots {
			m, ok, err := s.planIn(kind, i, id)
			if err != nil {
				return nil, err
			}
			if ok {
				plans = append(plans, m)
			}
		}
		if len(plans) > 0 {
			return plans, nil
		}
	}
	return nil, fmt.Errorf("no task or epic %s", id)
}

// planIn is the migration of the task or epic id of the space i; ok is false when that space has none.
func (s *Store) planIn(kind string, i int, id string) (Migration, bool, error) {
	r, v := s.Roots[i], s.Vault(i)
	old, vault, dir, nd, name := OldTask(r, id), "", filepath.Join(r, id), filepath.Join(v, "tasks", id), "TASK.md"
	if kind == "epic" {
		old, dir, nd, name = OldEpic(r, id), filepath.Join(r, "_epics", id), filepath.Join(v, "epics", id), "EPIC.md"
	}
	if v != "" {
		vault = VaultTask(v, id)
		if kind == "epic" {
			vault = VaultEpic(v, id)
		}
	}
	if !isFile(old) && (vault == "" || !isFile(vault)) {
		return Migration{}, false, nil
	}
	if v == "" {
		return Migration{}, true, fmt.Errorf("%s: %w", id, errNoVault)
	}
	return plan(kind, id, dir, nd, name, kind == "task"), true, nil
}

// PlanAll is the migration of every task and epic of the spaces that have a vault, epics first: the old ones (not
// in the vault yet) and the vault's own (Done unless their front matter is still in the older format). Each space
// is planned on its own, so an id two spaces share is planned in both.
func (s *Store) PlanAll() ([]Migration, error) {
	var epics, tasks []Migration
	for i, r := range s.Roots {
		v := s.Vault(i)
		if v == "" {
			continue
		}
		seen := map[string]bool{}
		add := func(list *[]Migration, kind, id string) error {
			if seen[kind+"/"+id] {
				return nil
			}
			seen[kind+"/"+id] = true
			m, _, err := s.planIn(kind, i, id)
			*list = append(*list, m)
			return err
		}
		var ids []struct{ kind, id string }
		for _, d := range dirs(filepath.Join(r, "_epics")) {
			if id := filepath.Base(d); isFile(OldEpic(r, id)) {
				ids = append(ids, struct{ kind, id string }{"epic", id})
			}
		}
		for _, d := range dirs(filepath.Join(v, "epics")) {
			if id := filepath.Base(d); isFile(VaultEpic(v, id)) {
				ids = append(ids, struct{ kind, id string }{"epic", id})
			}
		}
		for _, d := range dirs(r) {
			if id := filepath.Base(d); isFile(OldTask(r, id)) {
				ids = append(ids, struct{ kind, id string }{"task", id})
			}
		}
		for _, d := range dirs(filepath.Join(v, "tasks")) {
			if id := filepath.Base(d); isFile(VaultTask(v, id)) {
				ids = append(ids, struct{ kind, id string }{"task", id})
			}
		}
		for _, x := range ids {
			list := &tasks
			if x.kind == "epic" {
				list = &epics
			}
			if err := add(list, x.kind, x.id); err != nil {
				return nil, err
			}
		}
	}
	return append(epics, tasks...), nil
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
	m.Moves = append(m.Moves, convert(kind, dir, nd, filepath.Join(dir, noteName), note)...)
	m.Done = len(m.Moves) == 0
	return m
}

// convert is the steps that bring the note (at old, or already at note) to the front matter of ADR 0008.
func convert(kind, dir, nd, old, note string) []Move {
	src := note
	if isFile(old) {
		src = old
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return nil
	}
	text := string(b)
	if kind == "epic" {
		if memory.EpicWithView(text) != text {
			return []Move{{What: "view", From: note}}
		}
		return nil
	}
	var out []Move
	sp, final := Path(dir, StateFile), Path(nd, StateFile)
	if !isFile(sp) {
		sp = final
	}
	stage, has := stateStage(sp)
	if memory.TaskForVault(text, stage, Repos(dir)) != text {
		out = append(out, Move{What: "fields", From: note})
	}
	if has && memory.HasFrontMatterBlock(text) {
		out = append(out, Move{What: "stage", From: final})
	}
	return out
}

// stateStage is the "stage" of a state.json and whether it has the key at all.
func stateStage(path string) (string, bool) {
	if !isFile(path) {
		return "", false
	}
	v, err := read(path, freshState)
	if err != nil || v.get("stage") == nil {
		return "", false
	}
	st, err := stateOf(path, v)
	if err != nil {
		return "", true
	}
	return string(st.Stage), true
}

// dropKey is a JSON object's text without key (the other keys keep their order and literals).
func dropKey(b []byte, key string) ([]byte, error) {
	v, err := parse(b)
	if err != nil {
		return nil, err
	}
	for i, k := range v.keys {
		if k == key {
			v.keys = append(v.keys[:i], v.keys[i+1:]...)
			v.vals = append(v.vals[:i], v.vals[i+1:]...)
			break
		}
	}
	return v.indent(), nil
}

// Migrate runs a migration under the note's lock (and the state's, for a task): the moves in order, the note
// rewritten on its way (epic as a wikilink, the Log pointer to the new log file), then CLAUDE.md.
func (s *Store) Migrate(m Migration) error {
	if m.Conflict != "" {
		return fmt.Errorf("%s %s: %s", m.Kind, m.ID, m.Conflict)
	}
	for _, mv := range m.Moves {
		if mv.What != "note" {
			continue
		}
		_, unlock, err := s.lockNote(mv.From)
		if err != nil {
			return err
		}
		defer unlock()
	}
	st := filepath.Join(m.Dir, ".task") // the state's lock moves with .task/: one lock, wherever it starts
	if !exists(st) {
		st = filepath.Join(m.NoteDir, ".task")
	}
	if exists(st) {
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
		case "fields": // the state's stage read now, under its lock: the move above may have brought it here
			stage, _ := stateStage(Path(m.NoteDir, StateFile))
			if old, ok := stateStage(Path(m.Dir, StateFile)); ok {
				stage = old
			}
			repos := Repos(m.Dir)
			err = s.editField(mv.From, func(t string) string { return memory.TaskForVault(t, stage, repos) })
		case "view":
			err = s.editField(mv.From, memory.EpicWithView)
		case "stage":
			err = rewrite(mv.From, func(b []byte) ([]byte, error) { return dropKey(b, "stage") })
		case "claude":
			err = rewrite(mv.From, func(b []byte) ([]byte, error) { return []byte(claudeForVault(string(b), m.Kind, note)), nil })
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
		fm2 := epicLine.ReplaceAllStringFunc(fm, func(l string) string {
			if id := epicLine.FindStringSubmatch(l)[1]; id != "-" { // "-": no epic, no link to a note named -
				return `epic: "[[` + id + `]]"`
			}
			return l
		})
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

// Generated is a file baton keeps in a vault (ADR 0008): where, what it says, and whether it says that already.
type Generated struct {
	Path, Text string
	Fresh      bool
}

// VaultFiles is what every vault of the spaces should hold: its bases/tasks.base (the views of the tasks).
func (s *Store) VaultFiles() []Generated {
	var out []Generated
	seen := map[string]bool{}
	for i := range s.Roots {
		v := s.Vault(i)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		g := Generated{Path: filepath.Join(v, filepath.FromSlash(memory.BasesFile)), Text: memory.TasksBase()}
		b, err := os.ReadFile(g.Path)
		g.Fresh = err == nil && string(b) == g.Text
		out = append(out, g)
	}
	return out
}

// Write writes a generated file (atomically, its folder made when missing); a fresh one is left as it is.
func (g Generated) Write() error {
	if g.Fresh {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(g.Path), 0o755); err != nil {
		return fmt.Errorf("make %s: %w", filepath.Dir(g.Path), err)
	}
	return writeAtomicMode(g.Path, []byte(g.Text), ".base-", 0o644)
}
