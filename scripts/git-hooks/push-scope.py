#!/usr/bin/env python3
"""Decide how much of the Go suite a push must run (Mission m-8440db10).

Owner decision 2026-12-02: pre-push runs the tests that can be affected by the
pushed range, not the whole suite. The full suite still runs nightly and in the
background every few landings (scripts/git-hooks/background-suite.sh).

usage: push-scope.py --repo DIR --base SHA --head SHA --out PREFIX

DIR is a checkout (the pre-push export) of HEAD. Prints one line:

  full: <reason>        every test must run (any doubt lands here)
  scoped: <n> of <m> packages ...

and, when scoped, writes PREFIX.packages (import paths to test, reverse
dependencies included) and PREFIX.changed (the changed packages, for vet).
Exit 0 either way; a failure to decide prints "full: ..." (never a guess).

Scope is the changed packages plus every package that imports them, directly
or transitively, counting test-only importers (Imports, TestImports and
XTestImports). A changed file outside any Go package maps to the packages whose
tests mention its path or base name. Non-Go shells (menubar, ios, ...) map to
nothing. test/e2e builds the binary, so it joins whenever non-test Go under
cmd/commandem changed.

Full suite is required for: reserved files, the hooks and their embedded copy,
internal/policy, go.mod/go.sum, build and hook config, COMMANDEM_FULL_SUITE=1,
and an unknown base.
"""
import argparse
import os
import re
import subprocess
import sys

ZERO = re.compile(r"^0+$")

# Paths whose change means "run everything".
FULL_PATTERNS = [
    (r"^cmd/commandem/(agentq|runner|autopilot|orchestrate)\.go$", "reserved file"),
    (r"^internal/agents/", "reserved: internal/agents"),
    (r"^scripts/git-hooks/", "the hooks themselves"),
    (r"^internal/health/prepush_hook\.sh$", "the embedded pre-push copy"),
    (r"^internal/policy/", "internal/policy"),
    (r"^go\.(mod|sum)$", "go.mod/go.sum"),
    (r"^\.pre-commit-config\.yaml$", "hook configuration"),
    (r"^Makefile$", "Makefile"),
    (r"^scripts/(go_package_jobs\.py|nightly-suite\.sh)$", "test runner scripts"),
]

# Top-level directories of non-Go shells: their files cannot change a Go test.
INERT_TOP = {"menubar", "ios", "android", "web", "windows", "site", "brand", "assets"}


def run(args, cwd):
    return subprocess.run(args, cwd=cwd, capture_output=True, text=True)


def full(reason):
    print("full: " + reason)
    sys.exit(0)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--repo", required=True)
    ap.add_argument("--base", default="")
    ap.add_argument("--head", required=True)
    ap.add_argument("--out", required=True)
    a = ap.parse_args()
    repo = a.repo

    if os.environ.get("COMMANDEM_FULL_SUITE") == "1":
        full("COMMANDEM_FULL_SUITE=1")
    if not a.base or ZERO.match(a.base):
        full("unknown base (new branch or no remote ref)")
    if run(["git", "cat-file", "-e", a.base + "^{commit}"], repo).returncode != 0:
        full("unknown base (remote commit not present locally)")

    d = run(["git", "diff", "--name-only", "--no-renames", a.base, a.head], repo)
    if d.returncode != 0:
        full("could not diff the pushed range")
    changed = [p for p in d.stdout.split("\n") if p]

    for p in changed:
        for pat, why in FULL_PATTERNS:
            if re.search(pat, p):
                full("%s changed (%s)" % (why, p))

    fmt = "{{.ImportPath}}|{{.Dir}}|{{join .Imports \",\"}}|{{join .TestImports \",\"}}|{{join .XTestImports \",\"}}|{{join .TestGoFiles \",\"}}|{{join .XTestGoFiles \",\"}}"
    lp = run(["go", "list", "-e", "-f", fmt, "./..."], repo)
    if lp.returncode != 0:
        full("go list failed: " + lp.stderr.strip().split("\n")[-1][:120])
    mod = run(["go", "list", "-m"], repo).stdout.strip()
    if not mod:
        full("module path unknown")
    root = os.path.realpath(repo)

    pkgs = {}  # import path -> (reldir, deps set, testfiles)
    for line in lp.stdout.split("\n"):
        if not line:
            continue
        parts = line.split("|")
        if len(parts) != 7:
            full("unparseable go list output")
        ip, pdir, imps, timps, xtimps, tf, xtf = parts
        rel = os.path.relpath(os.path.realpath(pdir), root)
        deps = set(x for x in (imps + "," + timps + "," + xtimps).split(",") if x.startswith(mod + "/") or x == mod)
        files = [f for f in (tf + "," + xtf).split(",") if f]
        pkgs[ip] = (rel, deps, files)
    if not pkgs:
        full("no packages listed")

    by_dir = {}
    for ip, (rel, _, _) in pkgs.items():
        by_dir[rel] = ip

    def owner(path):
        """Nearest ancestor package dir (never the module root for non-.go)."""
        d = os.path.dirname(path)
        while True:
            if d in by_dir and (d != "." or path.endswith(".go")):
                return by_dir[d]
            if d in ("", "."):
                return None
            d = os.path.dirname(d)

    changed_pkgs = set()
    outside = []
    for p in changed:
        o = owner(p)
        if o:
            changed_pkgs.add(o)
        elif p.split("/")[0] not in INERT_TOP:
            outside.append(p)

    # A changed file outside any package: packages whose tests name it.
    if outside:
        needles = set()
        for p in outside:
            needles.add(p)
            needles.add(os.path.basename(p))
        for ip, (rel, _, files) in pkgs.items():
            hit = False
            for f in files:
                try:
                    text = open(os.path.join(root, rel, f), encoding="utf-8", errors="replace").read()
                except OSError:
                    continue
                if any(n in text for n in needles):
                    hit = True
                    break
            if hit:
                changed_pkgs.add(ip)

    # test/e2e drives the built binary: cmd/commandem source changes reach it.
    cmd_pkg = mod + "/cmd/commandem"
    e2e = mod + "/test/e2e"
    if e2e in pkgs and any(
        p.startswith("cmd/commandem/") and p.endswith(".go") and not p.endswith("_test.go") for p in changed
    ):
        changed_pkgs.add(e2e)

    rdeps = {}
    for ip, (_, deps, _) in pkgs.items():
        for dep in deps:
            rdeps.setdefault(dep, set()).add(ip)
    scope = set(changed_pkgs)
    queue = list(changed_pkgs)
    while queue:
        cur = queue.pop()
        for r in rdeps.get(cur, ()):
            if r not in scope:
                scope.add(r)
                queue.append(r)

    with open(a.out + ".packages", "w") as f:
        f.write("".join(p + "\n" for p in sorted(scope)))
    with open(a.out + ".changed", "w") as f:
        f.write("".join(p + "\n" for p in sorted(changed_pkgs)))
    print("scoped: %d of %d packages (%d changed, %d files in range)" % (len(scope), len(pkgs), len(changed_pkgs), len(changed)))


if __name__ == "__main__":
    main()
