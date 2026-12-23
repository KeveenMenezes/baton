package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/mapgraph"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tui/cyclepanel"
	"github.com/KeveenMenezes/baton/internal/tui/mappanel"
	"github.com/KeveenMenezes/baton/internal/tui/panel"
)

// The change map (.task/map.json); render draws with internal/mapgraph (no graph-easy).
// Ported from cmd_map (dotfiles task/cycle.sh) and map.py.

func init() {
	register(Command{Name: "map", Usage: "map <id|.> add-node|add-edge|set|order|show|mermaid|render [--watch] …",
		Summary: "the change map: what the change touches and what depends on what", Run: runMap})
}

// norm gives every node its status in today's words, as map.py's load does (none: planned).
func norm(m cycle.Map) cycle.Map {
	m.Nodes = append([]cycle.Node{}, m.Nodes...)
	for i := range m.Nodes {
		if m.Nodes[i].Status == "" {
			m.Nodes[i].Status = "planned"
		}
		m.Nodes[i].Status = cycle.NormStatus(m.Nodes[i].Status)
	}
	return m
}

// usageErr is an argparse error of map.py (the bash task): the usage, then "<prog>: error: msg", exit 2.
type usageErr struct{ sub, msg string }

func (u usageErr) Error() string { return u.msg }

var mapUsage = map[string]string{
	"add-node": "[-h] [--summary SUMMARY] [--link LINK] [--status {STATUSES}] id {KINDS} label",
	"add-edge": "[-h] from to",
	"set":      "[-h] node {STATUSES}",
	"render":   "[-h] [--cols COLS] [--lines LINES] [--title TITLE] [--no-color]",
}

func (e *env) mapUsageErr(err error) error {
	var u usageErr
	if !errors.As(err, &u) {
		return err
	}
	prog := fmt.Sprintf("%s map <id> %s", e.Prog, u.sub)
	// placeholders, not Sprintf verbs: a usage with no verb would get "%!(EXTRA …)" appended
	usage := strings.NewReplacer("KINDS", strings.Join(cycle.NodeKinds, ","),
		"STATUSES", strings.Join(cycle.NodeStatuses, ",")).Replace(mapUsage[u.sub])
	fmt.Fprintf(e.errw, "usage: %s %s\n%s: error: %s\n", prog, usage, prog, u.msg)
	return exitCode(2)
}

// choice is argparse's choices check.
func choice(sub, arg, v string, of []string) error {
	for _, c := range of {
		if v == c {
			return nil
		}
	}
	q := make([]string, len(of))
	for i, c := range of {
		q[i] = "'" + c + "'"
	}
	return usageErr{sub, fmt.Sprintf("argument %s: invalid choice: '%s' (choose from %s)", arg, v, strings.Join(q, ", "))}
}

// positional checks the count of positional arguments as argparse does.
func positional(sub string, pos []string, names ...string) error {
	if len(pos) < len(names) {
		return usageErr{sub, "the following arguments are required: " + strings.Join(names[len(pos):], ", ")}
	}
	if len(pos) > len(names) {
		return usageErr{sub, "unrecognized arguments: " + strings.Join(pos[len(names):], " ")}
	}
	return nil
}

// mapArgs is parse with map.py's errors: the flags of o in any position, then exactly the positional names.
func mapArgs(sub string, args []string, o opts, names ...string) ([]string, error) {
	pos, err := splitFlags(args, o)
	if err != nil {
		return nil, usageErr{sub, err.Error()}
	}
	return pos, positional(sub, pos, names...)
}

// nodeArgs reads add-node's arguments: id kind label, and --summary, --link, --status anywhere (also --x=v).
func nodeArgs(args []string) (cycle.Node, error) {
	n := cycle.Node{Status: "planned"}
	pos, err := splitFlags(args, opts{"--summary": &n.Summary, "--link": &n.Link, "--status": &n.Status})
	if err != nil {
		return n, usageErr{"add-node", err.Error()}
	}
	n.Status = cycle.NormStatus(n.Status)
	if err := choice("add-node", "--status", n.Status, cycle.NodeStatuses); err != nil {
		return n, err
	}
	if len(pos) >= 2 {
		if err := choice("add-node", "kind", pos[1], cycle.NodeKinds); err != nil {
			return n, err
		}
	}
	if err := positional("add-node", pos, "id", "kind", "label"); err != nil {
		return n, err
	}
	n.ID, n.Kind, n.Label = pos[0], pos[1], pos[2]
	return n, nil
}

func runMap(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) < 2 {
		return e.usage("map <id> add-node|add-edge|set|render [--watch]|mermaid|order|show")
	}
	id, sub, args := args[0], args[1], args[2:]
	r, err := e.task(id)
	if err != nil {
		return err
	}
	edit := func(fn func(cycle.Map) (cycle.Map, bool, error)) error {
		_, err := e.st.UpdateMap(r.NoteDir, func(m cycle.Map) (cycle.Map, bool, error) { return fn(norm(m)) })
		return err
	}
	switch sub {
	case "add-node":
		n, err := nodeArgs(args)
		if err != nil {
			return e.mapUsageErr(err)
		}
		if err := edit(func(m cycle.Map) (cycle.Map, bool, error) {
			m, err := m.AddNode(n)
			return m, err == nil, err
		}); err != nil {
			return err
		}
		e.effects(r, []cycle.Effect{{"map-pane"}}) // the map pane under the cycle panel, once the map has a node
		return nil
	case "add-edge":
		args, err := mapArgs(sub, args, nil, "from", "to")
		if err != nil {
			return e.mapUsageErr(err)
		}
		return edit(func(m cycle.Map) (cycle.Map, bool, error) { return m.AddEdge(args[0], args[1]) })
	case "set":
		args, err := splitFlags(args, nil)
		if err != nil {
			return e.mapUsageErr(usageErr{sub, err.Error()})
		}
		logged := strings.Join(args, " → ") // the bash logs what it was given
		if len(args) == 2 {
			args[1] = cycle.NormStatus(args[1])
			if err := choice(sub, "status", args[1], cycle.NodeStatuses); err != nil {
				return e.mapUsageErr(err)
			}
		}
		if err := positional(sub, args, "node", "status"); err != nil {
			return e.mapUsageErr(err)
		}
		if err := edit(func(m cycle.Map) (cycle.Map, bool, error) {
			m, err := m.Set(args[0], args[1])
			return m, err == nil, err
		}); err != nil {
			return err
		}
		e.logTask(r, "map: "+logged)
		return nil
	case "order", "show", "mermaid":
		var asJSON bool
		usage, o := "map <id> "+sub, opts{}
		if sub == "order" {
			usage, o = usage+" [--json]", opts{"--json": &asJSON}
		}
		if _, err := e.parse(usage, args, 0, o); err != nil {
			return err
		}
		m, err := e.st.Map(r.NoteDir)
		if err != nil {
			return err
		}
		m = norm(m)
		var txt string
		switch {
		case sub == "show":
			txt = store.MapJSON(m) + "\n"
		case sub == "mermaid":
			txt = m.Mermaid()
		case asJSON:
			txt = store.OrderJSON(m) + "\n"
		default:
			txt = m.OrderText()
		}
		_, err = io.WriteString(out, txt)
		return err
	case "render":
		o, watch, err := renderOptions(args)
		if err != nil {
			return e.mapUsageErr(err)
		}
		if watch {
			return e.mapWatch(r)
		}
		o.Prog = e.Prog
		m, err := e.st.Map(r.NoteDir)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, mapgraph.Render(norm(m), o))
		return err
	}
	return fmt.Errorf("%s map: unknown command '%s'", e.Prog, sub)
}

// renderOptions parses `map render [--cols N] [--lines N] [--title T] [--no-color] [--watch]`. The width defaults as
// Python's shutil.get_terminal_size: COLUMNS, else the terminal on stdout, else 100.
func renderOptions(args []string) (o mapgraph.Options, watch bool, err error) {
	var cols, lines string
	var noColor bool
	if _, err := mapArgs("render", args, opts{"--cols": &cols, "--lines": &lines, "--title": &o.Title,
		"--no-color": &noColor, "--watch": &watch}); err != nil {
		return o, false, err
	}
	o.Color = !noColor
	for _, f := range []struct {
		name, v string
		to      *int
	}{{"--cols", cols, &o.Cols}, {"--lines", lines, &o.Lines}} {
		if f.v == "" {
			continue
		}
		if *f.to, err = strconv.Atoi(f.v); err != nil {
			return o, false, usageErr{"render", fmt.Sprintf("argument %s: invalid int value: '%s'", f.name, f.v)}
		}
	}
	if o.Cols <= 0 {
		if n, err := strconv.Atoi(host.Getenv("COLUMNS")); err == nil && n > 0 {
			o.Cols = n
		} else if n := host.Cols(); n > 0 {
			o.Cols = n
		} else {
			o.Cols = 100
		}
	}
	return o, watch, nil
}

// mapWatch is `map <id> render --watch`: the map in a panel redrawn when map.json changes and on a resize; ? r.
// Ported from map_sig/map_frame/map_key on panel_watch (dotfiles task/cycle.sh).
func (e *env) mapWatch(r store.Ref) error {
	title := cyclepanel.Title(r.ID, "map", e.accountOf(r))
	p := store.Path(r.NoteDir, "map.json")
	cols, lines := atoiOr(host.Getenv("BOARD_COLS"), 0), atoiOr(host.Getenv("BOARD_LINES"), 0)
	m := &panel.Model{Key: mappanel.Key, Cols: max(cols, 80), Lines: max(lines, 24), Fixed: cols > 0 && lines > 0,
		Sig: func() string {
			if fi, err := os.Stat(p); err == nil {
				return fmt.Sprintf("%d.%d", fi.ModTime().UnixNano(), fi.Size())
			}
			return ""
		},
		Frame: func(c, l int) string {
			mp, _ := e.st.Map(r.NoteDir)
			return mappanel.Frame(norm(mp), title, e.Prog, c, l)
		}}
	if t := host.Getenv("PANEL_TRACE"); t != "" {
		m.Trace = func(s string) { host.Append(t, s) }
	}
	return e.screen(m, "this panel needs a terminal")
}
