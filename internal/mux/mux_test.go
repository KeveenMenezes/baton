package mux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommand(t *testing.T) {
	cases := []struct {
		s    Start
		want string
	}{
		{Start{Kind: "claude", Args: []string{"--session-id", "abc-1"}}, `sh -c 'exec "$@"' sh claude --session-id abc-1`},
		{Start{Name: "t1-impl", Kind: "claude", Dir: "/t/my task", Args: []string{"-n", "t1 · implementer", "--x", "it's"}},
			`sh -c 'cd "$1" && shift && export BATON_AGENT="$1" && shift && exec "$@"' sh '/t/my task' t1-impl claude -n 't1 · implementer' --x 'it'\''s'`},
		{Start{Kind: "claude", Args: []string{"", "$HOME", "a;b"}}, `sh -c 'exec "$@"' sh claude '' '$HOME' 'a;b'`},
	}
	for _, c := range cases {
		if got := Command(c.s); got != c.want {
			t.Errorf("Command(%+v)\n got %s\nwant %s", c.s, got, c.want)
		}
	}
}

// The line and the script run: in the folder, with BATON_AGENT, the words as they are. The line also from shells
// that are not POSIX (fish, nu) when they are installed.
func TestCommandRuns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my task")
	_ = os.MkdirAll(dir, 0o755)
	s := Start{Name: "t1-impl", Kind: "sh", Dir: dir, Args: []string{"-c", `printf '%s|%s|%s' "$PWD" "$BATON_AGENT" "$0"`, "a b · $x"}}
	want := dir + "|t1-impl|a b · $x"
	shells := [][]string{{"sh", "-c"}, {"bash", "-c"}, {"zsh", "-c"}, {"fish", "-c"}, {"nu", "--no-config-file", "-c"}}
	for _, sh := range shells {
		if _, err := exec.LookPath(sh[0]); err != nil {
			continue
		}
		cmd := Start{Name: s.Name, Kind: s.Kind, Dir: s.Dir, Args: []string{"-c", `printf "%s|%s|%s" "$PWD" "$BATON_AGENT" "$0"`, "a b · x"}}
		out, err := exec.Command(sh[0], append(sh[1:], Command(cmd))...).CombinedOutput()
		if got, _ := filepath.EvalSymlinks(strings.SplitN(string(out), "|", 2)[0]); err != nil || got == "" || !strings.HasSuffix(string(out), "|t1-impl|a b · x") {
			t.Errorf("%s: %q %v", sh[0], out, err)
		}
	}
	f := filepath.Join(t.TempDir(), "start.sh")
	if err := os.WriteFile(f, []byte(Script(s)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", f).CombinedOutput()
	if resolved, _ := filepath.EvalSymlinks(dir); err != nil || (string(out) != want && string(out) != resolved+"|t1-impl|a b · $x") {
		t.Errorf("script: %q %v, want %q", out, err, want)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Errorf("the script did not remove itself: %v", err)
	}
}
