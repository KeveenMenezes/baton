// Package systemd installs `baton watch` as a systemd user service (Linux): it renders the unit, writes it under
// ~/.config/systemd/user and enables it with systemctl --user. The launchd adapter's counterpart (ADR 0009).
package systemd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Unit is what the service runs: Program with Args, the environment, the working folder and the log.
type Unit struct {
	Description string
	Program     string
	Args        []string
	Env         map[string]string
	Home        string
	Log         string
}

// quote is one word of a unit file: in double quotes, with systemd's escapes; % (specifiers) and, in a command
// line, $ (variables) doubled.
func quote(s string, command bool) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "%", "%%").Replace(s)
	if command {
		s = strings.ReplaceAll(s, "$", "$$")
	}
	return `"` + s + `"`
}

// path is a file name in a setting that takes no quotes (WorkingDirectory=, StandardOutput=append:): % doubled.
func path(s string) string { return strings.ReplaceAll(s, "%", "%%") }

// Render is the unit: started with the user's session, brought back when it exits with an error, at most once a
// minute.
func Render(u Unit) string {
	var b strings.Builder
	b.WriteString("# written by `baton watch install`: it runs `baton watch` with your session and brings it back if it fails.\n")
	b.WriteString("[Unit]\nDescription=" + u.Description + "\n\n[Service]\nType=simple\nExecStart=")
	words := []string{quote(u.Program, true)}
	for _, a := range u.Args {
		words = append(words, quote(a, true))
	}
	b.WriteString(strings.Join(words, " ") + "\n")
	keys := make([]string, 0, len(u.Env))
	for k := range u.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString("Environment=" + quote(k+"="+u.Env[k], false) + "\n")
	}
	b.WriteString("WorkingDirectory=" + path(u.Home) + "\n")
	b.WriteString("Restart=on-failure\nRestartSec=60\n")
	if u.Log != "" {
		b.WriteString("StandardOutput=append:" + path(u.Log) + "\nStandardError=append:" + path(u.Log) + "\n")
	}
	b.WriteString("\n[Install]\nWantedBy=default.target\n")
	return b.String()
}

// Agent is one user service: its name (without .service), the unit folder, and whether to load it (systemctl;
// tests only write the file).
type Agent struct {
	Name      string
	Dir       string
	Systemctl bool
	// Run runs a tool and returns its output (nil: os/exec).
	Run func(ctx context.Context, name string, args ...string) (string, error)
}

// Path is the unit's file.
func (a Agent) Path() string { return filepath.Join(a.Dir, a.unit()) }

func (a Agent) unit() string { return a.Name + ".service" }

func (a Agent) run(ctx context.Context, args ...string) (string, error) {
	args = append([]string{"--user"}, args...)
	if a.Run != nil {
		return a.Run(ctx, "systemctl", args...)
	}
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	return string(out), err
}

// Install writes the unit (atomically), reloads systemd and enables and (re)starts the service. The log's folder
// is made: systemd does not make it.
func (a Agent) Install(ctx context.Context, unit, log string) error {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return fmt.Errorf("systemd user folder: %w", err)
	}
	if log != "" {
		if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
			return fmt.Errorf("log folder: %w", err)
		}
	}
	f := a.Path()
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, []byte(unit), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, f); err != nil {
		return fmt.Errorf("write %s: %w", f, err)
	}
	if !a.Systemctl {
		return nil
	}
	if out, err := a.run(ctx, "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl --user daemon-reload failed: %s", strings.TrimSpace(out))
	}
	if out, err := a.run(ctx, "enable", a.unit()); err != nil {
		return fmt.Errorf("systemctl --user enable %s failed: %s", a.unit(), strings.TrimSpace(out))
	}
	if out, err := a.run(ctx, "restart", a.unit()); err != nil {
		return fmt.Errorf("systemctl --user restart %s failed: %s", a.unit(), strings.TrimSpace(out))
	}
	return nil
}

// Uninstall stops and disables the service and removes its unit.
func (a Agent) Uninstall(ctx context.Context) error {
	if a.Systemctl {
		_, _ = a.run(ctx, "disable", "--now", a.unit())
	}
	if err := os.Remove(a.Path()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", a.Path(), err)
	}
	if a.Systemctl {
		_, _ = a.run(ctx, "daemon-reload")
	}
	return nil
}

// Status says whether the unit is there, and what systemd says of the service (its load and active state, main pid
// and last exit status; loaded false when systemd has not loaded it).
func (a Agent) Status(ctx context.Context) (installed bool, lines []string, loaded bool) {
	if _, err := os.Stat(a.Path()); err != nil {
		return false, nil, false
	}
	out, err := a.run(ctx, "show", a.unit(), "-p", "LoadState", "-p", "ActiveState", "-p", "SubState", "-p", "MainPID",
		"-p", "ExecMainStatus")
	if err != nil {
		return true, nil, false
	}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, "\t"+l)
			if l == "LoadState=loaded" {
				loaded = true
			}
		}
	}
	return true, lines, loaded
}
