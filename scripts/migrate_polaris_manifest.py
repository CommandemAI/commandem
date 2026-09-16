#!/usr/bin/env python3
"""Migrate in-repo polaris.toml -> commandem.toml across the fleet.

The rename is the easy half. The half worth reading: most manifests are NOT
committed (measured 2026-09-16: 32 of 46 untracked, several gitignored),
which contradicts the documented doctrine that a project "adopts the format
by committing this file". This script renames; it deliberately does NOT
commit, unignore, or push anything -- that is a per-repo decision.

TRACKED manifests move with `git mv` so history follows the file. UNTRACKED
ones move with a plain rename. Dry-run by default.
"""
import json, os, subprocess, sys

def sh(*a, cwd=None):
    return subprocess.run(a, cwd=cwd, capture_output=True, text=True, timeout=60)

def projects():
    out = sh(os.path.expanduser("~/go/bin/commandem"), "projects", "--json").stdout
    return json.loads(out).get("projects", [])

def main(apply=False):
    moved = skipped = collision = 0
    rows = []
    for p in projects():
        wd = p.get("WorkingDir") or ""
        name = p.get("Name")
        old, new = os.path.join(wd, "polaris.toml"), os.path.join(wd, "commandem.toml")
        if not os.path.isdir(wd) or not os.path.exists(old):
            continue
        if os.path.exists(new):
            rows.append((name, "COLLISION: both exist, left alone")); collision += 1; continue
        is_git = os.path.isdir(os.path.join(wd, ".git")) or os.path.isfile(os.path.join(wd, ".git"))
        tracked = is_git and sh("git", "-C", wd, "ls-files", "--error-unmatch", "polaris.toml").returncode == 0
        how = "git mv (tracked, history follows)" if tracked else "mv (untracked/ignored, local only)"
        if apply:
            r = sh("git", "-C", wd, "mv", "polaris.toml", "commandem.toml") if tracked else None
            if tracked and r.returncode != 0:
                rows.append((name, f"FAILED: {r.stderr.strip()[:60]}")); skipped += 1; continue
            if not tracked:
                os.rename(old, new)
        rows.append((name, how)); moved += 1
    for n, h in sorted(rows):
        print(f"  {n:38s} {h}")
    print(f"\n{'APPLIED' if apply else 'DRY RUN'}: {moved} to migrate, {collision} collisions, {skipped} failed")
    if not apply:
        print("re-run with --apply to perform the rename")

if __name__ == "__main__":
    main("--apply" in sys.argv)
