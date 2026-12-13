package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/assets"
	"github.com/KeveenMenezes/baton/internal/store"
)

// hookScripts is the folder of the bash hooks the settings fall back to when baton is not in PATH (until 5c):
// TASK_HOOK_DIR, else $TASK_DOTFILES/task/hooks, else ~/dotfiles/task/hooks. Ported from HOOK_DIR (dotfiles
// task/epic.sh).
func hookScripts() string {
	if d := host.Getenv("TASK_HOOK_DIR"); d != "" {
		return d
	}
	dot := host.Getenv("TASK_DOTFILES")
	if dot == "" {
		dot = filepath.Join(host.Getenv("HOME"), "dotfiles")
	}
	d := filepath.Join(dot, "task", "hooks")
	if a, err := filepath.Abs(d); err == nil {
		return a
	}
	return d
}

// renderSettings is a task's or epic's .claude/settings.json: the template (embedded, or its override) with the
// bash hooks it falls back to. Ported from render_settings (dotfiles task/epic.sh).
func renderSettings() ([]byte, error) {
	t, _, err := assetSet().Template("settings.json")
	if err != nil {
		return nil, err
	}
	d := hookScripts()
	return []byte(assets.Render(t, map[string]string{
		"HOOK": filepath.Join(d, "session-start.sh"), "STOP_HOOK": filepath.Join(d, "stop-reminder.sh"),
		"POST_HOOK": filepath.Join(d, "post-tool.sh"), "STATE_HOOK": filepath.Join(d, "agent-state.sh"),
	})), nil
}

// doctorHooks brings every task's and vault epic's .claude/settings.json to the current template (a dry run unless
// apply); running agents read it on their next session. Ported from cmd_hooks (dotfiles task/cycle.sh), the
// settings part (the folders' CLAUDE.md stay with the bash `task hooks` until the commands that write them move).
func doctorHooks(e *env, out io.Writer, apply bool) error {
	want, err := renderSettings()
	if err != nil {
		return err
	}
	home := host.Getenv("HOME")
	n := 0
	for _, d := range e.st.HookFolders() {
		f := store.SettingsFile(d)
		if have, err := os.ReadFile(f); err == nil && bytes.Equal(have, want) {
			continue
		}
		n++
		rel := f
		if home != "" {
			rel = strings.TrimPrefix(f, home+string(filepath.Separator))
		}
		if _, err := fmt.Fprintf(out, "hooks  %s\n", rel); err != nil {
			return err
		}
		if apply {
			if err := store.WriteSettings(d, want); err != nil {
				return err
			}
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
