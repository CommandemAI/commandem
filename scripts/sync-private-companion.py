#!/usr/bin/env python3
"""Copy private-only files between a public checkout and a private companion checkout.

Dry run by default; --apply writes. Stdlib only. Direction "collect" copies the
private-only files from the public checkout into the companion; "place" copies them
back to the same relative paths. Never deletes, never follows symlinks, never
touches a path outside the two roots, never writes a companion file whose path is
not covered by RULES into the public tree. Prints a manifest with SHA-256s.
"""
import argparse, hashlib, os, shutil, subprocess, sys, tempfile
from pathlib import Path

# (public prefix, companion prefix under <project>/). Prefixes may be literal path
# starts. Mirrors EXCLUDE_PREFIXES in export-public.py (a test keeps them equal).
RULES = [
    (".commandem/roadmap/", "roadmap/"),
    ("docs/architecture/DECISIONS.md", "decisions/DECISIONS.md"),
    ("docs/prepublic-sweep-", "decisions/prepublic-sweep-"),
    ("RENAME.md", "decisions/RENAME.md"),
    ("orchestration/", "orchestration/"),
    ("scripts/capstone/", "research-drafts/scripts/capstone/"),
    ("docs/data-vakra", "research-drafts/docs/data-vakra"),
    ("docs/data-ib-zerospend-part1.jsonl", "research-drafts/docs/data-ib-zerospend-part1.jsonl"),
    ("gallery/research-completion-integrity.html", "research-drafts/gallery/research-completion-integrity.html"),
    ("gallery/research-paper.json", "research-drafts/gallery/research-paper.json"),
    ("gallery/papers/", "research-drafts/gallery/papers/"),
    ("scripts/export-public.py", "tools/export-public.py"),
    ("scripts/test_export_public.py", "tools/test_export_public.py"),
]
# Export exclusions that are build debris, never companion content. A test checks these
# and RULES against every rule in export-public.py (prefix, exact name, binary extension).
DROPPED = [".build/"]
DROPPED_EXACT = ["commandem"]
DROPPED_EXT = (".dylib", ".a", ".o", ".so", ".exe")
# Rules that are literal name starts, not directories or single files.
PREFIX_ONLY = {"docs/data-vakra", "docs/prepublic-sweep-"}
SKIP_DIRS = {".git", ".pytest_cache", "__pycache__"}
SKIP_FILES = {".DS_Store"}
SKIP_SUFFIXES = (".pyc", ".pyo")


class Refuse(Exception):
    pass


def is_windows():
    return os.name == "nt"


def _match(rel, p):
    """Directory rules and literal-start rules match by prefix; single-file rules by exact name."""
    if p.endswith("/") or p in PREFIX_ONLY:
        return rel.startswith(p)
    return rel == p


def to_companion(rel):
    for p, c in RULES:
        if _match(rel, p):
            return c + rel[len(p):]
    return None


def to_public(rel):
    for p, c in RULES:
        if (rel.startswith(c) if (p.endswith("/") or p in PREFIX_ONLY) else rel == c):
            return p + rel[len(c):]
    return None


def parity_gaps(ep):
    """Export-tool exclusions this script neither maps nor deliberately drops."""
    gaps = []
    pubs = [p for p, _ in RULES]
    for ex in ep.EXCLUDE_PREFIXES:
        if ex not in pubs and ex not in DROPPED:
            gaps.append("prefix %s has no companion rule" % ex)
    for ex in ep.EXCLUDE_EXACT:
        if ex not in DROPPED_EXACT:
            gaps.append("exact name %s is not handled" % ex)
    for ex in ep.BINARY_EXT:
        if ex not in DROPPED_EXT:
            gaps.append("binary extension %s is not handled" % ex)
    return gaps


def exclude_line(prefix):
    """The .git/info/exclude line that keeps one rule's paths out of public commits."""
    return "/" + prefix + ("" if prefix.endswith("/") or prefix not in PREFIX_ONLY else "*")


def exclude_file(public):
    r = subprocess.run(["git", "-C", str(public), "rev-parse", "--git-path", "info/exclude"],
                       capture_output=True, text=True)
    if r.returncode:
        raise Refuse("the public root is not a git checkout; refusing to place private files where git cannot ignore them")
    p = Path(r.stdout.strip())
    return p if p.is_absolute() else Path(public) / p


def safe_join(root, rel):
    """root/rel with no traversal, no absolute path, no symlinked component."""
    root = Path(root).resolve()
    if not rel or "\0" in rel or rel.startswith("/") or ".." in Path(rel).parts:
        raise Refuse("unsafe path %r" % rel)
    cur = root
    for part in Path(rel).parts:
        cur = cur / part
        if cur.is_symlink():
            raise Refuse("symlink in path: %s" % cur)
    if os.path.commonpath([str(root), os.path.realpath(cur)]) != str(root):
        raise Refuse("path escapes root: %s" % rel)
    return root / rel


def sha256(p):
    h = hashlib.sha256()
    with open(p, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def walk(base):
    """Yield (relpath, kind) under base; kind is file, symlink. Symlinked dirs are reported, not entered."""
    for d, dirs, files in os.walk(base, followlinks=False):
        keep = []
        for n in dirs:
            full = Path(d) / n
            if full.is_symlink():
                yield str(full.relative_to(base)), "symlink"
            elif n not in SKIP_DIRS:
                keep.append(n)
        dirs[:] = keep
        for n in files:
            if n in SKIP_FILES or n.endswith(SKIP_SUFFIXES):
                continue
            full = Path(d) / n
            yield str(full.relative_to(base)), ("symlink" if full.is_symlink() else "file")


def plan(src_base, mapper, src_label):
    """List of (src_rel, dest_rel, kind) for the files the rules cover, plus unmapped/refused notes."""
    items, notes = [], []
    for rel, kind in sorted(walk(src_base)):
        dest = mapper(rel)
        if dest is None:
            if src_label == "companion":
                notes.append(("unmapped", rel))
            continue
        if kind == "symlink":
            notes.append(("refused-symlink", rel)); continue
        items.append((rel, dest))
    return items, notes


def write_atomic(src, dest, root=None, rel=None):
    """Copy src to dest via a temp file. When root/rel are given, re-validate the destination
    path immediately before the rename, so a directory swapped for a symlink mid-copy is refused."""
    dest.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=str(dest.parent), prefix=".sync-")
    try:
        sfd = os.open(src, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
        with os.fdopen(fd, "wb") as o, os.fdopen(sfd, "rb") as i:
            shutil.copyfileobj(i, o)
        os.chmod(tmp, os.stat(src).st_mode & 0o777)
        if root is not None:
            safe_join(root, rel)
            if os.path.realpath(tmp) != str(Path(os.path.realpath(dest.parent)) / os.path.basename(tmp)):
                raise Refuse("destination directory changed during the copy: %s" % rel)
        os.replace(tmp, dest)
    finally:
        if os.path.lexists(tmp):
            os.unlink(tmp)


def overlaps(a, b):
    """True when either root is the other or lives inside it, by identity (not by spelling)."""
    for x, y in ((a, b), (b, a)):
        cur = Path(x)
        while True:
            if cur.exists() and y.exists() and os.path.samefile(cur, y):
                return True
            if cur.parent == cur:
                break
            cur = cur.parent
    return False


def run(a):
    if is_windows():
        raise Refuse("Windows is not supported: symlink and path checks here are POSIX-only")
    pub, comp = Path(a.public).resolve(), Path(a.companion).resolve()
    if not pub.is_dir() or not comp.is_dir():
        raise Refuse("both --public and --companion must be existing directories")
    if overlaps(pub, comp):
        raise Refuse("the two roots must not overlap")
    proj = comp / a.project
    ex_path, ex_missing = None, []
    if a.direction == "place":
        ex_path = exclude_file(pub)
        have = set(ex_path.read_text().splitlines()) if ex_path.exists() else set()
        ex_missing = [exclude_line(p) for p, _ in RULES if exclude_line(p) not in have]
        print("exclude         %s: %d entr%s to add" % (ex_path, len(ex_missing), "y" if len(ex_missing) == 1 else "ies"))
    if a.direction == "collect":
        src_root, dst_root = pub, proj
        items, notes = plan(pub, to_companion, "public")
    else:
        src_root, dst_root = proj, pub
        items, notes = ([], []) if not proj.is_dir() else plan(proj, to_public, "companion")
    bad = 0
    for kind, rel in notes:
        print("%-15s %s" % (kind, rel), file=sys.stdout)
        if kind == "refused-symlink":
            bad += 1
    conflicts = 0
    todo, todo_rel = [], []
    for s, d in items:
        sp = safe_join(src_root, s)
        try:
            dp = safe_join(dst_root, d)
        except Refuse as e:
            print("refused         %s (%s)" % (d, e)); bad += 1; continue
        h = sha256(sp)
        if dp.exists() or dp.is_symlink():
            if dp.is_file() and not dp.is_symlink() and sha256(dp) == h:
                print("same            %s  %s" % (h, d)); continue
            if not a.overwrite:
                print("conflict        %s  %s" % (h, d)); conflicts += 1; continue
            print("overwrite       %s  %s" % (h, d))
        else:
            print("new             %s  %s" % (h, d))
        todo.append((sp, dp)); todo_rel.append((s, d))
    print("%s: %d to write, %d conflict(s), %d refused" % (
        "apply" if a.apply else "dry run (use --apply to write)", len(todo), conflicts, bad))
    failed = 0
    if a.apply:
        if ex_missing:
            ex_path.parent.mkdir(parents=True, exist_ok=True)
            with open(ex_path, "a") as f:
                f.write("\n".join(["# private companion paths (sync-private-companion.py)"] + ex_missing) + "\n")
        written = 0
        for (sp, dp), (_s, d) in zip(todo, todo_rel):
            try:
                write_atomic(sp, dp, dst_root, d); written += 1
            except (OSError, Refuse) as e:
                failed += 1; print("failed          %s (%s)" % (d, e))
        print("apply: %d written, %d failed" % (written, failed))
    return 1 if (bad or conflicts or failed) else 0


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--public", required=True, help="public checkout root")
    ap.add_argument("--companion", required=True, help="private companion checkout root")
    ap.add_argument("--project", default="commandem", help="project directory inside the companion")
    ap.add_argument("--direction", choices=["collect", "place"], default="collect",
                    help="collect: public -> companion; place: companion -> public")
    ap.add_argument("--apply", action="store_true", help="write files (default is a dry run)")
    ap.add_argument("--overwrite", action="store_true", help="replace a destination file whose content differs")
    a = ap.parse_args(argv)
    try:
        return run(a)
    except Refuse as e:
        print("sync-private-companion: REFUSED: %s" % e, file=sys.stderr); return 2


if __name__ == "__main__":
    sys.exit(main())
