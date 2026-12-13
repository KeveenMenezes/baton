package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/KeveenMenezes/baton/internal/config"
)

// baton config: the config file (~/.config/baton/config.toml, ADR 0006).

func init() {
	register(Command{Name: "config", Usage: configUsage,
		Summary: "the config file: where it is, the values in use, validate it, write a template, the spaces (--json for scripts)",
		Run:     runConfig})
}

const configUsage = "config path|show|check|init|spaces [--json]"

func runConfig(args []string, out, _ io.Writer) error {
	if len(args) == 2 && args[0] == "spaces" && args[1] == "--json" || len(args) == 1 && args[0] == "spaces" {
		return configSpaces(out, len(args) == 2)
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: %s %s", prog(), configUsage)
	}
	path := config.Path(host.Getenv)
	switch args[0] {
	case "path":
		if path == "" {
			return fmt.Errorf("no config path: set BATON_CONFIG, XDG_CONFIG_HOME or HOME")
		}
		_, err := fmt.Fprintln(out, path)
		return err
	case "check":
		c, err := config.Load(host.Getenv)
		if err != nil {
			return err
		}
		if c.File == "" {
			_, err = fmt.Fprintf(out, "no config file (%s): the defaults and the environment\n", or(path, "no path"))
			return err
		}
		n := len(c.Spaces)
		if c.DefaultSpaces {
			n = 0
		}
		_, err = fmt.Fprintf(out, "%s: ok (%d spaces, %d preflight checks)\n", c.File, n, len(c.Preflight))
		return err
	case "show":
		c, err := config.Load(host.Getenv)
		if err != nil {
			return err
		}
		e := config.FromEnv(host.Getenv, c)
		fmt.Fprintf(out, "# %s\n", or(e.File, "no config file ("+or(path, "no path")+"): defaults"))
		for _, s := range e.Settings() {
			fmt.Fprintf(out, "%-32s %-44s # %s\n", s.Key, s.Value, s.Source)
		}
		return nil
	case "init":
		if path == "" {
			return fmt.Errorf("no config path: set BATON_CONFIG, XDG_CONFIG_HOME or HOME")
		}
		if err := config.Init(path); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "wrote %s: edit its spaces, then %s config check\n", path, prog())
		return err
	}
	return fmt.Errorf("usage: %s %s", prog(), configUsage)
}

// spaceRow is one space as config spaces --json prints it: what the scripts around baton need (a repos folder, an
// inbox) without reading the file themselves.
type spaceRow struct {
	Name         string `json:"name"`
	Root         string `json:"root"`
	Notes        string `json:"notes"`
	Repos        string `json:"repos"`
	Tracker      string `json:"tracker"`
	BranchPrefix string `json:"branch_prefix"`
	Inbox        string `json:"inbox"`
}

// configSpaces prints the spaces in use (the file's, or the environment's), as the life-cycle commands see them.
func configSpaces(out io.Writer, asJSON bool) error {
	c, err := config.Load(host.Getenv)
	if err != nil {
		return err
	}
	e := config.FromEnv(host.Getenv, c)
	at := func(l []string, i int) string {
		if i < len(l) {
			return l[i]
		}
		return ""
	}
	rows := []spaceRow{}
	for i, root := range e.Roots {
		rows = append(rows, spaceRow{Name: at(e.Spaces, i), Root: root, Notes: at(e.Notes, i), Repos: at(e.Life.Repos, i),
			Tracker: at(e.Life.Trackers, i), BranchPrefix: at(e.Life.Prefixes, i), Inbox: at(e.Life.Inboxes, i)})
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tROOT\tNOTES\tREPOS\tTRACKER")
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Name, r.Root, or(r.Notes, "-"), or(r.Repos, "-"), r.Tracker)
	}
	return tw.Flush()
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
