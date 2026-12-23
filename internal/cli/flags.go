package cli

import (
	"fmt"
	"regexp"
	"strings"
)

// opts are a command's flags: the name to a *bool, a *string (the next argument, or --flag=value) or a *[]string
// (given more than once). -y is --yes and -n is --dry-run wherever the command takes them.
type opts map[string]any

var (
	flagRE  = regexp.MustCompile(`^--?[A-Za-z][A-Za-z0-9-]*(=|$)`) // "- a note" and "-" are text, not flags
	aliases = map[string]string{"-y": "--yes", "-n": "--dry-run"}
)

// parse splits args into the flags of o, in any position, and the rest (at most most of them; -1: any number).
// An unknown flag, a missing value and an extra argument are errors: nothing is ignored in silence. After --,
// everything is text.
func (e *env) parse(usage string, args []string, most int, o opts) ([]string, error) {
	rest, err := splitFlags(args, o)
	if err == nil && most >= 0 && len(rest) > most {
		err = fmt.Errorf("unexpected argument %q", rest[most])
	}
	if err != nil {
		return nil, fmt.Errorf("%w (usage: %s %s)", err, e.Prog, usage)
	}
	return rest, nil
}

// splitFlags is parse without the count and the usage, for the commands that word their own errors (map).
func splitFlags(args []string, o opts) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if !flagRE.MatchString(a) {
			rest = append(rest, a)
			continue
		}
		name, val, has := strings.Cut(a, "=")
		to, ok := o[name]
		if !ok {
			if long := aliases[name]; long != "" {
				to, ok = o[long]
			}
		}
		if !ok {
			return nil, fmt.Errorf("unknown flag %s", name)
		}
		if b, isBool := to.(*bool); isBool {
			if has {
				return nil, fmt.Errorf("%s takes no value", name)
			}
			*b = true
			continue
		}
		if !has {
			if i++; i >= len(args) {
				return nil, fmt.Errorf("%s needs a value", name)
			}
			val = args[i]
		}
		switch t := to.(type) {
		case *string:
			*t = val
		case *[]string:
			*t = append(*t, val)
		}
	}
	return rest, nil
}

// parseApply is parse for the commands that only show what they would do until --yes (--apply is its older name);
// --dry-run wins over both.
func (e *env) parseApply(usage string, args []string, most int, o opts) (bool, []string, error) {
	var yes, apply, dry bool
	all := opts{"--yes": &yes, "--apply": &apply, "--dry-run": &dry}
	for k, v := range o {
		all[k] = v
	}
	rest, err := e.parse(usage, args, most, all)
	return (yes || apply) && !dry, rest, err
}
