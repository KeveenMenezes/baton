package cli

import (
	"bufio"
	"bytes"
	"os"
	"strings"
	"testing"
)

// Without a terminal and with nothing to read, the answer is no; /dev/null is a character device, not a terminal.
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
	old, oldIn := os.Stdin, stdin
	os.Stdin = null
	defer func() { os.Stdin, stdin = old, oldIn }()
	for in, want := range map[string]bool{"": false, "\n": false, "n\n": false, "maybe\n": false, "yesterday\n": false,
		"y\n": true, "Y\n": true, "s": true, "yes\n": true, "SIM\n": true} {
		stdin = bufio.NewReader(strings.NewReader(in))
		var errw bytes.Buffer
		if got := ask("move anyway?", &errw); got != want {
			t.Errorf("answer %q: %v, want %v", in, got, want)
		}
	}
}
