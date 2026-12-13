#!/usr/bin/env bash
# Regenerates the goldens from stats.py (dotfiles task/stats.py), frozen at 2026-12-13 12:00 UTC:
#   internal/stats/testdata/golden.sh <path to stats.py>
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
py=$1
T=1797163200
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp -R "$here/fixture/." "$tmp/"
grep -rl '@ROOT@' "$tmp" | while read -r f; do sed -i.bak "s|@ROOT@|$tmp|g" "$f" && rm "$f.bak"; done
python3 - "$tmp" "$T" <<'PY'
import os, sys
root, T = sys.argv[1], int(sys.argv[2])
for d, _, fs in os.walk(root):
    for f in fs:
        p = os.path.join(d, f)
        t = T - 10 * 86400 if f == "old.jsonl" else T - 3600
        os.utime(p, (t, t))
PY
for args in "--json" "" "--days 0.05"; do
  name=$(echo "stats${args// /}" | tr -d '-')
  HOME=/home/x TASK_ROOTS="$tmp/work:$tmp/personal" TASK_CLAUDE_DIRS="$tmp/claude" python3 -I - "$py" "$T" $args > "$here/$name.golden" <<'PY'
import sys, time, datetime, runpy
py, T = sys.argv[1], float(sys.argv[2])
time.time = lambda: T
class D(datetime.date):
    @classmethod
    def today(cls): return cls(2026, 12, 13)
datetime.date = D
sys.argv = ["stats.py"] + sys.argv[3:]
runpy.run_path(py, run_name="__main__")
PY
  sed -i.bak "s|$tmp|@ROOT@|g" "$here/$name.golden" && rm "$here/$name.golden.bak"
done
