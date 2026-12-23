package cli

import (
	"slices"
	"strings"
	"testing"

	muxfake "github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/tracker"
	"github.com/KeveenMenezes/baton/internal/tracker/fake"
)

func TestParse(t *testing.T) {
	e := &env{}
	e.Prog = "baton"
	for _, c := range []struct {
		name string
		args string
		most int
		rest []string
		yes  bool
		dry  bool
		note string
		list []string
		err  string
	}{
		{name: "flags after", args: "t1 body --yes", most: 2, rest: []string{"t1", "body"}, yes: true},
		{name: "flags before", args: "--yes t1 body", most: 2, rest: []string{"t1", "body"}, yes: true},
		{name: "short forms", args: "t1 -y -n", most: 1, rest: []string{"t1"}, yes: true, dry: true},
		{name: "value", args: "--note x t1", most: 1, rest: []string{"t1"}, note: "x"},
		{name: "value with =", args: "t1 --note=a=b", most: 1, rest: []string{"t1"}, note: "a=b"},
		{name: "a value may look like a flag", args: "--note --yes", most: 0, note: "--yes"},
		{name: "repeated", args: "--step a --step b", most: 0, list: []string{"a", "b"}},
		{name: "after -- all is text", args: "t1 -- --yes", most: 2, rest: []string{"t1", "--yes"}},
		{name: "a dash alone is text", args: "- 3", most: -1, rest: []string{"-", "3"}},
		{name: "unknown", args: "t1 --nope", most: 1, err: "unknown flag --nope (usage: baton x)"},
		{name: "no value", args: "t1 --note", most: 1, err: "--note needs a value"},
		{name: "value to a switch", args: "--yes=1", most: 1, err: "--yes takes no value"},
		{name: "too many", args: "t1 t2", most: 1, err: `unexpected argument "t2"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			var yes, dry bool
			var note string
			var list []string
			rest, err := e.parse("x", strings.Fields(c.args), c.most, opts{"--yes": &yes, "--dry-run": &dry, "--note": &note, "--step": &list})
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err %v, want %q", err, c.err)
				}
				return
			}
			if err != nil || !slices.Equal(rest, c.rest) || yes != c.yes || dry != c.dry || note != c.note || !slices.Equal(list, c.list) {
				t.Errorf("rest %q yes %v dry %v note %q list %q err %v", rest, yes, dry, note, list, err)
			}
		})
	}
	// a command that does not take --yes does not take -y either
	if _, err := e.parse("x", []string{"-y"}, 1, nil); err == nil {
		t.Error("-y accepted by a command without --yes")
	}
}

// Every subcommand refuses a flag it does not have, before it does anything.
func TestUnknownFlagRefused(t *testing.T) {
	dir, run := fixture(t, nil)
	ticketed(t, dir, "me/tool#5")
	f := &fake.Tracker{Starts: map[string]tracker.Started{"me/tool#5": {Done: []string{"assigned to me"}}}}
	withTracker(t, f)
	m := &muxfake.Mux{}
	host.Mux = m
	before := readMD(t, dir)
	for _, c := range []string{
		"tracker start t1 --dry-run", "tracker start -n t1", "tracker --dry-run start t1", "tracker start t1 t2",
		"tracker create Task x -n", "tracker create Task x --dry-run", "tracker create Task x d 1 extra",
		"tracker pr /w/a --foo", "tracker item me/tool#5 --foo", "tracker items 1 --foo", "tracker wiql q --foo", "tracker me --foo",
		"map t1 show --foo", "map t1 mermaid --json", "map t1 order --foo --json", "map t1 order extra", "map t1 render --foo",
		"map t1 render --watch --foo", "map t1 add-node a api --foo", "map t1 add-node a api A -n", "map t1 add-edge a --foo",
		"map t1 set a --foo", "tickets --foo", "tickets extra", "handoff t1 old --foo", "handoff t1 old extra", "path t1 --foo",
		"watch install --dry-run", "watch uninstall --dry-run", "watch uninstall extra", "watch status --foo",
		"hub --help-keys --foo", "bg t1 --dry-run", "bg t1 extra", "bg --foo", "run-tab t1 --foo", "run-tab t1 extra", "version --foo", "visual trail --foo", "visual report t1 --foo",
	} {
		if code, out, errw := run(strings.Fields(c)...); code == 0 || out != "" || !strings.Contains(errw, "usage: ") {
			t.Errorf("%s: %d %q %q", c, code, out, errw)
		}
	}
	if len(f.Calls) != 0 || len(m.Calls) != 0 || readMD(t, dir) != before {
		t.Errorf("a refused command acted: %q %q", f.Calls, m.Calls)
	}
	if code, out, errw := run("map", "t1", "order", "--json"); code != 0 || !strings.HasPrefix(out, "[") && !strings.HasPrefix(out, "{") {
		t.Errorf("order --json: %d %q %q", code, out, errw)
	}
}
