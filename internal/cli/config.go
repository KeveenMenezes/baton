package cli

import (
	"fmt"
	"io"

	"github.com/KeveenMenezes/baton/internal/config"
)

// baton config: the config file (~/.config/baton/config.toml, ADR 0006).

func init() {
	register(Command{Name: "config", Usage: "config path|show|check|init",
		Summary: "the config file: where it is, the values in use, validate it, write a template", Run: runConfig})
}

func runConfig(args []string, out, _ io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: %s config path|show|check|init", prog())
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
	return fmt.Errorf("usage: %s config path|show|check|init", prog())
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
