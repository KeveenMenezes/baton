package store

import "path/filepath"

// SaveStats writes `stats --save`'s report to <root>/_stats/<date>.json (atomically) and returns its path.
// Ported from stats.py's --save (dotfiles task/stats.py).
func SaveStats(root, date string, data []byte) (string, error) {
	p := filepath.Join(root, "_stats", date+".json")
	return p, writeAtomic(p, data, ".stats-")
}
