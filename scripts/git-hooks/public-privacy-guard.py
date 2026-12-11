#!/usr/bin/env python3
"""Public-repo privacy guard (pre-commit --staged, pre-push --push <remote> <url>).

Active only for the public repo: `git config commandem.public-guard true`, or a remote URL
naming CommandemAI/commandem. Two checks on what is being committed or pushed:
  1. no path covered by a private-companion rule (scripts/sync-private-companion.py RULES);
  2. no added line matching a privacy pattern.
The patterns carry personal values, so they are never in this repo. They load from, in order:
<support dir>/privacy-patterns.json, $COMMANDEM_VAULT/commandem/tools/privacy-patterns.json and
$COMMANDEM_PRIVACY_PATTERNS. Every file that exists is merged; the environment can add one but
never replace the others. An unreadable file is a refusal. Format:
{"patterns": {"<name>": "<regex>"}, "allow": {"<name>": "<regex>"}}. An allow rule names a
public form (a domain, a repo name, a byline): matches of it are blanked from an added line
before the patterns run, so the bare name elsewhere on the same line still fails. A missing file fails closed in the primary
checkout and wherever the remote names the public repo; in a linked worktree flagged public only
by config it is skipped with a notice.
It never prints a matched value, only the pattern name, file and line number.
"""
import importlib.util, json, os, re, subprocess, sys
from pathlib import Path

PUBLIC_MARK = "CommandemAI/commandem"


def git(*a, inp=None):
    return subprocess.run(["git", *a], capture_output=True, input=inp)


def out(*a):
    return git(*a).stdout.decode(errors="replace").strip()


def load_rules():
    here = Path(__file__).resolve().parent.parent / "sync-private-companion.py"
    spec = importlib.util.spec_from_file_location("spc", here)
    m = importlib.util.module_from_spec(spec); spec.loader.exec_module(m)
    return m


def support_dir():
    d = os.environ.get("COMMANDEM_SUPPORT_DIR")
    return Path(d) if d else Path.home() / "Library/Application Support/Commandem"


def config_candidates():
    """Every place a patterns file may live. They are merged, so naming one more file through
    the environment can add patterns but never replace or switch off the others."""
    c = []
    if os.environ.get("COMMANDEM_PRIVACY_PATTERNS"):
        c.append(Path(os.environ["COMMANDEM_PRIVACY_PATTERNS"]))
    c.append(support_dir() / "privacy-patterns.json")
    if os.environ.get("COMMANDEM_VAULT"):
        c.append(Path(os.environ["COMMANDEM_VAULT"]) / "commandem/tools/privacy-patterns.json")
    return c


def load_patterns():
    """(patterns, allow) merged from every existing file, or None when none exists.
    Any file that exists but cannot be read or parsed is an explicit refusal."""
    pats, allow, found = {}, {}, False
    for p in config_candidates():
        if not p.exists():
            continue
        found = True
        try:
            d = json.loads(p.read_text())
            for k, v in d["patterns"].items():
                pats["%s [%s]" % (k, p.name) if k in pats else k] = re.compile(v.encode(), re.I)
            for k, v in d.get("allow", {}).items():
                allow["%s [%s]" % (k, p.name) if k in allow else k] = re.compile(v.encode(), re.I)
        except (OSError, ValueError, KeyError, TypeError, AttributeError, re.error) as e:
            raise SystemExit("public-privacy-guard: REFUSED: unreadable privacy patterns file %s (%s)" % (p, type(e).__name__))
    return (pats, allow) if found else None


def is_primary():
    return out("rev-parse", "--git-dir") == out("rev-parse", "--git-common-dir")


def names_public(url):
    return PUBLIC_MARK.lower() in url.lower()


def public_remote(url=""):
    """The pushed-to URL, or the origin (fetch or push URL), names the public repo."""
    return names_public(url) or names_public(out("remote", "get-url", "origin")) \
        or names_public(out("remote", "get-url", "--push", "origin"))


def active(url=""):
    return public_remote(url) or out("config", "--get", "commandem.public-guard") == "true"


def private_paths(paths):
    spc = load_rules()
    return [p for p in paths if spc.to_companion(p) is not None]


def added_lines(diff):
    """Yield (path, lineno, bytes) for each added line of a unified -U0 diff."""
    path, ln = None, 0
    for line in diff.split(b"\n"):
        if line.startswith(b"+++ "):
            path = line[6:].decode(errors="replace") if line.startswith(b"+++ b/") else None
        elif line.startswith(b"@@"):
            m = re.search(rb"\+(\d+)", line); ln = int(m.group(1)) if m else 0
        elif line.startswith(b"+") and path:
            yield path, ln, line[1:]; ln += 1


def check(paths, diff, pats, allow=None):
    bad = []
    for p in private_paths(paths):
        bad.append("private-only path: %s" % p)
    for path, ln, text in added_lines(diff):
        for arx in (allow or {}).values():
            text = arx.sub(lambda m: b" " * len(m.group(0)), text)
        for name, rx in pats.items():
            if rx.search(text):
                bad.append("privacy pattern '%s' at %s:%d" % (name, path, ln))
    return bad


def gate(paths, diff, url=""):
    loaded = load_patterns()
    pats, allow = loaded if loaded else (None, {})
    if pats is None:
        if is_primary() or public_remote(url):
            print("public-privacy-guard: REFUSED: no privacy patterns file found (%s); fail closed in the "
                  "primary checkout and wherever the remote is public" % ", ".join(str(c) for c in config_candidates()),
                  file=sys.stderr)
            return 1
        print("public-privacy-guard: pattern check skipped in a linked worktree (no patterns file); "
              "the primary checkout still checks at push", file=sys.stderr)
        pats = {}
    bad = check(paths, diff, pats, allow)
    for b in sorted(set(bad)):
        print("public-privacy-guard: " + b, file=sys.stderr)
    if bad:
        print("public-privacy-guard: REFUSED (%d finding(s)); values are not shown" % len(set(bad)), file=sys.stderr)
        return 1
    return 0


def main(argv):
    if not argv or argv[0] not in ("--staged", "--push"):
        print(__doc__, file=sys.stderr); return 2
    if argv[0] == "--staged":
        if not active():
            return 0
        names = git("diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z").stdout.decode().split("\0")
        diff = git("diff", "--cached", "-U0", "--no-color", "--no-ext-diff").stdout
        return gate([n for n in names if n], diff)
    url = argv[2] if len(argv) > 2 else ""
    if not active(url):
        return 0
    rc = 0
    for line in sys.stdin.read().splitlines():
        f = line.split()
        if len(f) < 4 or set(f[1]) == {"0"}:
            continue  # deletion
        local, remote = f[1], f[3]
        rng = [local] + (["^" + remote] if set(remote) != {"0"} else ["--not", "--remotes"])
        names = git("log", "--name-only", "--diff-filter=ACMR", "--format=", "-z", *rng).stdout.decode().split("\0")
        diff = git("log", "-p", "-U0", "--no-color", "--no-ext-diff", "--format=", *rng).stdout
        rc |= gate(sorted({n for n in names if n}), diff, url)
    return rc


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
