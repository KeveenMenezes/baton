package launchd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderAndProgram(t *testing.T) {
	p := Render(Plist{Label: "dev.task.watch", Program: "/b/baton", Args: []string{"watch"},
		Env: map[string]string{"PATH": "/usr/bin", "HOME": "/h", "BATON_ROOTS": "/a&b:/c"}, Home: "/h", Log: "/h/l.log"})
	for _, want := range []string{"<string>dev.task.watch</string>", "<key>BATON_ROOTS</key>\n    <string>/a&amp;b:/c</string>",
		"<key>StandardOutPath</key>\n  <string>/h/l.log</string>", "<key>SuccessfulExit</key>\n    <false/>"} {
		if !strings.Contains(p, want) {
			t.Errorf("plist lacks %q:\n%s", want, p)
		}
	}
	if got := Program(p); strings.Join(got, " ") != "/b/baton watch" {
		t.Errorf("program %q", got)
	}
}

func TestInstallUninstallStatus(t *testing.T) {
	dir := t.TempDir()
	var calls []string
	lint := error(nil)
	a := Agent{Label: "dev.task.watch", Dir: filepath.Join(dir, "LaunchAgents"), Launchctl: true,
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			switch {
			case name == "plutil":
				return "", lint
			case name == "launchctl" && args[0] == "print":
				return "gui/501/dev.task.watch = {\n\tstate = running\n\tpid = 42\n\tlast exit code = 0\n\tother = x\n}", nil
			}
			return "", nil
		}}
	if ok, _, _ := a.Status(context.Background()); ok {
		t.Error("installed before install")
	}
	if err := a.Install(context.Background(), "<plist/>"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(a.Path()); string(b) != "<plist/>" {
		t.Errorf("plist %q", b)
	}
	got := strings.Join(calls, "|")
	if !strings.Contains(got, "plutil -lint "+a.Path()+".tmp") || !strings.Contains(got, "launchctl bootout gui/") ||
		!strings.Contains(got, "launchctl bootstrap gui/") {
		t.Errorf("calls %q", calls)
	}
	ok, lines, loaded := a.Status(context.Background())
	if !ok || !loaded || len(lines) != 3 {
		t.Errorf("status %v %q %v", ok, lines, loaded)
	}
	lint = errors.New("bad")
	if err := a.Install(context.Background(), "<bad"); err == nil || !strings.Contains(err.Error(), "does not lint") {
		t.Errorf("lint: %v", err)
	}
	if b, _ := os.ReadFile(a.Path()); string(b) != "<plist/>" {
		t.Error("a plist that does not lint replaced the good one")
	}
	calls = nil
	if err := a.Uninstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Path()); err == nil || !strings.HasPrefix(calls[0], "launchctl bootout") {
		t.Errorf("uninstall left %s, calls %q", a.Path(), calls)
	}
}
