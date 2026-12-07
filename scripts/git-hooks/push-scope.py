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
XTestImports), EXCEPT cmd/commandem and test/e2e (owner decision 2026-12-02):
those two are the slowest packages and import nearly everything, so they are
in scope only when a file inside them changed (a change inside cmd/commandem
runs both, since test/e2e drives the built binary). Reserved changes include
all reverse dependencies and always run test/e2e. They run in the background
suite every few landings and nightly. Accepted risk: a change in an internal
package can break a cmd/commandem or e2e test that the push does not run.

A changed file outside any Go package selects NO Go test package (no "tests
that name the file" mapping: it pulled hub packages in for docs-only pushes).
Instead PREFIX.checks lists fast checks to run: docs-freshness (any change
under docs/ or gallery/) and cli-contract (verb index, reference pages, help
goldens: the goldens, verb-doc, flag-placeholder and site-pin tests).
Non-Go shells (menubar, ios, ...) select no package through the import graph,
but ALWAYS_RUN packages (tests that walk the repo root) run on every scoped push.
A Go-only diff drops internal/rules and internal/privacygate unless that
package changed or it directly imports a changed package.

Full suite is required for: the hooks and their embedded copy,
internal/policy, go.mod/go.sum, build and hook config, COMMANDEM_FULL_SUITE=1,
and an unknown base.
"""
import argparse
import os
import re
import subprocess
import sys

ZERO = re.compile(r"^0+$")

RESERVED = re.compile(
    r"^(internal/agents/|cmd/commandem/(agentq|runner|autopilot|orchestrate)(?:_[^/]*)?\.go$)"
)

# Paths whose change means "run everything".
FULL_PATTERNS = [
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


# Packages whose tests walk or read the repo root (menubar/, ios/, web/, docs/,
# generated clients), so a diff in a non-Go shell can break them while the import
# graph shows no link. They run on every scoped push (Mission m-e0a9666c). List
# verified by grep for WalkDir/Abs("../..")/repo-root reads in their tests.
ALWAYS_RUN = ("spellguard", "contract", "privacygate", "rules", "agentcapabilities",
              "experiment", "buildslot", "designtokens", "agents", "pushrelay", "providerparity")


def always_run_names():
    """The always-run list. COMMANDEM_PUSH_SCOPE_ALWAYS (comma list; empty = none)
    overrides it so fixture repos that lack the real packages can be tested."""
    override = os.environ.get("COMMANDEM_PUSH_SCOPE_ALWAYS")
    if override is None:
        return ALWAYS_RUN
    return tuple(n for n in override.split(",") if n)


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
    reserved = any(RESERVED.match(path) for path in changed)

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
        elif RESERVED.match(p):
            full("reserved package not found (%s)" % p)
        elif p.split("/")[0] not in INERT_TOP:
            outside.append(p)

    # Files outside any package select no Go test package. Docs and gallery
    # changes get the fast docs checks instead (run by go-test-capped.sh).
    checks = []
    if any(p.startswith(("docs/", "gallery/")) for p in outside):
        checks.append("docs-freshness")
    if any(p in ("docs/verb-index.md",) or p.startswith("gallery/reference") for p in outside) or any(
        p.startswith("cmd/commandem/testdata/golden/") for p in changed
    ):
        checks.append("cli-contract")

    # cmd/commandem and test/e2e run together, and only when a file inside
    # either changed (e2e drives the binary built from cmd/commandem).
    cmd_pkg = mod + "/cmd/commandem"
    e2e = mod + "/test/e2e"
    heavy = set() if reserved else {cmd_pkg, e2e}
    if reserved and e2e not in pkgs:
        full("reserved scope could not find the e2e package")
    if cmd_pkg in changed_pkgs and e2e in pkgs and os.environ.get("COMMANDEM_PUSH_WIDE") == "1":
        changed_pkgs.add(e2e)

    rdeps = {}
    for ip, (_, deps, _) in pkgs.items():
        for dep in deps:
            rdeps.setdefault(dep, set()).add(ip)
    scope = set(changed_pkgs)
    if reserved:
        # A reserved file (internal/agents, the runners) always pulls in the
        # e2e package, also under the narrow default (audit 2026-12-06).
        scope.add(e2e)
    always = {mod + "/internal/" + n for n in always_run_names()}
    missing = sorted(p for p in always if p not in pkgs)
    if missing:
        # A renamed or deleted package must not shrink the list silently.
        full("always-run package missing (%s); update ALWAYS_RUN in push-scope.py" % ", ".join(m.split("/internal/")[-1] for m in missing))
    # Repo-wide Go lints scan every package. On a Go-only diff they run only
    # when that lint package changed or it directly imports a changed package.
    # A menubar, docs, or other non-package diff still runs the full scanner
    # list (Mission m-e0a9666c). The general importer closure stays off.
    required = set(always)
    go_only = bool(changed_pkgs) and not outside
    if go_only:
        changed_set = set(changed_pkgs)
        for name in ("rules", "privacygate"):
            pkg = mod + "/internal/" + name
            if pkg not in required:
                continue
            required.discard(pkg)
            if pkg in changed_set or (pkg in pkgs and pkgs[pkg][1] & changed_set):
                required.add(pkg)
    scope |= required
    if os.environ.get("COMMANDEM_PUSH_WIDE") != "1":
        # NARROW SCOPE (owner decision 2026-12-06): a push tests only the
        # changed packages plus the always-run set. No importer closure, no
        # reserved-package e2e: that made every push nearly the whole suite
        # (225 to 231 of 340 packages, about 30 min). The nightly full suite
        # is the backstop, and the fresh-green check still requires a recent
        # full pass. COMMANDEM_PUSH_WIDE=1 restores the importer closure.
        scope = set(changed_pkgs) | required | ({e2e} if reserved else set())
        queue = []
    else:
        queue = list(changed_pkgs)
    while queue:
        cur = queue.pop()
        for r in rdeps.get(cur, ()):
            if r not in scope and r not in heavy:
                scope.add(r)
                queue.append(r)

    with open(a.out + ".packages", "w") as f:
        f.write("".join(p + "\n" for p in sorted(scope)))
    with open(a.out + ".checks", "w") as f:
        f.write("".join(c + "\n" for c in checks))
    with open(a.out + ".changed", "w") as f:
        f.write("".join(p + "\n" for p in sorted(changed_pkgs)))
    print("scoped: %d of %d packages (%d changed, %d files in range; checks: %s%s)" % (
        len(scope), len(pkgs), len(changed_pkgs), len(changed), ",".join(checks) or "none", "; reserved + e2e" if reserved else ""))


if __name__ == "__main__":
    main()
