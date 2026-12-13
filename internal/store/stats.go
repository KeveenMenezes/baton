package store

import "path/filepath"

// SaveStats writes `stats --save`'s report to <root>/_stats/<date>.json (atomically, mode 0644 like stats.py's
// open(…, "w") under the usual umask) and returns its path.
// Ported from stats.py's --save (dotfiles task/stats.py).
func SaveStats(root, date string, data []byte) (string, error) {
	p := filepath.Join(root, "_stats", date+".json")
	return p, writeAtomicMode(p, data, ".stats-", 0o644)
}
