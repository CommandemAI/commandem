#!/bin/sh
# Roadmap guard: the STAGED commandem.toml must parse as TOML, every Mission must
# name a defined Campaign, neither the Campaign nor the Mission count may
# SHRINK relative to HEAD, and no Campaign or Mission id present at HEAD may be DROPPED
# (checked independently of count -- a same-count id swap is still a silent
# identity loss) unless the change is a named act (COMMANDEM_ALLOW_ROADMAP_SHRINK=1).
# Trigger (owner, 2026-09-17): "multiple milestones disappeared... it's happened
# more than once" -- that time it was a view cap, not data, but nothing here
# would have caught real loss either; the manifest is rewritten by several
# agents and the roadmap verb, so a silent drop must be impossible to land.
# The id-loss check closes mission 542's 2026-09-23 hazard class: a stale
# binary rewriting the roadmap can silently drop every mission's id via an
# unknown-TOML-key rewrite (see internal/registry.WriteRoadmap's unknown-key
# round-trip fix for the writer-side half of the same fix).
set -eu
# tomllib needs Python 3.11+; macOS system python3 is 3.9. Pick the first
# interpreter that has it. COMMANDEM_GUARD_PYTHONS overrides the list (tests).
PY=""
FIRST=""
for c in ${COMMANDEM_GUARD_PYTHONS:-python3.13 python3.12 python3.11 /opt/homebrew/bin/python3 /usr/local/bin/python3 python3}; do
  command -v "$c" >/dev/null 2>&1 || continue
  if [ -z "$FIRST" ]; then FIRST=$c; fi
  if "$c" -c "import tomllib" >/dev/null 2>&1; then
    PY=$c
    break
  fi
done
# None has tomllib: still run the staged-path check with any python3; the
# script degrades with a message if a roadmap file is actually staged.
if [ -z "$PY" ]; then PY=${FIRST:-python3}; fi
"$PY" - "$@" <<'PYTHON'
import os, re, subprocess, sys

root = ".commandem/roadmap/"

def git(*args):
    return subprocess.run(("git", *args), check=True, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE).stdout

def relevant(path):
    return path == "commandem.toml" or path.startswith(root)

paths = git("diff", "--cached", "--name-only", "-z").decode().split("\0")
if not any(relevant(p) for p in paths + sys.argv[1:]):
    sys.exit(0)
try:
    import tomllib
except ImportError:
    print("roadmap guard: SKIPPED, a roadmap file is staged but no python3 with tomllib (3.11+) was found; "
          "install one (brew install python@3.13) to re-enable this check", file=sys.stderr)
    sys.exit(0)
if git("ls-files", "-u", "--", "commandem.toml", root):
    sys.exit("roadmap guard: unresolved roadmap index entries")

def read_blob(ref):
    batch.stdin.write(ref.encode() + b"\n")
    batch.stdin.flush()
    header = batch.stdout.readline().rstrip(b"\n")
    if header.endswith(b" missing"):
        return None
    parts = header.split()
    if len(parts) != 3 or parts[1] != b"blob":
        raise ValueError(f"cannot read Git blob {ref}")
    size = int(parts[2])
    raw = batch.stdout.read(size)
    if len(raw) != size or batch.stdout.read(1) != b"\n":
        raise ValueError(f"incomplete Git blob {ref}")
    return raw

def store_dir():
    """The active roadmap store for this repository (Mission m-a402af0f), or None.

    `commandem roadmap store-path` names it (the owner's roadmap_store pref, or
    COMMANDEM_ROADMAP_STORE outside an agent run or plugin; its .store-id stamp
    must name this repository). The binary is a pinned install location, never
    whatever PATH finds first. No store means only the in-tree files count."""
    for cand in (os.path.expanduser("~/go/bin/commandem"), "/opt/homebrew/bin/commandem", "/usr/local/bin/commandem"):
        if os.access(cand, os.X_OK):
            try:
                out = subprocess.run((cand, "roadmap", "store-path"), stdout=subprocess.PIPE,
                                     stderr=subprocess.DEVNULL, timeout=20).stdout.decode().strip()
            except (OSError, subprocess.SubprocessError):
                return None
            if out and os.path.isfile(os.path.join(out, "roadmap.toml")) and not os.path.islink(os.path.join(out, "roadmap.toml")):
                return out
            return None
    return None

def load_store(directory):
    """Campaigns and Missions from the store, held to the in-tree row rules."""
    campaigns, missions = [], []
    for kind, prefix, sink in (("missions", "m-", missions), ("campaigns", "c-", campaigns)):
        folder = os.path.join(directory, kind)
        if not os.path.isdir(folder):
            continue
        for name in sorted(os.listdir(folder)):
            full = os.path.join(folder, name)
            match = re.fullmatch(r"([mc]-[0-9a-f]{8})\.toml", name)
            if not match or not os.path.isfile(full) or os.path.islink(full):
                continue
            with open(full, "rb") as handle:
                row = tomllib.loads(handle.read().decode())
            identity = match.group(1)
            if row.get("id") != identity or not identity.startswith(prefix) or row.get("schema") != 1 or type(row.get("order")) is not int:
                raise ValueError(f"invalid identity, schema, or order in store file {full}")
            sink.append(row)
    return campaigns, missions

def canonical_or_legacy(value, canonical, legacy):
    return value.get(canonical, []) or value.get(legacy, []) or []

def load(revision):
    colon = revision + ":"
    raw = read_blob(colon + "commandem.toml")
    if raw is None:
        return None
    doc = tomllib.loads(raw.decode())
    campaigns = canonical_or_legacy(doc, "campaign", "milestone")
    missions = canonical_or_legacy(doc, "mission", "phase")
    marker = read_blob(colon + root + "roadmap.toml")
    if marker is None:
        if doc.get("manifest_schema") == 2 and revision == "":
            # The staged roadmap may live in the store, not in the tree.
            directory = store_dir()
            if directory:
                return load_store(directory)
        if doc.get("manifest_schema") == 2:
            raise ValueError("manifest_schema = 2 requires the split roadmap marker")
        return campaigns, missions
    if any(key in doc for key in ("mission", "campaign", "phase", "milestone")):
        raise ValueError("inline roadmap tables are not allowed with a split roadmap")
    if doc.get("manifest_schema") != 2 or tomllib.loads(marker.decode()) != {"schema": 1, "layout": "split-v1"}:
        raise ValueError("invalid split roadmap marker or manifest schema")
    names = (git("ls-tree", "-r", "--name-only", "-z", revision, "--", root) if revision
             else git("ls-files", "-z", "--", root))
    for path in names.decode().split("\0"):
        match = re.fullmatch(re.escape(root) + r"(missions|campaigns)/([mc]-[0-9a-f]{8})\.toml", path)
        if not match:
            if path.endswith(".toml") and path.startswith((root + "missions/", root + "campaigns/")):
                raise ValueError(f"invalid split roadmap path: {path}")
            continue
        kind, identity = match.groups()
        raw = read_blob(colon + path)
        if raw is None:
            raise ValueError(f"cannot read {path}")
        row = tomllib.loads(raw.decode())
        expected_prefix = "m-" if kind == "missions" else "c-"
        if row.get("id") != identity or not identity.startswith(expected_prefix) or row.get("schema") != 1 or type(row.get("order")) is not int:
            raise ValueError(f"invalid identity, schema, or order in {path}")
        (missions if kind == "missions" else campaigns).append(row)
    return campaigns, missions

# Keep one Git process for both views; request each blob only as needed.
with subprocess.Popen(("git", "cat-file", "--batch"), stdin=subprocess.PIPE,
                      stdout=subprocess.PIPE) as batch:
    try:
        current = load("")
    except (ValueError, UnicodeError) as err:
        sys.exit(f"roadmap guard: commandem.toml or staged roadmap is not valid TOML or layout: {err}")
    if current is None:
        sys.exit(0)
    ms, ph = current
    titles = {m.get("title") for m in ms}
    dangling = sorted({(p.get("campaign") or p.get("milestone")) for p in ph
                       if (p.get("campaign") or p.get("milestone"))
                       and (p.get("campaign") or p.get("milestone")) not in titles})
    if dangling:
        sys.exit("roadmap guard: Missions reference Campaigns that do not exist: " + ", ".join(dangling))
    try:
        prev = load("HEAD")
    except (ValueError, UnicodeError) as err:
        if read_blob("HEAD:" + root + "roadmap.toml") is not None:
            sys.exit(f"roadmap guard: cannot verify the prior split roadmap: {err}")
        prev = None
    if prev is not None:
        prev_ms, prev_ph = prev
        pm, pp = len(prev_ms), len(prev_ph)
        if (len(ms) < pm or len(ph) < pp) and os.environ.get("COMMANDEM_ALLOW_ROADMAP_SHRINK") != "1":
            lost = sorted({m.get("title") for m in prev_ms} - titles)
            sys.exit(f"roadmap guard: the roadmap would SHRINK (Campaigns {pm}->{len(ms)}, Missions {pp}->{len(ph)})"
                     + (f"; missing Campaigns: {lost}" if lost else "")
                     + ". If this removal is deliberate, re-run with COMMANDEM_ALLOW_ROADMAP_SHRINK=1.")

        def id_set(items):
            return {p.get("id") for p in items if p.get("id")}

        for kind, prior_items, current_items in (("Campaign", prev_ms, ms), ("Mission", prev_ph, ph)):
            lost_ids = sorted(id_set(prior_items) - id_set(current_items))
            if lost_ids and os.environ.get("COMMANDEM_ALLOW_ROADMAP_SHRINK") != "1":
                sys.exit(f"roadmap guard: the roadmap would DROP {kind} id(s) present at HEAD: " + ", ".join(lost_ids)
                         + f". Checked independently of {kind} count (a same-count id swap/loss is still a silent"
                         + " identity loss). If deliberate, re-run with COMMANDEM_ALLOW_ROADMAP_SHRINK=1.")
    print(f"roadmap guard: ok ({len(ms)} Campaigns, {len(ph)} Missions, no dangling refs, no dropped ids)")
PYTHON
