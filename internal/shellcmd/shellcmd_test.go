package shellcmd

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/post-tool.json: what post-tool.sh (dotfiles task/hooks) gives for each command and output, recorded
// with the bash (testdata/record.sh).
func TestRecorded(t *testing.T) {
	b, err := os.ReadFile("testdata/post-tool.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Cmd, Out, PR, Run string
		Push, Test        bool
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := Push(c.Cmd, c.Out); got != c.Push {
			t.Errorf("Push(%q): %v", c.Cmd, got)
		}
		if got := PR(c.Cmd, c.Out); got != c.PR {
			t.Errorf("PR(%q): %q, want %q", c.Cmd, got, c.PR)
		}
		if run, ok := Test(c.Cmd, c.Out); ok != c.Test || run != c.Run {
			t.Errorf("Test(%q): %v %q, want %v %q", c.Cmd, ok, run, c.Test, c.Run)
		}
	}
}

func TestMask(t *testing.T) {
	cases := []struct{ in, want string }{
		{`a; b`, `a; b`},
		{`echo "x; y" 'a|b'`, "echo \x19x\x1a y\x19 \x1fa\x1cb\x1f"},
		{"cat <<EOF\na;b\nEOF\nc;d", "cat <<EOF\x1ea\x1ab\x1eEOF\nc;d"},
		{"cat <<'EOF'\n\"q\"\nEOF", "cat <<\x1fEOF\x1f\x1e\x19q\x19\x1eEOF"},
		{"cat <<EOF\nno end", "cat <<EOF\nno end"},
	}
	for _, c := range cases {
		if got := Mask(c.in); got != c.want {
			t.Errorf("Mask(%q) = %q, want %q", c.in, got, c.want)
		}
		if got := Unmask(Mask(c.in)); got != c.in {
			t.Errorf("Unmask(Mask(%q)) = %q", c.in, got)
		}
	}
}

func TestDir(t *testing.T) {
	cases := []struct{ cmd, want string }{
		{"git push", "/w"},
		{"git -C baton push", "/w/baton"},
		{`git -C "/a b" push`, "/a"},
		{"cd ~/x && git push", "/h/x"},
		{"  cd 'repo' && make check", "/w/repo"},
		{"echo; cd x && git push", "/w"},
	}
	for _, c := range cases {
		if got := Dir(c.cmd, "/w", "/h"); got != c.want {
			t.Errorf("Dir(%q) = %q, want %q", c.cmd, got, c.want)
		}
	}
}
