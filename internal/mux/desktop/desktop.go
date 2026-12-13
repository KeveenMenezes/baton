// Package desktop shows a desktop notification, for the adapters whose multiplexer has none of its own (tmux,
// none).
package desktop

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Notifier is the notifier of the system baton runs on (osascript on macOS, notify-send on Linux when installed);
// nil when there is none.
func Notifier(goos string) func(ctx context.Context, title, body string) error {
	switch goos {
	case "darwin":
		return func(ctx context.Context, title, body string) error {
			script := fmt.Sprintf("display notification %s with title %s", appleString(body), appleString(title))
			return exec.CommandContext(ctx, "osascript", "-e", script).Run()
		}
	case "linux", "freebsd", "openbsd", "netbsd":
		if _, err := exec.LookPath("notify-send"); err != nil {
			return nil
		}
		return func(ctx context.Context, title, body string) error {
			return exec.CommandContext(ctx, "notify-send", "--", title, body).Run()
		}
	}
	return nil
}

// appleString is s as an AppleScript string literal.
func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
