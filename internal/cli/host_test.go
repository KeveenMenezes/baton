package cli

import (
	"bytes"
	"os"
	"testing"
)

// cycle_ask answers yes without a terminal on stdin ([[ -t 0 ]]); /dev/null is a character device, not a terminal.
func TestAskWithoutTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	if isTerminal(null) {
		t.Fatal("/dev/null taken for a terminal")
	}
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if isTerminal(f) {
		t.Fatal("a file taken for a terminal")
	}
	old := os.Stdin
	os.Stdin = null
	defer func() { os.Stdin = old }()
	var errw bytes.Buffer
	if !ttyAsk("move anyway?", &errw) || errw.Len() != 0 {
		t.Fatalf("stdin /dev/null: want yes and no prompt, got prompt %q", errw.String())
	}
}
