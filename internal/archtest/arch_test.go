package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/KeveenMenezes/baton/"

// allowed lists, per package (a prefix: subpackages included), the module packages it may import.
// Keep it in step with docs/architecture.md.
var allowed = map[string][]string{
	"internal/model":      {},
	"internal/cycle":      {"internal/model"},
	"internal/memory":     {},
	"internal/board":      {"internal/model", "internal/mux"},
	"internal/mapgraph":   {"internal/cycle", "internal/model"},
	"internal/stats":      {},
	"internal/config":     {},
	"internal/store":      {"internal/model", "internal/cycle", "internal/memory", "internal/config"},
	"internal/tracker":    {"internal/model", "internal/config", "internal/tracker"},
	"internal/mux":        {"internal/model", "internal/config", "internal/mux", "internal/agentstate"},
	"internal/agent":      {"internal/model", "internal/config", "internal/agent"},
	"internal/screen":     {"internal/model", "internal/cycle", "internal/board", "internal/mux", "internal/agent", "internal/config"},
	"internal/watch":      {"internal/model", "internal/config", "internal/memory", "internal/mux", "internal/store", "internal/watch"},
	"internal/preflight":  {"internal/config"},
	"internal/e2e":        {}, // runs the built binary only; its code is all in _test.go files
	"internal/agentstate": {},
	"internal/vcs":        {"internal/vcs"},
	"internal/assets":     {},
	"internal/shellcmd":   {},
	"internal/tui":        {"internal/model", "internal/cycle", "internal/board", "internal/mapgraph", "internal/memory", "internal/tui"},
	"internal/cli":        {"internal/"},
	"internal/archtest":   {},
	"cmd/":                {"internal/cli"},
}

// pure packages do no I/O of their own: no processes, no network.
var pure = []string{"internal/model", "internal/cycle", "internal/memory", "internal/board", "internal/mapgraph",
	"internal/shellcmd"}
var impure = []string{"os/exec", "net", "net/http"}

func rule(pkg string) ([]string, bool) {
	best, ok := "", false
	for p := range allowed {
		if (pkg == p || strings.HasPrefix(pkg, strings.TrimSuffix(p, "/")+"/")) && len(p) > len(best) {
			best, ok = p, true
		}
	}
	return allowed[best], ok
}

func has(prefixes []string, s string) bool {
	for _, p := range prefixes {
		if s == p || strings.HasPrefix(s, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

func TestLayering(t *testing.T) {
	root, _ := filepath.Abs("../..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		rules, ok := rule(pkg)
		if !ok {
			t.Errorf("%s: package %s has no rule in archtest (add it here and in docs/architecture.md)", path, pkg)
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			ip, _ := strconv.Unquote(im.Path.Value)
			if dep, ok := strings.CutPrefix(ip, module); ok && !has(rules, dep) {
				t.Errorf("%s: %s may not import %s (docs/architecture.md)", rel, pkg, dep)
			}
			if has(pure, pkg) && has(impure, ip) {
				t.Errorf("%s: %s is pure and may not import %s", rel, pkg, ip)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
