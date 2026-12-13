// Package launchd installs `baton watch` as a macOS launchd agent: it renders the plist, lints it and loads it
// with launchctl. Ported from cmd_watch install|uninstall|status and task/launchd/task-watch.plist (dotfiles);
// the label is the bash agent's (dev.task.watch), so installing one replaces the other.
package launchd

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Plist is what the agent runs: Program with Args, the environment, the home folder and the log.
type Plist struct {
	Label   string
	Program string
	Args    []string
	Env     map[string]string // PATH and HOME at least
	Home    string
	Log     string
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// Render is the plist: run at login, brought back when it exits with an error, at most once a minute.
func Render(p Plist) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- written by ` + "`baton watch install`" + `: it runs ` + "`baton watch`" + ` at login and brings it back if it exits. -->
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + esc(p.Label) + `</string>
  <key>ProgramArguments</key>
  <array>
`)
	for _, a := range append([]string{p.Program}, p.Args...) {
		b.WriteString("    <string>" + esc(a) + "</string>\n")
	}
	b.WriteString("  </array>\n  <key>EnvironmentVariables</key>\n  <dict>\n")
	keys := make([]string, 0, len(p.Env))
	for k := range p.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString("    <key>" + esc(k) + "</key>\n    <string>" + esc(p.Env[k]) + "</string>\n")
	}
	b.WriteString(`  </dict>
  <key>WorkingDirectory</key>
  <string>` + esc(p.Home) + `</string>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>ThrottleInterval</key>
  <integer>60</integer>
  <key>ProcessType</key>
  <string>Background</string>
  <key>StandardOutPath</key>
  <string>` + esc(p.Log) + `</string>
  <key>StandardErrorPath</key>
  <string>` + esc(p.Log) + `</string>
</dict>
</plist>
`)
	return b.String()
}

// Agent is one launchd agent: its label, the LaunchAgents folder, and whether to load it (launchctl; tests and
// TASK_WATCH_LAUNCHCTL=0 only write the file).
type Agent struct {
	Label     string
	Dir       string
	Launchctl bool
	// Run runs a tool and returns its output (nil: os/exec).
	Run func(ctx context.Context, name string, args ...string) (string, error)
}

// Path is the plist's file.
func (a Agent) Path() string { return filepath.Join(a.Dir, a.Label+".plist") }

func (a Agent) run(ctx context.Context, name string, args ...string) (string, error) {
	if a.Run != nil {
		return a.Run(ctx, name, args...)
	}
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

func (a Agent) target() string { return "gui/" + strconv.Itoa(os.Getuid()) + "/" + a.Label }

// Install writes the plist (linted with plutil when there is one), then unloads any agent with the label (the
// bash one included) and loads this one.
func (a Agent) Install(ctx context.Context, plist string) error {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return fmt.Errorf("launch agents folder: %w", err)
	}
	f := a.Path()
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, []byte(plist), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if _, err := exec.LookPath("plutil"); err == nil || a.Run != nil {
		if _, err := a.run(ctx, "plutil", "-lint", tmp); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("the rendered plist does not lint")
		}
	}
	if err := os.Rename(tmp, f); err != nil {
		return fmt.Errorf("write %s: %w", f, err)
	}
	if a.Launchctl {
		_, _ = a.run(ctx, "launchctl", "bootout", a.target())
		if _, err := a.run(ctx, "launchctl", "bootstrap", "gui/"+strconv.Itoa(os.Getuid()), f); err != nil {
			return fmt.Errorf("launchctl bootstrap failed (%s)", f)
		}
	}
	return nil
}

// Uninstall unloads the agent and removes its plist.
func (a Agent) Uninstall(ctx context.Context) error {
	if a.Launchctl {
		_, _ = a.run(ctx, "launchctl", "bootout", a.target())
	}
	if err := os.Remove(a.Path()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", a.Path(), err)
	}
	return nil
}

var statusLine = regexp.MustCompile(`^\s*(state|pid|last exit code) =`)

// Status says whether the plist is there, and what launchctl says of the loaded agent (its state, pid and last
// exit code lines; loaded false when launchctl does not know it).
func (a Agent) Status(ctx context.Context) (installed bool, lines []string, loaded bool) {
	if _, err := os.Stat(a.Path()); err != nil {
		return false, nil, false
	}
	out, err := a.run(ctx, "launchctl", "print", a.target())
	if err != nil {
		return true, nil, false
	}
	for _, l := range strings.Split(out, "\n") {
		if statusLine.MatchString(l) {
			lines = append(lines, l)
		}
	}
	return true, lines, len(lines) > 0
}

// Program reads the ProgramArguments of an installed plist (to tell the bash agent from baton's).
func Program(plist string) []string {
	i := strings.Index(plist, "<key>ProgramArguments</key>")
	if i < 0 {
		return nil
	}
	rest := plist[i:]
	j := strings.Index(rest, "</array>")
	if j < 0 {
		return nil
	}
	var out []string
	for _, m := range regexp.MustCompile(`<string>([^<]*)</string>`).FindAllStringSubmatch(rest[:j], -1) {
		out = append(out, m[1])
	}
	return out
}
