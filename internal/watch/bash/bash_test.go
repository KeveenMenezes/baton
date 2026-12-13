package bash

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTask(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "task")
	script := "#!/bin/sh\necho \"$* np=${TASK_NO_AUTOPARK:-}\" >>" + log + "\n" +
		"case $1 in autopark) echo 'parked t1';; epic) [ -n \"$FAIL\" ] && { echo '→ t1' >&2; echo 'error: boom' >&2; exit 1; };; esac\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tk := Task{Bin: bin}
	if err := tk.EpicSync(ctx); err != nil {
		t.Fatal(err)
	}
	if out, _ := tk.Autopark(ctx); out != "parked t1\n" {
		t.Errorf("autopark %q", out)
	}
	_ = tk.CycleTick(ctx, "t1", true)
	_ = tk.CycleTick(ctx, "t2", false)
	b, _ := os.ReadFile(log)
	want := "epic sync --all np=1\nautopark np=\n__cycle-tick t1 --sync np=\n__cycle-tick t2 np=\n"
	if string(b) != want {
		t.Errorf("calls\n%s\nwant\n%s", b, want)
	}
	err := Task{Bin: bin, Env: append(os.Environ(), "FAIL=1")}.EpicSync(ctx)
	if err == nil || !strings.HasSuffix(err.Error(), "error: boom") {
		t.Errorf("failure: %v", err)
	}
}
