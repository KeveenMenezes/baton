#!/usr/bin/env python3
"""Regenerates the golden files of internal/memory from dotfiles task/memory.py (the reference implementation).

    python3 internal/memory/testdata/gen.py ~/dotfiles/task/memory.py

For every note in in/ and every case, it runs memory.py on a temp copy (time fixed at 2026-12-12 15:04) and writes
golden/<note>.<case>.md (the note after), golden/<note>.<case>.log (LOG.md after, when there is one) and
golden/<note>.<case>.out (what memory.py printed).
"""
import contextlib, importlib.util, io, os, shutil, sys, tempfile, time

here = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("memory", sys.argv[1])
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
FIXED = time.struct_time((2026, 12, 12, 15, 4, 0, 5, 346, -1))
m.time = type("FixedTime", (), {"strftime": staticmethod(lambda fmt, *a: time.strftime(fmt, FIXED))})

BLOCK = "<!-- auto:start: generated -->\n- stage check\n- todo a1: x\n<!-- auto:end -->\n"
CASES = {  # name -> (memory.py argv after the file, LOG.md present before, stdin)
    "log": (["log", None, "new entry"], False, None),
    "log-haslog": (["log", None, "new entry\nsecond line\n"], True, None),
    "log-keep3": (["log", None, "kept", "--keep", "3"], False, None),
    "rotate2": (["rotate", None, "--keep", "2"], False, None),
    "rotate2-dry": (["rotate", None, "--keep", "2", "--dry-run"], False, None),
    "rotate0": (["rotate", None, "--keep", "0"], True, None),
    "next": (["next", None], False, BLOCK),
    "next-empty": (["next", None], False, ""),
    "lint": (["lint", None], False, None),
    "lint-brief": (["lint", None, "--brief"], False, None),
}
os.makedirs(os.path.join(here, "golden"), exist_ok=True)
notes = [os.path.join("in", f) for f in sorted(os.listdir(os.path.join(here, "in")))] + ["epic/EPIC.md"]
for note in notes:
    base = os.path.basename(note).removesuffix(".md")
    for case, (argv, has_log, stdin) in CASES.items():
        with tempfile.TemporaryDirectory() as d:
            name = "EPIC.md" if base == "EPIC" else "TASK.md"
            os.mkdir(os.path.join(d, "t"))
            p = os.path.join(d, "t", name)
            shutil.copy(os.path.join(here, note), p)
            if has_log:
                with open(os.path.join(d, "t", "LOG.md"), "w") as f:
                    f.write("# Log — t\n\nexisting\n")
            args = [p if a is None else a for a in argv]
            out = io.StringIO()
            old_stdin = sys.stdin
            sys.stdin = io.StringIO(stdin or "")
            with contextlib.redirect_stdout(out):
                rc = m.main(args)
            sys.stdin = old_stdin
            g = os.path.join(here, "golden", f"{base}.{case}")
            shutil.copy(p, g + ".md")
            lp = os.path.join(d, "t", "LOG.md")
            if os.path.exists(lp):
                shutil.copy(lp, g + ".log")
            with open(g + ".out", "w") as f:
                f.write(out.getvalue().replace(p, "NOTE") + "rc %d\n" % rc)
