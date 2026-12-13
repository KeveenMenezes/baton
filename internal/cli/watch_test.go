package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

type fakeSteps struct{ calls []string }

func (f *fakeSteps) EpicSync(context.Context) error { f.calls = append(f.calls, "sync"); return nil }
func (f *fakeSteps) Autopark(context.Context) (string, error) {
	f.calls = append(f.calls, "autopark")
	return "", nil
}
func (f *fakeSteps) CycleTick(_ context.Context, id string, _ bool) error {
	f.calls = append(f.calls, "tick "+id)
	return nil
}

func TestWatch(t *testing.T) {
	home := t.TempDir()
	dot := filepath.Join(home, "dotfiles")
	_ = os.MkdirAll(filepath.Join(dot, "bin"), 0o755)
	bin := filepath.Join(dot, "bin", "task")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	_, run := fixture(t, map[string]string{"HOME": home, "TASK_BIN": bin, "TASK_LAUNCHAGENTS": filepath.Join(home, "LA"),
		"TASK_WATCH_LAUNCHCTL": "0", "PATH": "/usr/bin:/bin"})
	host.Mux = &fake.Mux{}
	steps := &fakeSteps{}
	watchSteps = steps
	var calls []string
	launchRun = func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return "", nil
	}
	t.Cleanup(func() { watchSteps, launchRun = nil, nil })
	ok := must(t)

	out := ok(run("watch", "--once"))
	if !strings.Contains(out, "epic sync: done") || !strings.Contains(out, "autopark: nothing to park") {
		t.Errorf("once: %q", out)
	}
	if strings.Join(steps.calls, ",") != "sync,autopark" {
		t.Errorf("steps %q", steps.calls)
	}
	if code, _, errw := run("watch", "--interval", "3"); code == 0 || !strings.Contains(errw, "--interval: whole seconds, at least 5") {
		t.Errorf("interval: %d %q", code, errw)
	}
	if code, _, errw := run("watch", "--bogus"); code == 0 || !strings.Contains(errw, "usage: task watch [--once]") {
		t.Errorf("usage: %d %q", code, errw)
	}

	errw := ok(run("watch", "status"))
	if !strings.Contains(errw, "task watch: not installed (task watch install)") {
		t.Errorf("status before: %q", errw)
	}
	errw = ok(run("watch", "install"))
	plist := filepath.Join(home, "LA", "dev.task.watch.plist")
	if !strings.Contains(errw, "task watch: installed ("+plist+"); log in ~/Library/Logs/task-watch.log") {
		t.Errorf("install: %q", errw)
	}
	b, _ := os.ReadFile(plist)
	for _, want := range []string{"<string>watch</string>", "<key>TASK_BIN</key>\n    <string>" + bin, "<key>BATON_ROOTS</key>",
		"<key>BATON_PROG</key>\n    <string>task</string>", "<string>" + filepath.Join(home, "Library", "Logs", "task-watch.log")} {
		if !strings.Contains(string(b), want) {
			t.Errorf("plist lacks %q\n%s", want, b)
		}
	}
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "plutil -lint") {
		t.Errorf("launchctl ran with TASK_WATCH_LAUNCHCTL=0: %q", calls)
	}
	errw = ok(run("watch", "status"))
	if !strings.Contains(errw, "task watch: installed ("+plist+")") {
		t.Errorf("status: %q", errw)
	}
	errw = ok(run("watch", "uninstall"))
	if _, err := os.Stat(plist); err == nil || !strings.Contains(errw, "task watch: uninstalled") {
		t.Errorf("uninstall: %q", errw)
	}
}

func TestWatchInstallOnlyFromHome(t *testing.T) {
	home := t.TempDir()
	other := filepath.Join(home, "elsewhere", "bin", "task")
	_ = os.MkdirAll(filepath.Dir(other), 0o755)
	_ = os.MkdirAll(filepath.Join(home, "dotfiles"), 0o755)
	_, run := fixture(t, map[string]string{"HOME": home, "TASK_BIN": other, "TASK_LAUNCHAGENTS": filepath.Join(home, "LA"),
		"TASK_WATCH_LAUNCHCTL": "0"})
	code, _, errw := run("watch", "install")
	if code == 0 || !strings.Contains(errw, "task watch install: run it with the task of ~/dotfiles") {
		t.Errorf("%d %q", code, errw)
	}
	if _, err := os.Stat(filepath.Join(home, "LA")); err == nil {
		t.Error("installed from another checkout")
	}
}

// With the spaces in config.toml the plist names the file, not its roots: BATON_ROOTS would drop the file's spaces
// (names, accounts) in the daemon and freeze them at install time.
func TestWatchInstallKeepsConfigSpaces(t *testing.T) {
	home := t.TempDir()
	dot := filepath.Join(home, "dotfiles")
	_ = os.MkdirAll(filepath.Join(dot, "bin"), 0o755)
	bin := filepath.Join(dot, "bin", "task")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	dir, run := fixture(t, map[string]string{"HOME": home, "TASK_BIN": bin, "TASK_LAUNCHAGENTS": filepath.Join(home, "LA"),
		"TASK_WATCH_LAUNCHCTL": "0", "PATH": "/usr/bin:/bin"})
	cfg := filepath.Join(home, "c.toml")
	if err := os.WriteFile(cfg, []byte("[[spaces]]\nname = \"acme\"\nroot = \""+filepath.Dir(dir)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved := host.Getenv
	host.Getenv = func(k string) string {
		switch k {
		case "BATON_ROOTS":
			return ""
		case "BATON_CONFIG":
			return cfg
		}
		return saved(k)
	}
	launchRun = func(context.Context, string, ...string) (string, error) { return "", nil }
	t.Cleanup(func() { launchRun = nil })
	must(t)(run("watch", "install"))
	b, _ := os.ReadFile(filepath.Join(home, "LA", "dev.task.watch.plist"))
	if strings.Contains(string(b), "BATON_ROOTS") || !strings.Contains(string(b), "<key>BATON_CONFIG</key>\n    <string>"+cfg) {
		t.Errorf("plist with the file's spaces:\n%s", b)
	}
}
