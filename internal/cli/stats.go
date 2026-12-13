package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/stats"
	"github.com/KeveenMenezes/baton/internal/store"
)

func init() {
	register(Command{Name: "stats", Usage: "stats [--days N] [--json] [--save]",
		Summary: "token use per agent session, the task cycle's numbers, the agents' task calls", Run: runStats})
}

// statsUsage is argparse's usage line of stats.py.
const statsUsage = "[-h] [--days DAYS] [--json] [--save]"

// runStats is `stats`. Ported from dotfiles task/stats.py (argparse: a long option may be cut to a unique prefix).
func runStats(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	prog := e.Prog + " stats"
	fail := func(msg string) error {
		fmt.Fprintf(errw, "usage: %s %s\n%s: error: %s\n", prog, statsUsage, prog, msg)
		return exitCode(2)
	}
	o := stats.Options{Roots: e.st.Roots, Vaults: e.st.Vaults, ClaudeDirs: e.ClaudeDirs, Days: 7, Now: host.Now()}
	o.Home = host.Getenv("HOME") // os.path.expanduser
	var asJSON, save bool
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-h" || a == "--help" {
			fmt.Fprintf(out, "usage: %s %s\n\noptions:\n  -h, --help   show this help message and exit\n  --days DAYS\n  --json\n"+
				"  --save       write the summary to <first task root>/_stats/<date>.json\n", prog, statsUsage)
			return nil
		}
		name, val, inline := strings.Cut(a, "=")
		opt := ""
		if strings.HasPrefix(name, "--") && len(name) > 2 {
			for _, o := range []string{"--days", "--json", "--save"} {
				if strings.HasPrefix(o, name) {
					opt = o
				}
			}
		}
		switch opt {
		case "--days":
			if !inline {
				if i+1 >= len(args) || (strings.HasPrefix(args[i+1], "-") && !isNumber(args[i+1])) {
					return fail("argument --days: expected one argument")
				}
				i++
				val = args[i]
			}
			f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
			if err != nil {
				return fail(fmt.Sprintf("argument --days: invalid float value: '%s'", val))
			}
			o.Days, o.DaysGiven = f, true
		case "--json", "--save":
			if inline {
				return fail(fmt.Sprintf("argument %s: ignored explicit argument '%s'", opt, val))
			}
			asJSON = asJSON || opt == "--json"
			save = save || opt == "--save"
		default:
			return fail("unrecognized arguments: " + strings.Join(args[i:], " "))
		}
	}
	r := stats.Collect(o)
	if save && len(o.Roots) > 0 {
		p, err := store.SaveStats(o.Roots[0], o.Now.Format("2006-01-02"), []byte(r.JSON()))
		if err != nil {
			return err
		}
		fmt.Fprintf(errw, "saved: %s\n", p)
	}
	if asJSON {
		_, err = io.WriteString(out, r.JSON()+"\n")
		return err
	}
	_, err = io.WriteString(out, r.Text())
	return err
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}
