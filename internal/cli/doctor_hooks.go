package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/assets"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
)

// renderSettings is a task's or epic's .claude/settings.json: the template, embedded or its override. Ported from
// render_settings (dotfiles task/epic.sh).
func renderSettings() ([]byte, error) {
	t, _, err := assetSet().Template("settings.json")
	if err != nil {
		return nil, err
	}
	return []byte(assets.Render(t, nil)), nil
}

// doctorHooks brings every task's and epic's .claude/settings.json (an archived epic's too, when it has one), and
// every task's and epic's CLAUDE.md, to the current templates (a dry run unless apply); running agents read them on their next session. Ported from
// cmd_hooks (dotfiles task/cycle.sh).
func doctorHooks(e *env, out io.Writer, apply bool) error {
	want, err := renderSettings()
	if err != nil {
		return err
	}
	home := host.Getenv("HOME")
	n := 0
	sync := func(label, f string, want []byte, write func() error) error {
		if have, err := os.ReadFile(f); err == nil && bytes.Equal(have, want) {
			return nil
		}
		n++
		rel := f
		if home != "" {
			rel = strings.TrimPrefix(f, home+string(filepath.Separator))
		}
		if _, err := fmt.Fprintf(out, "%s  %s\n", label, rel); err != nil {
			return err
		}
		if !apply {
			return nil
		}
		return write()
	}
	settings := func(dir string) error {
		return sync("hooks", store.SettingsFile(dir), want, func() error { return store.WriteSettings(dir, want) })
	}
	claude := func(dir, md string) error {
		f := filepath.Join(dir, "CLAUDE.md")
		return sync("claude", f, []byte(md), func() error { return store.WriteFile(f, md) })
	}
	for _, r := range e.st.Tasks() {
		if !isDir(r.Dir) { // a vault note whose code folder is gone
			continue
		}
		md, err := e.taskClaude(r)
		if err != nil {
			return err
		}
		if err := settings(r.Dir); err != nil {
			return err
		}
		if err := claude(r.Dir, md); err != nil {
			return err
		}
	}
	for _, f := range e.st.EpicFolders() {
		dir := f.Dir
		if !isDir(dir) {
			continue
		}
		// every epic folder (vault or not): an older-layout epic's settings still ran the retired bash hooks
		if err := settings(dir); err != nil {
			return err
		}
		text, _ := store.ReadNote(f.Note)
		md, err := e.epicClaude(f.Note, memory.FrontMatter(text, "short")+" · "+memory.FrontMatter(text, "title"))
		if err != nil {
			return err
		}
		if err := claude(dir, md); err != nil {
			return err
		}
	}
	// an archived epic keeps its folder: a session opened there still runs its hooks (its CLAUDE.md is left as it is)
	for _, dir := range e.st.ArchivedEpics() {
		if !store.Exists(store.SettingsFile(dir)) {
			continue
		}
		if err := settings(dir); err != nil {
			return err
		}
	}
	switch {
	case n == 0:
		e.info("every task and epic folder is current")
	case apply:
		e.info(fmt.Sprintf("%d files updated (agents read them on their next session)", n))
	default:
		e.info(fmt.Sprintf("dry run: %d files to update (%s doctor hooks --apply)", n, e.Prog))
	}
	return nil
}

// doctorRoles prints where each role and template comes from: embedded, an override in the config folder, a
// .local.md appended, or TASK_ROLES_DIR (which then replaces every role).
func doctorRoles(e *env, out io.Writer) error {
	items, err := assetSet().Sources(e.Screen.RolesDir)
	if err != nil {
		return err
	}
	for _, it := range items {
		p := it.Path
		if p == "" {
			p = "-"
		}
		if _, err := fmt.Fprintf(out, "%-32s %-17s %s\n", it.Kind+"/"+it.Name, it.Source, p); err != nil {
			return err
		}
	}
	return nil
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return p != "" && err == nil && fi.IsDir()
}
