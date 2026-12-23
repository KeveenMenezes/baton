package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/store"
)

// doctor hooks on a temp root: an old task (t1), a vault task (t2, its code folder current), a vault task without a
// code folder (t3: skipped), a vault epic (e2) and an old epic (e1: its settings written too — an old epic's settings ran the retired bash hooks); the CLAUDE.md of each
// folder too (t2's names its note in the vault).
func TestDoctorHooks(t *testing.T) {
	vault := t.TempDir()
	home := t.TempDir()
	dir, run := fixture(t, map[string]string{"BATON_NOTES": vault, "HOME": home})
	root := filepath.Dir(dir)
	for _, p := range []string{
		store.VaultTask(vault, "t2"), store.VaultTask(vault, "t3"), store.VaultEpic(vault, "e2"),
		filepath.Join(root, "t2", "CLAUDE.md"), filepath.Join(root, "_epics", "e2", "CLAUDE.md"),
		store.OldEpic(root, "e1"),
	} {
		must0(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must0(t, os.WriteFile(p, []byte("# x\n"), 0o644))
	}
	want := settingsOf(t)
	if !strings.Contains(string(want), `"${BATON_BIN:-baton}\" hook stop"`) || strings.Contains(string(want), ".sh") {
		t.Fatalf("settings: %s", want)
	}
	must0(t, store.WriteSettings(filepath.Join(root, "t2"), want))
	must0(t, store.WriteSettings(filepath.Join(root, "t1"), []byte("{}\n")))
	// an archived epic: its old settings are brought up to date, a folder with none is left alone
	arch := filepath.Join(root, "_epics", "_archive", "e9")
	must0(t, store.WriteSettings(arch, []byte(`{"hooks":"~/dotfiles/task/hooks/stop-reminder.sh"}`+"\n")))
	must0(t, os.MkdirAll(filepath.Join(root, "_epics", "_archive", "e8"), 0o755))

	code, out, errw := run("doctor", "hooks")
	if code != 0 || !strings.Contains(errw, "dry run: 8 files to update (task doctor hooks --apply)") {
		t.Fatalf("dry run: %d %q %q", code, out, errw)
	}
	claude := func(d string) string { return "claude  " + filepath.Join(root, d, "CLAUDE.md") + "\n" }
	wantList := claude("t2") +
		"hooks  " + store.SettingsFile(filepath.Join(root, "t1")) + "\n" + claude("t1") +
		"hooks  " + store.SettingsFile(filepath.Join(root, "_epics", "e2")) + "\n" + claude("_epics/e2") +
		"hooks  " + store.SettingsFile(filepath.Join(root, "_epics", "e1")) + "\n" + claude("_epics/e1") +
		"hooks  " + store.SettingsFile(arch) + "\n"
	if out != wantList {
		t.Fatalf("dry run lists:\n%s\nwant\n%s", out, wantList)
	}
	if b, _ := os.ReadFile(store.SettingsFile(filepath.Join(root, "t1"))); string(b) != "{}\n" {
		t.Fatal("the dry run wrote")
	}
	if code, out, errw := run("doctor", "hooks", "--apply"); code != 0 || out != wantList || !strings.Contains(errw, "8 files updated") {
		t.Fatalf("apply: %d %q %q", code, out, errw)
	}
	for _, d := range []string{filepath.Join(root, "t1"), filepath.Join(root, "_epics", "e2"), filepath.Join(root, "_epics", "e1"), arch} {
		if b, _ := os.ReadFile(store.SettingsFile(d)); string(b) != string(want) {
			t.Errorf("%s not rewritten", d)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "t2", "CLAUDE.md")); !strings.Contains(string(b), store.VaultPointer(store.VaultTask(vault, "t2"))) ||
		strings.Contains(string(b), "@TASK.md") {
		t.Errorf("t2's CLAUDE.md:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "t1", "CLAUDE.md")); !strings.Contains(string(b), "@TASK.md") {
		t.Errorf("t1's CLAUDE.md:\n%s", b)
	}
	for _, d := range []string{filepath.Join(root, "t3"), filepath.Join(root, "_epics", "_archive", "e8")} {
		if _, err := os.Stat(store.SettingsFile(d)); err == nil {
			t.Errorf("%s written", d)
		}
	}
	if code, out, errw := run("doctor", "hooks"); code != 0 || out != "" || !strings.Contains(errw, "every task and epic folder is current") {
		t.Fatalf("current: %d %q %q", code, out, errw)
	}
	if code, _, errw := run("doctor", "hooks", "--force"); code == 0 || !strings.Contains(errw, "usage") {
		t.Fatalf("bad flag: %d %q", code, errw)
	}
}

func TestDoctorRoles(t *testing.T) {
	cfg := t.TempDir()
	_, run := fixture(t, map[string]string{"XDG_CONFIG_HOME": cfg})
	for p, s := range map[string]string{"baton/roles/reviewer.md": "mine\n", "baton/roles/tester.local.md": "more\n",
		"baton/templates/TASK.md": "# {{TITLE}}\n"} {
		must0(t, os.MkdirAll(filepath.Dir(filepath.Join(cfg, p)), 0o755))
		must0(t, os.WriteFile(filepath.Join(cfg, p), []byte(s), 0o644))
	}
	code, out, errw := run("doctor", "roles")
	if code != 0 {
		t.Fatalf("%d %s", code, errw)
	}
	for _, l := range []string{
		"roles/implementer.md",
		"roles/reviewer.md                override          " + filepath.Join(cfg, "baton/roles/reviewer.md"),
		"roles/tester.md                  embedded + local  " + filepath.Join(cfg, "baton/roles/tester.local.md"),
		"templates/TASK.md                override          " + filepath.Join(cfg, "baton/templates/TASK.md"),
		"templates/settings.json          embedded          -",
	} {
		if !strings.Contains(out, l) {
			t.Errorf("doctor roles lacks %q:\n%s", l, out)
		}
	}
	roles := t.TempDir()
	must0(t, os.WriteFile(filepath.Join(roles, "implementer.md"), []byte("x"), 0o644))
	_, run = fixture(t, map[string]string{"XDG_CONFIG_HOME": cfg, "TASK_ROLES_DIR": roles})
	if _, out, _ := run("doctor", "roles"); !strings.Contains(out, "roles/implementer.md             TASK_ROLES_DIR") ||
		strings.Contains(out, "roles/reviewer.md") {
		t.Fatalf("TASK_ROLES_DIR:\n%s", out)
	}
}

// settingsOf is the settings.json baton writes in the test's world.
func settingsOf(t *testing.T) []byte {
	t.Helper()
	e, err := newEnv(io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.renderSettings()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The agent-state hook is there for the multiplexers that need the registry, not for herdr; and the close is denied
// by the path of the installed binaries too.
func TestSettingsOfTheMachine(t *testing.T) {
	bin := t.TempDir()
	must0(t, os.WriteFile(filepath.Join(bin, "baton"), []byte("#!/bin/sh\n"), 0o755))
	must0(t, os.Symlink("baton", filepath.Join(bin, "task")))
	for mux, want := range map[string]bool{"": false, "herdr": false, "tmux": true, "none": true} {
		fixture(t, map[string]string{"BATON_MUX": mux, "PATH": "rel" + string(filepath.ListSeparator) + bin})
		s := string(settingsOf(t))
		if got := strings.Contains(s, "hook agent-state"); got != want {
			t.Errorf("mux %q: agent-state %v, want %v", mux, got, want)
		}
		for _, h := range []string{"hook session-start", "hook post-tool", "hook stop"} {
			if !strings.Contains(s, h) {
				t.Errorf("mux %q: no %s", mux, h)
			}
		}
		for _, n := range []string{"task", "baton"} {
			if r := `"Bash(` + filepath.Join(bin, n) + ` close:*)"`; !strings.Contains(s, r) {
				t.Errorf("mux %q: no rule %s in\n%s", mux, r, s)
			}
		}
	}
	if got := installed(t.TempDir()); got != nil {
		t.Errorf("not installed: %v", got)
	}
}
