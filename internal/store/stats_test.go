package store

import (
	"os"
	"path/filepath"
	"testing"
)

// stats --save leaves a 0644 report, as stats.py's open(…, "w") did (f4); the notes' state files stay 0600.
func TestSaveStatsMode(t *testing.T) {
	root := t.TempDir()
	p, err := SaveStats(root, "2026-12-13", []byte("{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(root, "_stats", "2026-12-13.json") {
		t.Fatalf("path %s", p)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, want 0644", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(p); string(b) != "{}\n" {
		t.Errorf("content %q", b)
	}
	q := filepath.Join(root, "t", ".task", "state.json")
	if err := writeAtomic(q, []byte("{}"), ".state-"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(q); fi.Mode().Perm() != 0o600 {
		t.Errorf("state.json mode %v, want 0600", fi.Mode().Perm())
	}
}
