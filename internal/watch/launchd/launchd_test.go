package launchd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	loaded := false
	a := Agent{Label: "dev.task.watch", Dir: filepath.Join(dir, "LaunchAgents"), Launchctl: true, Sleep: func(time.Duration) {},
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			switch {
			case name == "plutil":
				return "", lint
			case name == "launchctl" && args[0] == "bootout":
				loaded = false
			case name == "launchctl" && args[0] == "bootstrap":
				loaded = true
			case name == "launchctl" && args[0] == "print":
				if !loaded {
					return "Could not find service", errors.New("exit 113")
				}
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
	ok, lines, isLoaded := a.Status(context.Background())
	if !ok || !isLoaded || len(lines) != 3 {
		t.Errorf("status %v %q %v", ok, lines, isLoaded)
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

// TestInstallWaitsForSlowBootout: launchd keeps the old agent for a while after bootout (print still answers) and
// a bootstrap in that window fails; Install waits for print to fail and retries the bootstrap.
func TestInstallWaitsForSlowBootout(t *testing.T) {
	for _, tc := range []struct {
		name               string
		lingers, bootFails int
		wantErr            bool
	}{
		{"slow bootout", 7, 0, false},
		{"bootstrap fails twice", 0, 2, false},
		{"slow bootout and a failed bootstrap", 3, 1, false},
		{"bootstrap always fails", 0, 99, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			linger, boots, sleeps := 0, 0, 0
			loaded := true
			a := Agent{Label: "dev.task.watch", Dir: t.TempDir(), Launchctl: true, Sleep: func(time.Duration) { sleeps++ },
				Run: func(_ context.Context, name string, args ...string) (string, error) {
					if name != "launchctl" {
						return "", nil
					}
					calls = append(calls, args[0])
					switch args[0] {
					case "bootout":
						if loaded {
							linger = tc.lingers
						}
						loaded = false
					case "print":
						if linger > 0 {
							linger--
							return "state = running", nil
						}
						if !loaded {
							return "", errors.New("could not find service")
						}
						return "state = running", nil
					case "bootstrap":
						boots++
						if linger > 0 || boots <= tc.bootFails {
							return "Bootstrap failed: 5: Input/output error", errors.New("exit 5")
						}
						loaded = true
					}
					return "", nil
				}}
			err := a.Install(context.Background(), "<plist/>")
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "Input/output error") {
					t.Fatalf("want the bootstrap's error, got %v", err)
				}
				if boots != bootTries {
					t.Errorf("bootstrap tried %d times, want %d", boots, bootTries)
				}
				return
			}
			if err != nil {
				t.Fatalf("install: %v (calls %q)", err, calls)
			}
			if !loaded {
				t.Error("not loaded")
			}
			// the first bootstrap comes only after print failed
			first := strings.Index(strings.Join(calls, " "), "bootstrap")
			if !strings.Contains(strings.Join(calls, " ")[:first], "print") {
				t.Errorf("bootstrap before waiting: %q", calls)
			}
		})
	}
}
