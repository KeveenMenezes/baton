package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	code := Run(args, &out, &errw)
	return code, out.String(), errw.String()
}

func TestHelpListsCommands(t *testing.T) {
	code, out, _ := run("help")
	if code != 0 || !strings.Contains(out, "version") || !strings.Contains(out, "step") {
		t.Fatalf("help: %d %q", code, out)
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, errw := run("nope"); code != 2 || !strings.Contains(errw, "unknown command") {
		t.Fatalf("unknown: %d %q", code, errw)
	}
}

func TestStep(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"step", "build", "check"}, "build → check: usual"},
		{[]string{"step", "dev", "pr"}, "build → ship: unusual"},
		{[]string{"step", "build", "ship", "--no-check"}, "build → ship: usual"},
	}
	for _, tt := range tests {
		code, out, errw := run(tt.args...)
		if code != 0 || !strings.Contains(out, tt.want) {
			t.Errorf("%v: %d %q %q", tt.args, code, out, errw)
		}
	}
}
