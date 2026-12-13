package none

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestOpenPrintsTheCommand(t *testing.T) {
	var b bytes.Buffer
	p, err := Mux{W: &b}.Open(context.Background(), "env", "implementer", "/tmp/t", []string{"claude", "--resume", "x"})
	if err != nil || p.Label != "implementer" {
		t.Fatalf("Open: %+v, %v", p, err)
	}
	if !strings.Contains(b.String(), `cd "/tmp/t" && claude --resume x`) {
		t.Fatalf("output: %q", b.String())
	}
}
