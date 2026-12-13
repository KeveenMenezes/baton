package systemd

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	got := Render(Unit{Description: "baton watch", Program: "/home/u/go/bin/baton", Args: []string{"watch"},
		Env: map[string]string{"PATH": "/usr/bin:/bin", "HOME": "/home/u", "X": `50% "a" $b`}, Home: "/home/u",
		Log: "/home/u/.local/state/baton/watch.log"})
	want := "# written by `baton watch install`: it runs `baton watch` with your session and brings it back if it fails.\n" +
		"[Unit]\nDescription=baton watch\n\n[Service]\nType=simple\n" +
		`ExecStart="/home/u/go/bin/baton" "watch"` + "\n" +
		`Environment="HOME=/home/u"` + "\n" +
		`Environment="PATH=/usr/bin:/bin"` + "\n" +
		`Environment="X=50%% \"a\" $b"` + "\n" +
		"WorkingDirectory=/home/u\nRestart=on-failure\nRestartSec=60\n" +
		"StandardOutput=append:/home/u/.local/state/baton/watch.log\nStandardError=append:/home/u/.local/state/baton/watch.log\n" +
		"\n[Install]\nWantedBy=default.target\n"
	if got != want {
		t.Errorf("unit\n%s\nwant\n%s", got, want)
	}
	if q := quote("/a $HOME/b", true); q != `"/a $$HOME/b"` {
		t.Errorf("command quote %s", q)
	}
}

func TestInstall(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	var calls []string
	a := Agent{Name: "dev.task.watch", Dir: filepath.Join(dir, "user"), Systemctl: true,
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if args[1] == "show" {
				return "LoadState=loaded\nActiveState=active\nMainPID=42\n", nil
			}
			return "", nil
		}}
	if ok, _, _ := a.Status(ctx); ok {
		t.Fatal("installed before install")
	}
	log := filepath.Join(dir, "state", "watch.log")
	if err := a.Install(ctx, "[Unit]\n", log); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "user", "dev.task.watch.service")); err != nil || string(b) != "[Unit]\n" {
		t.Fatalf("unit %q %v", b, err)
	}
	if fi, err := os.Stat(filepath.Dir(log)); err != nil || !fi.IsDir() {
		t.Errorf("log folder: %v", err)
	}
	ok, lines, loaded := a.Status(ctx)
	if !ok || !loaded || !reflect.DeepEqual(lines, []string{"\tLoadState=loaded", "\tActiveState=active", "\tMainPID=42"}) {
		t.Errorf("status %v %q %v", ok, lines, loaded)
	}
	if err := a.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Path()); !os.IsNotExist(err) {
		t.Errorf("unit left: %v", err)
	}
	want := []string{
		"systemctl --user daemon-reload", "systemctl --user enable dev.task.watch.service",
		"systemctl --user restart dev.task.watch.service",
		"systemctl --user show dev.task.watch.service -p LoadState -p ActiveState -p SubState -p MainPID -p ExecMainStatus",
		"systemctl --user disable --now dev.task.watch.service", "systemctl --user daemon-reload",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls\n%q\nwant\n%q", calls, want)
	}
}
