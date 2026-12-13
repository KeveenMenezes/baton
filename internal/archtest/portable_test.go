package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// unportable are what a string literal of the code may not hold outside the adapter that needs it: tools and
// flags only one system has (BSD date and stat, macOS's scutil and launchctl), a hard-coded Homebrew prefix, and one
// company's values, which belong in the user's config.toml (ADR 0008).
var unportable = []struct {
	rx      *regexp.Regexp
	why     string
	adapter string // the package it may live in ("": none)
}{
	{regexp.MustCompile(`\bdate\s+-v`), "BSD date -v (use time in Go)", ""},
	{regexp.MustCompile(`\bstat\s+-f`), "BSD stat -f (use os.Stat)", ""},
	{regexp.MustCompile(`\bscutil\b`), "macOS scutil (a [[preflight]] check in config.toml)", ""},
	{regexp.MustCompile(`/opt/homebrew`), "a Homebrew prefix (PATH finds the tool)", ""},
	{regexp.MustCompile(`\blaunchctl\b`), "macOS launchctl", "internal/watch/launchd"},
	{regexp.MustCompile(`\bosascript\b`), "macOS osascript", "internal/mux/desktop"},
	{regexp.MustCompile(`(?i)forticlient|\bwsql\b|\b14330\b|wiipo`), "a company's value (config.toml)", ""},
}

// TestPortable keeps the code runnable on macOS and Linux: only string literals count (a comment may name what it
// ports from).
func TestPortable(t *testing.T) {
	root, _ := filepath.Abs("../..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, u := range unportable {
				if u.rx.MatchString(s) && pkg != u.adapter {
					t.Errorf("%s: %q: %s", fset.Position(lit.Pos()), s, u.why)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The patterns catch what they are for.
func TestUnportablePatterns(t *testing.T) {
	for _, s := range []string{"date -v-1d", "stat -f %m", "scutil --nc list", "/opt/homebrew/bin", "launchctl print",
		"osascript -e", "FortiClient", "wsql -q", "127.0.0.1:14330"} {
		hit := false
		for _, u := range unportable {
			hit = hit || u.rx.MatchString(s)
		}
		if !hit {
			t.Errorf("%q is not caught", s)
		}
	}
}
