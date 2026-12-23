package cli

import (
	"slices"
	"strings"
	"testing"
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
