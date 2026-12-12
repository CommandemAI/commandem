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
internal/policy, go.mod/go.sum, Makefile, COMMANDEM_FULL_SUITE=1, an unknown
base, and a .pre-commit-config.yaml change whose hunks touch a hook that runs
Go or tests (or whose diff cannot be read). Other config edits scope normally
and add internal/health. PUSH_SCOPE_EXPLAIN=1 appends "why:" lines per package.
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


CONFIG = ".pre-commit-config.yaml"
# A config block that mentions any of these runs Go, tests or builds, or is the
# scoping/test-runner machinery itself. Matched over the block's non-comment text.
GO_HOOK_RE = re.compile(
    r"(\bgo\b|go-|golang|\.go\b|\bgo\.(mod|sum)\b|pre-push|push-scope|go_package_jobs|"
    r"nightly-suite|background-suite|tested-tree|test-runner|\bmake\b)"
)
SEGMENT_RE = re.compile(r"^\s*- (id|repo):")
HUNK_RE = re.compile(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@")


class Unparseable(Exception):
    pass


def config_go_hunk(repo, base, head):
    """None when no changed hunk of the hook config can affect Go tests or
    builds; otherwise a string saying why (any doubt is a reason: fail closed).

    The config is split into segments, each starting at a `- id:` or `- repo:`
    line. A changed non-comment line makes its segment (in the old file for a
    removed line, the new file for an added one) a candidate; a candidate that
    matches GO_HOOK_RE forces full. A changed non-comment line before the first
    segment (default_stages and the like) forces full."""
    def show(rev):
        r = run(["git", "show", rev + ":" + CONFIG], repo)
        if r.returncode != 0:
            raise Unparseable("config missing at %s" % rev[:12])
        return r.stdout.split("\n")

    old, new = show(base), show(head)
    d = run(["git", "diff", "-U0", "--no-renames", base, head, "--", CONFIG], repo)
    if d.returncode != 0 or "\0" in d.stdout:
        raise Unparseable("diff failed")
    if "Binary files" in d.stdout or "GIT binary patch" in d.stdout:
        raise Unparseable("binary diff")

    def segments(lines):
        starts = [i for i, ln in enumerate(lines) if SEGMENT_RE.match(ln)]
        return starts

    def block_of(lines, starts, idx):
        """Text of the non-comment lines of the segment holding line idx, or
        None when idx precedes the first segment."""
        prior = [s for s in starts if s <= idx]
        if not prior:
            return None
        a = prior[-1]
        later = [s for s in starts if s > idx]
        b = later[0] if later else len(lines)
        return "\n".join(ln for ln in lines[a:b] if not ln.strip().startswith("#"))

    s_old, s_new = segments(old), segments(new)
    hunks = 0
    for ln in d.stdout.split("\n"):
        m = HUNK_RE.match(ln)
        if not m:
            continue
        hunks += 1
        oa, ob = int(m.group(1)), int(m.group(2) if m.group(2) is not None else 1)
        na, nb = int(m.group(3)), int(m.group(4) if m.group(4) is not None else 1)
        for lines, starts, first, count in ((old, s_old, oa, ob), (new, s_new, na, nb)):
            # With -U0 a zero count means an insertion point: no line there.
            for idx in range(first - 1, first - 1 + count):
                if idx < 0 or idx >= len(lines):
                    raise Unparseable("hunk outside the file")
                text = lines[idx].strip()
                if not text or text.startswith("#"):
                    continue
                blk = block_of(lines, starts, idx)
                if blk is None:
                    return "a top-level setting changed (%s)" % text[:60]
                hit = GO_HOOK_RE.search(blk)
                if hit:
                    return "a hook that runs Go or tests changed (matched %r near %r)" % (hit.group(0), text[:60])
    if hunks == 0:
        raise Unparseable("no hunks in the config diff")
    return None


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

    # Hook config: full only when a changed hunk can affect Go tests or builds
    # (owner 2026-12-12: two landings forced 40 to 100 minute runs for edits to
    # non-Go hooks). Any parse doubt is full. Otherwise it scopes like a non-Go
    # file, plus the package that tests the embedded hook copy.
    config_changed = CONFIG in changed
    extra = {}  # import path suffix -> reason
    if config_changed:
        try:
            why = config_go_hunk(repo, a.base, a.head)
        except Unparseable as e:
            full("hook configuration changed and its diff could not be read (%s)" % e)
        if why:
            full("hook configuration changed (%s: %s)" % (CONFIG, why))
        extra["internal/health"] = "hook configuration changed, no Go hook touched: hook-related tests"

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
    reasons = {}
    for p in changed_pkgs:
        reasons[p] = "changed in the pushed range"
    for p in required:
        reasons.setdefault(p, "always-run (tests walk the repo root)" if p in always else "repo-wide lint (imports a changed package or changed)")
    if reserved:
        reasons.setdefault(e2e, "reserved file changed: e2e drives the built binary")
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
    for suffix, why in extra.items():
        pkg = mod + "/" + suffix
        if pkg in pkgs:
            scope.add(pkg)
            reasons.setdefault(pkg, why)
    while queue:
        cur = queue.pop()
        for r in rdeps.get(cur, ()):
            if r not in scope and r not in heavy:
                scope.add(r)
                reasons[r] = "imports %s (wide scope)" % cur.replace(mod + "/", "")
                queue.append(r)

    with open(a.out + ".packages", "w") as f:
        f.write("".join(p + "\n" for p in sorted(scope)))
    with open(a.out + ".checks", "w") as f:
        f.write("".join(c + "\n" for c in checks))
    with open(a.out + ".changed", "w") as f:
        f.write("".join(p + "\n" for p in sorted(changed_pkgs)))
    print("scoped: %d of %d packages (%d changed, %d files in range; checks: %s%s)" % (
        len(scope), len(pkgs), len(changed_pkgs), len(changed), ",".join(checks) or "none", "; reserved + e2e" if reserved else ""))
    if os.environ.get("PUSH_SCOPE_EXPLAIN") == "1":
        # After the first line, so callers that match "scoped:*" are unaffected.
        for p in sorted(scope):
            print("  why: %s: %s" % (p.replace(mod + "/", "", 1), reasons.get(p, "selected")))
        for c in checks:
            print("  why: check %s: non-package files changed" % c)


if __name__ == "__main__":
    main()
