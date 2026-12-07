#!/usr/bin/env python3
"""Copy a run folder into evidence, keeping proof and dropping build products.

Trigger: 2026-11-28, 87.8 GB of orchestration/evidence was regenerable build
and dependency folders copied whole into saved runs (Mission m-753cf88e).
Every evidence copy goes through this helper; a bare `cp -R` of a run folder
into evidence is not allowed (see lane-rules).

  evidence_copy.py SRC DST [--max-mb N]

Skipped: SourcePackages, .build, DerivedData, node_modules, Pods, .gradle,
dependency repository folders, and compiled .app / .xcarchive / .xctest bundles.
A single capture is capped (default 200 MB of copied bytes); files past the cap
are not copied. Every skip and the cap are listed in DST/CAPTURE-NOTE.txt so
the omission is visible, never silent.
"""
import argparse
import os
import shutil
import sys

EXCLUDED_NAMES = {
    "SourcePackages", ".build", "DerivedData", "node_modules", "Pods",
    ".gradle", "checkouts", "repositories", ".swiftpm",
}
EXCLUDED_SUFFIXES = (".app", ".xcarchive", ".dSYM", ".xctest")
DEFAULT_MAX_MB = 200
NOTE = "CAPTURE-NOTE.txt"


def excluded(name):
    return name in EXCLUDED_NAMES or name.endswith(EXCLUDED_SUFFIXES)


def copy_evidence(src, dst, max_bytes=DEFAULT_MAX_MB * 1024 * 1024):
    """Copy src into dst; return (copied_bytes, skipped_dirs, capped_files)."""
    skipped, capped, total = [], [], 0
    src = os.path.abspath(src)
    for root, dirs, files in os.walk(src, followlinks=False):
        keep = []
        for d in sorted(dirs):
            if excluded(d):
                skipped.append(os.path.relpath(os.path.join(root, d), src))
            else:
                keep.append(d)
        dirs[:] = keep
        rel = os.path.relpath(root, src)
        out = dst if rel == "." else os.path.join(dst, rel)
        os.makedirs(out, exist_ok=True)
        for f in sorted(files):
            p = os.path.join(root, f)
            if os.path.islink(p):
                continue  # a link can point outside the run
            size = os.path.getsize(p)
            if total + size > max_bytes:
                capped.append(os.path.relpath(p, src))
                continue
            shutil.copy2(p, os.path.join(out, f))
            total += size
    lines = []
    if skipped:
        lines.append("Excluded build and dependency folders (regenerable, not proof):")
        lines += ["  " + s for s in skipped]
    if capped:
        lines.append("Capture cap of %d MB reached; these files were NOT copied:" % (max_bytes // (1024 * 1024)))
        lines += ["  " + c for c in capped]
    if lines:
        with open(os.path.join(dst, NOTE), "w") as fh:
            fh.write("\n".join(lines) + "\n")
    return total, skipped, capped


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("src")
    ap.add_argument("dst")
    ap.add_argument("--max-mb", type=int, default=DEFAULT_MAX_MB)
    a = ap.parse_args(argv)
    if not os.path.isdir(a.src):
        print("evidence_copy: %s is not a directory" % a.src, file=sys.stderr)
        return 2
    total, skipped, capped = copy_evidence(a.src, a.dst, a.max_mb * 1024 * 1024)
    print("copied %d bytes; excluded %d folders; capped %d files%s" % (
        total, len(skipped), len(capped), "; see " + NOTE if skipped or capped else ""))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
