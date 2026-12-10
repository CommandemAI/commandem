#!/usr/bin/env python3
"""Validate one immutable export before private fresh-history staging.

No publication or installation. Identity rules remain external; diagnostics
never include matching text. With --allow, the secret-pattern gate scans every
exported file, test files included; only credential-shaped strings listed by
path and SHA-256 fingerprint (`secret-fp` lines in the allow-list) pass. The
legacy whole-archive mode keeps its path-based fixture exemptions.

This script NEVER changes repository visibility and NEVER touches `origin`;
its only effect is an optional `--stage` export to a new, external, private
directory. `--i-know-this-publishes-full-history` is a deliberate, permanent
tripwire (see PUBLISH_REFUSAL_BANNER below): it exists only so that anyone
-- human or agent -- who assumes this script has a direct-publish mode gets
an unmissable refusal naming the correct procedure, instead of either a
generic unknown-flag error or, worse, a future change quietly wiring real
publish behavior behind it. The only supported path to a public repository
is: `--stage` to an external directory, the owner's own inspection of that
staged export, then the owner's own `gh repo create` / `gh repo edit
--visibility public` run FROM the staged directory -- never from this
checkout, which still carries full git history.
"""
import argparse
from collections import Counter
import fnmatch
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent.parent
MAX_ARCHIVE_BYTES = 512 * 1024 * 1024
MAX_FILES = 20000
SECRET_PATTERN = re.compile(
    rb"AIza[0-9A-Za-z_-]{35}|sk-(ant|proj|live)-?[A-Za-z0-9_-]{16,}|"
    rb"ghp_[A-Za-z0-9]{36}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|"
    rb"-----BEGIN [A-Z ]*PRIVATE KEY")
# Content patterns for identifiers that must never ship, whoever they belong to.
# Fixtures use the documented placeholder values. Matches report only a count.
IDENTIFIER_PATTERNS = (
    ("apple_team_id", re.compile(rb"DEVELOPMENT_TEAM\s*=\s*\"?(?!A1B2C3D4E5\b)[A-Z0-9]{10}\b")),
    ("aws_account_id", re.compile(
        rb"arn:aws[a-z-]*:[a-z0-9-]*:[a-z0-9-]*:(?!123456789012\b|000000000000\b)[0-9]{12}\b|"
        rb"(?<![0-9])(?!123456789012\b|000000000000\b)[0-9]{12}\.dkr\.ecr\.|"
        rb"(?i:aws[_ -]?account[_ -]?id)\"?\s*[:=]\s*\"?(?!123456789012\b|000000000000\b)[0-9]{12}\b")),
)
# The generated directive block is the owner's private fleet policy. It never
# ships: the public guides keep only the product's own rules above it.
MANAGED_GUIDES = ("CLAUDE.md", "AGENTS.md", "GEMINI.md")
MANAGED_START = b"<!-- commandem:managed:start -->"
MANAGED_END = b"<!-- commandem:managed:end -->"
# Image and document metadata fields that carry an author or owner name.
METADATA_FIELDS = ("Author", "Creator", "Artist", "Copyright", "Producer", "Owner",
                   "Writer", "By-line", "Rights", "LastModifiedBy", "Manager", "Company")
METADATA_SUFFIXES = (".pdf", ".png", ".jpg", ".jpeg", ".gif", ".tif", ".tiff", ".webp", ".heic", ".svg")
PUBLISH_REFUSAL_BANNER = """
REFUSED: this script can never publish or change repository visibility, and
--i-know-this-publishes-full-history will never make it do so.

If you are trying to make this repository public:
  1. Run with --stage <external-directory> to produce a validated,
     fresh-history export (one commit, no remote, no tag).
  2. Inspect the staged directory yourself.
  3. Only after the owner's own explicit approval, run
     `gh repo create` / `gh repo edit --visibility public` yourself,
     FROM the staged directory -- never from this checkout, which still
     carries this repository's full git history.

There is no flag, here or anywhere in this repo, that performs step 3 for
you. That is intentional: a visibility change is the owner's own command,
never something a script runs on their behalf.
""".strip()


class Refusal(Exception):
    """Only fixed, content-free codes may cross the diagnostic boundary."""


class SafeArgumentParser(argparse.ArgumentParser):
    def error(self, message):
        print(json.dumps({"passed": False, "reason": "invalid_arguments",
                          "publication_performed": False}))
        self.exit(2)


PUBLIC_EXPORT_MARKER = "release/public-export.marker"


def git(root, *args, stdout=subprocess.PIPE, input=None):
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update({"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
                "GIT_TERMINAL_PROMPT": "0", "GIT_NO_REPLACE_OBJECTS": "1"})
    try:
        # Only the stage commit can run a hook; every other call is read-only
        # plumbing, so it must not pass core.hooksPath (the agent hook guard
        # refuses that flag, which made the gate unrunnable in an agent run).
        hooks_off = ["-c", "core.hooksPath=" + os.devnull] if args[:1] == ("commit",) else []
        result = subprocess.run(["git", *hooks_off,
                                 "-c", "core.fsmonitor=false",
                                 "-C", str(root), *args], env=env,
                                stdout=stdout, stderr=subprocess.PIPE, input=input,
                                timeout=60, check=True)
    except (OSError, subprocess.SubprocessError):
        raise Refusal("git_operation_failed") from None
    return result.stdout


def identity_rules(path):
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        raise Refusal("identity_rules_unreadable") from None
    rules = []
    for line in text.splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        if "==>" not in line:
            raise Refusal("identity_rules_malformed")
        pattern, _ = line.split("==>", 1)
        if not pattern.strip() or "\x00" in pattern:
            raise Refusal("identity_rules_malformed")
        rules.append(pattern)
    if not rules:
        raise Refusal("identity_rules_empty")
    return rules


def strip_managed_block(entries):
    """Remove the managed directive block (markers included) from the root guides."""
    out = []
    for name, body, executable in entries:
        if name in MANAGED_GUIDES and (MANAGED_START in body or MANAGED_END in body):
            start = body.find(MANAGED_START)
            end = body.find(MANAGED_END)
            if start < 0 or end < start or body.count(MANAGED_START) != 1 or body.count(MANAGED_END) != 1:
                raise Refusal("managed_block_unbalanced")
            tail = body[end + len(MANAGED_END):].lstrip(b"\n")
            head = body[:start].rstrip(b"\n")
            body = head + (b"\n" + (b"\n" + tail if tail else b"") if head else tail)
        out.append((name, body, executable))
    return out


def metadata_findings(root, names, rules, exempt=frozenset()):
    """Count staged images and PDFs whose author-type metadata holds an identity literal.

    Fails closed (returns None) when exiftool is unavailable. Content-free."""
    tool = shutil.which("exiftool")
    if tool is None:
        return None
    files = [n for n in names if n.lower().endswith(METADATA_SUFFIXES) and n not in exempt]
    folded = [r.casefold() for r in rules]
    bad = 0
    for i in range(0, len(files), 100):
        chunk = files[i:i + 100]
        try:
            done = subprocess.run([tool, "-j", "-G0", "-a", "-u", *chunk], cwd=root,
                                  capture_output=True, timeout=300)
            records = json.loads(done.stdout or b"[]")
        except (OSError, subprocess.SubprocessError, ValueError):
            return None
        for record in records:
            hit = False
            for key, value in record.items():
                if key.split(":")[-1] in METADATA_FIELDS and isinstance(value, (str, list)):
                    text = " ".join(map(str, value if isinstance(value, list) else [value])).casefold()
                    hit = hit or any(r in text for r in folded)
            bad += hit
    return bad


# ---- Curated public tree (Mission 1035) -------------------------------------
# Opt-in via --allow. Without it the legacy whole-archive behavior is unchanged.
ABS_PATH = re.compile(rb"/Users/([A-Za-z0-9][A-Za-z0-9._-]*)")
MD_LINK = re.compile(rb"\]\(([^)\s#]+)(?:#[^)]*)?\)")
def secret_fingerprint(match):
    """Content-free identity of one credential-shaped string (never printed)."""
    return hashlib.sha256(match).hexdigest()[:16]


def glob_regex(pattern):
    out, i = "", 0
    while i < len(pattern):
        if pattern.startswith("**", i):
            out += ".*"
            i += 2
        elif pattern[i] == "*":
            out += "[^/]*"
            i += 1
        else:
            out += re.escape(pattern[i])
            i += 1
    return re.compile(out + r"\Z")


def load_allow(path):
    """Return (rules, placeholders, fixtures); rules are (verb, pattern, regex, reason).

    `identity-ok <exact path>` exempts one file's identity match (an
    owner-authorized byline); globs are refused.
    `secret-fp <path>:<fingerprint>` allows one synthetic credential-shaped string
    (first 16 hex of its SHA-256) in one file; every other match in that file, and
    any match elsewhere, is a finding. Identity and path gates still cover it."""
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        raise Refusal("allow_list_unreadable") from None
    rules, placeholders, fixtures = [], set(), set()
    for line in text.splitlines():
        body, _, reason = line.partition("#")
        parts = body.split()
        if not parts:
            continue
        if len(parts) != 2 or parts[0] not in {"allow", "deny", "placeholder", "secret-fp", "identity-ok", "gitleaks-ok"}:
            raise Refusal("allow_list_malformed")
        if parts[0] == "gitleaks-ok":
            # One exact file whose gitleaks hits were triaged as synthetic
            # fixtures or hashes (reason required on the line). No globs.
            if any(c in parts[1] for c in "*?[]") or not reason.strip():
                raise Refusal("allow_list_malformed")
            fixtures.add("gitleaks-ok " + parts[1])
            continue
        if parts[0] == "identity-ok":
            # One exact path whose identity match is an owner-authorized byline.
            # No globs: an exemption must name each file.
            if any(c in parts[1] for c in "*?[]"):
                raise Refusal("allow_list_malformed")
            fixtures.add("identity-ok " + parts[1])
            continue
        if parts[0] == "secret-fp":
            if not re.fullmatch(r"[^:\s]+:[0-9a-f]{16}", parts[1]):
                raise Refusal("allow_list_malformed")
            fixtures.add(parts[1])
            continue
        if parts[0] == "placeholder":
            placeholders.add(parts[1].encode())
        else:
            rules.append((parts[0], parts[1], glob_regex(parts[1]), reason.strip()))
    if not any(r[0] == "allow" for r in rules):
        raise Refusal("allow_list_empty")
    return rules, placeholders, fixtures


def allowed(name, rules):
    for verb, _, regex, _ in rules:
        if regex.match(name):
            return verb == "allow"
    return False


def outside_allow(tracked, rules):
    """Tracked paths of a staged tree that the allow-list would not export."""
    return [n for n in tracked if not allowed(n, rules)]


UNSHIPPED_DOC_REF = re.compile(
    rb"(?<![\w./-])(docs/[\w./-]*[\w-]\.(?:md|toml|jsonl|json|csv)(?![\w])|STALE\.md|ROADMAP\.md|RENAME\.md)")
ENTRY_DOCS = {"CLAUDE.md", "AGENTS.md", "GEMINI.md"}


def unshipped_doc_refs(entries):
    """Doc paths cited in exported markdown that the export does not ship.
    Returns (hard, total): hard counts the entry docs (a reader's first stop)
    plus any STALE.md mention anywhere; total counts every dangling citation."""
    present = {name for name, _, _ in entries}
    hard = total = 0
    for name, body, _ in entries:
        if not name.endswith(".md") or not (name.count("/") == 0 or name.startswith("docs/")):
            continue
        for m in UNSHIPPED_DOC_REF.finditer(body):
            path = m.group(1).decode("utf-8", errors="replace")
            if path in present:
                continue
            total += 1
            if name in ENTRY_DOCS or path == "STALE.md":
                hard += 1
    return hard, total


def tree_findings(entries, placeholders):
    """Checks that only make sense on a curated tree: personal paths, dead links."""
    findings = Counter()
    present = {name for name, _, _ in entries}
    hard, _ = unshipped_doc_refs(entries)
    if hard:
        findings["unshipped_doc_ref"] += hard
    for name, body, _ in entries:
        if any(m.group(1) not in placeholders for m in ABS_PATH.finditer(body)):
            findings["absolute_path"] += 1
        if name.endswith(".md") and (name.count("/") == 0 or name.startswith("docs/")):
            base = PurePosixPath(name).parent
            for m in MD_LINK.finditer(body):
                target = m.group(1).decode("utf-8", errors="replace")
                if re.match(r"[a-z][a-z0-9+.-]*:", target, re.I) or target.startswith(("/", "<")):
                    continue
                resolved = os.path.normpath(str(base / target))
                if any(p == resolved or p.startswith(resolved + "/") for p in present):
                    continue
                findings["dead_local_link"] += 1
    return dict(findings)


def secret_fixture(name):
    # Preserve, never broaden, the existing release-public.sh exclusions.
    return (fnmatch.fnmatchcase(name, "*_test.go") or
            name.startswith(("internal/secrets/", "internal/ctxeval/")) or
            "SecretRedact" in name)


def never_ship(name):
    base = PurePosixPath(name).name.lower()
    return ((base == ".env" or base.startswith(".env.")) and
            base not in {".env.example", ".env.sample", ".env.template"}) or \
        base.endswith((".pem", ".key", ".p12", ".pfx", ".keystore"))


def archive_entries(data):
    entries = []
    names = set()
    try:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:") as archive:
            for member in archive:
                name = member.name.rstrip("/")
                path = PurePosixPath(name)
                if (not name or str(path) != name or path.is_absolute() or ".." in path.parts or
                        ".git" in path.parts or "\\" in name or
                        any(ord(c) < 32 for c in name) or name in names):
                    raise Refusal("unsafe_archive_path")
                names.add(name)
                if member.isdir():
                    continue
                if not member.isfile():
                    raise Refusal("unsupported_archive_entry")
                if len(entries) >= MAX_FILES:
                    raise Refusal("archive_file_limit")
                stream = archive.extractfile(member)
                if stream is None:
                    raise Refusal("archive_read_failed")
                body = stream.read(MAX_ARCHIVE_BYTES + 1)
                if len(body) != member.size or len(body) > MAX_ARCHIVE_BYTES:
                    raise Refusal("archive_read_failed")
                entries.append((name, body, bool(member.mode & 0o111)))
    except (tarfile.TarError, OSError, ValueError):
        raise Refusal("archive_read_failed") from None
    if not entries:
        raise Refusal("empty_export")
    return entries


def identity_findings(entries, rules, fingerprints):
    byte_rules = [rule.encode("utf-8").lower() for rule in rules]
    folded_rules = [rule.casefold() for rule in rules]
    count = 0
    for name, body, _ in entries:
        if fingerprints is not None and ("identity-ok " + name) in fingerprints:
            continue
        payload = name.encode("utf-8") + b"\n" + body
        lowered = payload.lower()
        folded = payload.decode("utf-8", errors="replace").casefold()
        if any(rule in lowered for rule in byte_rules) or any(rule in folded for rule in folded_rules):
            count += 1
    return count


def inspect(entries, rules, fingerprints=None):
    """fingerprints=None is the legacy path-exempt mode; a set (even empty) is the
    curated mode, where every credential-shaped match must be listed by fingerprint."""
    findings = Counter()
    excluded = 0
    count = identity_findings(entries, rules, fingerprints)
    if count:
        findings["identity"] = count
    for name, body, _ in entries:
        for label, pattern in IDENTIFIER_PATTERNS:
            if pattern.search(body):
                findings[label] += 1
        if never_ship(name):
            findings["credential_file"] += 1
        if fingerprints is None:
            if secret_fixture(name):
                excluded += 1
            elif SECRET_PATTERN.search(body):
                findings["secret_pattern"] += 1
            continue
        found = [m.group(0) for m in SECRET_PATTERN.finditer(body)]
        if not found:
            continue
        if all(f"{name}:{secret_fingerprint(m)}" in fingerprints for m in found):
            excluded += 1
        else:
            findings["secret_pattern"] += 1
    return dict(findings), excluded


def verify_staged(target, rules, fixtures, swift, identity):
    """Verify the staged tree itself: allow-list closure, Go build/vet, secret gate."""
    results = {}
    tracked = [n for n in git(target, "ls-files", "-z").decode("utf-8").split("\0") if n]
    results["outside_allow_list"] = len(outside_allow(tracked, rules))
    env = dict(os.environ, GOWORK="off")

    def run(label, cmd, cwd, timeout, run_env=env):
        try:
            done = subprocess.run(cmd, cwd=cwd, env=run_env, stdout=subprocess.DEVNULL,
                                  stderr=subprocess.DEVNULL, timeout=timeout)
            results[label] = done.returncode == 0
        except (OSError, subprocess.SubprocessError):
            results[label] = False

    scratch = Path(tempfile.mkdtemp(prefix="commandem-export-bin-"))
    binary = scratch / "commandem"
    run("go_build", ["go", "build", "./..."], target, 1800)
    run("go_vet", ["go", "vet", "./..."], target, 3600)
    run("go_build_binary", ["go", "build", "-o", str(binary), "./cmd/commandem"], target, 1800)
    # The export's own redact gate over every text file except those that hold a
    # fingerprint-listed synthetic credential (the pattern gate already proved
    # every credential-shaped string in them is listed).
    if results["go_build_binary"]:
        listed = {f.rsplit(":", 1)[0] for f in fixtures}
        texts = [n for n in tracked if n not in listed and
                 b"\0" not in (target / n).read_bytes()[:8192]]
        bad = 0
        for i in range(0, len(texts), 200):
            done = subprocess.run([str(binary), "redact", "--check", *texts[i:i + 200]], cwd=target,
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=600)
            bad += done.returncode != 0
        results["redact_gate"] = bad == 0
    else:
        results["redact_gate"] = False
    shutil.rmtree(scratch, ignore_errors=True)
    # The release-version e2e reads release/version.env from the staged tree.
    run("release_version_test", ["go", "test", "./test/e2e", "-count=1", "-run", "TestReleaseVersion"],
        target, 3600)
    # gitleaks over the staged files. Synthetic fixtures listed by fingerprint
    # in the allow-list are covered by the pattern gate; a gitleaks hit outside
    # them still fails.
    leaks = shutil.which("gitleaks")
    if leaks is None:
        results["gitleaks"] = False
    else:
        cfg = target / ".gitleaks-allow.toml"
        listed = sorted({f.rsplit(":", 1)[0] for f in fixtures if not f.startswith(("identity-ok ", "gitleaks-ok "))} |
                        {f[len("gitleaks-ok "):] for f in fixtures if f.startswith("gitleaks-ok ")})
        # gitleaks matches the scanned path (absolute for `dir`), so anchor on a
        # path boundary rather than the start of the string.
        cfg.write_text('[extend]\nuseDefault = true\n\n[allowlist]\npaths = [' +
                       ", ".join(json.dumps("(^|/)" + re.escape(n) + "$") for n in listed) + "]\n")
        try:
            done = subprocess.run([leaks, "dir", "--no-banner", "--redact", "-c", str(cfg), str(target)],
                                  cwd=target, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=1800)
            results["gitleaks"] = done.returncode == 0
        except (OSError, subprocess.SubprocessError):
            results["gitleaks"] = False
        cfg.unlink(missing_ok=True)
    exempt = {f[len("identity-ok "):] for f in fixtures if f.startswith("identity-ok ")}
    bad = metadata_findings(target, tracked, identity, exempt)
    results["metadata_check"] = bad == 0
    if swift != "skip":
        lock = slot_prefix()
        senv = dict(env, COMMANDEM_SWIFT_JOBS="4")
        steps = [("swift_resolve", ["./swiftpm.sh", "package", "resolve"])]
        if swift == "build":
            steps.append(("swift_build", ["./swiftpm.sh", "build", "--product", "CommandemMenuBar"]))
        for label, cmd in steps:
            run(label, lock + cmd, target / "menubar", 7200, senv)
            if not results[label]:
                break
    return results


def slot_prefix():
    """Run Swift steps under a build slot (the old machine-wide lockf is gone:
    each tree has its own .build). Empty when commandem lacks the slot verb."""
    for cand in (shutil.which("commandem"), os.path.expanduser("~/go/bin/commandem")):
        if cand and os.access(cand, os.X_OK):
            try:
                ok = subprocess.run([cand, "slot", "--help"], stdout=subprocess.DEVNULL,
                                    stderr=subprocess.DEVNULL, timeout=20).returncode == 0
            except (OSError, subprocess.SubprocessError):
                ok = False
            if ok:
                return [cand, "slot", "run", "--label", "release-public", "--priority", "background", "--"]
    return []


def stage(destination, entries):
    if os.path.lexists(destination):
        raise Refusal("destination_exists")
    try:
        parent = destination.parent.resolve(strict=True)
        target = parent / destination.name
        if target == ROOT or ROOT in target.parents or destination.name in {"", ".", ".."}:
            raise Refusal("destination_inside_source")
        target.mkdir(mode=0o700)
        for name, body, executable in entries:
            out = target / name
            out.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
            with out.open("xb") as handle:
                handle.write(body)
            out.chmod(0o700 if executable else 0o600)
        git(target, "init", "-q", "-b", "main")
        git(target, "config", "user.name", "Scarcrux")
        git(target, "config", "user.email", "scarcrux@users.noreply.github.com")
        # Build the index from raw exported bytes, bypassing ignore rules and
        # .gitattributes text normalization. git add could silently omit an
        # already-tracked ignored file or rewrite its line endings.
        paths = "".join(json.dumps(name, ensure_ascii=False) + "\n"
                        for name, _, _ in entries).encode("utf-8")
        hashes = git(target, "hash-object", "-w", "--no-filters", "--stdin-paths", input=paths).splitlines()
        if len(hashes) != len(entries) or any(not re.fullmatch(rb"[0-9a-f]{40,64}", h) for h in hashes):
            raise Refusal("stage_blob_binding_failed")
        index = b"".join((b"100755" if executable else b"100644") + b" " + digest +
                         b"\t" + name.encode("utf-8") + b"\0"
                         for (name, _, executable), digest in zip(entries, hashes))
        git(target, "update-index", "-z", "--index-info", input=index)
        git(target, "commit", "-q", "-m", "Prepare Commandem source export")
        if git(target, "remote").strip() or git(target, "tag").strip() or \
                git(target, "rev-list", "--count", "HEAD").strip() != b"1":
            raise Refusal("fresh_history_contract_failed")
        return git(target, "rev-parse", "HEAD").decode().strip()
    except OSError:
        raise Refusal("stage_io_failed_partial_destination_may_remain") from None


def main():
    parser = SafeArgumentParser(description=__doc__)
    parser.add_argument("--stage", type=Path, help="new private directory outside source; never publishes")
    parser.add_argument("--allow", type=Path,
                        help="allow-list manifest (release/public-tree.allow): export only matching paths, "
                             "then also check personal paths and dead links")
    parser.add_argument("--verify", action="store_true",
                        help="with --stage and --allow: build, vet, secret-scan and swift-resolve the staged tree")
    parser.add_argument("--swift", choices=("skip", "resolve", "build"), default="resolve",
                        help="with --verify: Swift package check depth (default resolve)")
    parser.add_argument("--identity-rules", type=Path,
                        default=Path.home() / "Library/Application Support/commandem/scrub-replacements.txt",
                        help="external literal==>replacement rules; must be nonempty")
    parser.add_argument("--i-know-this-publishes-full-history", action="store_true",
                        help="Always refused. A deliberate tripwire, not a publish mode: "
                             "this script can never change repository visibility or push "
                             "to origin. The only supported path is --stage, then the "
                             "owner's own gh command run from the staged export.")
    args = parser.parse_args()
    report = {"schema_version": 1, "publication_performed": False,
              "installation_performed": False, "staged": False}
    try:
        if args.i_know_this_publishes_full_history:
            print(PUBLISH_REFUSAL_BANNER, file=sys.stderr)
            raise Refusal("direct_publish_refused")
        if args.identity_rules.resolve() == ROOT or ROOT in args.identity_rules.resolve().parents:
            raise Refusal("identity_rules_must_be_external")
        rules = identity_rules(args.identity_rules)
        source = git(ROOT, "rev-parse", "--verify", "HEAD^{commit}").decode().strip()
        if any(line.startswith(b"160000 ") for line in git(ROOT, "ls-tree", "-r", source).splitlines()):
            raise Refusal("unsupported_submodule_export")
        if git(ROOT, "status", "--porcelain", "--untracked-files=no").strip():
            raise Refusal("tracked_source_dirty")
        if git(ROOT, "tag", "-l", "pre-public-rewrite").strip():
            raise Refusal("archival_tag_present")
        with tempfile.TemporaryDirectory(prefix="commandem-release-") as scratch:
            archive_path = Path(scratch) / "export.tar"
            with archive_path.open("xb") as handle:
                archive_path.chmod(0o600)
                git(ROOT, "archive", "--format=tar", source, stdout=handle)
            if archive_path.stat().st_size > MAX_ARCHIVE_BYTES:
                raise Refusal("archive_byte_limit")
            data = archive_path.read_bytes()
        entries = archive_entries(data)
        allow_rules = None
        withheld_gallery = []
        if args.allow is not None:
            allow_rules, placeholders, fixtures = load_allow(args.allow)
            total = len(entries)
            included = []
            for entry in entries:
                if allowed(entry[0], allow_rules):
                    included.append(entry)
                elif entry[0].startswith("gallery/"):
                    # The deploy build reads gallery independently of the
                    # public repository export. A deny is not an identity waiver.
                    withheld_gallery.append(entry)
            entries = included
            if not entries:
                raise Refusal("empty_export")
            report["allow_list_withheld_files"] = total - len(entries)
        entries = strip_managed_block(entries)
        # The export is a fresh one-commit history, so its commit count restarts
        # at 1. This marker tells scripts/release-version.sh to add the pinned
        # BUILD_NUMBER_BASE so Sparkle build numbers keep rising (Mission 1150).
        entries = [e for e in entries if e[0] != PUBLIC_EXPORT_MARKER] + [
            (PUBLIC_EXPORT_MARKER, b"Present only in the public one-commit export; see release/version.env BUILD_NUMBER_BASE.\n", False)]
        findings, excluded = inspect(entries, rules, fixtures if allow_rules is not None else None)
        if allow_rules is not None:
            withheld_identities = identity_findings(withheld_gallery, rules, fixtures)
            if withheld_identities:
                findings["identity"] = findings.get("identity", 0) + withheld_identities
            findings.update(tree_findings(entries, placeholders))
            report["unshipped_doc_refs_total"] = unshipped_doc_refs(entries)[1]
        if args.verify and (args.stage is None or allow_rules is None):
            raise Refusal("verify_needs_stage_and_allow")
        report.update({"source": source, "archive_sha256": hashlib.sha256(data).hexdigest(),
                       "exported_files": len(entries), "finding_counts": findings,
                       "secret_fixture_exclusions": excluded,
                       "limits": "Heuristic patterns; synthetic credential fixtures are listed by fingerprint; not licensing, history, or publication approval."})
        if findings:
            raise Refusal("export_findings")
        if args.stage is not None:
            report["staged_commit"] = stage(args.stage, entries)
            report["staged"] = True
            if args.verify:
                checks = verify_staged(args.stage, allow_rules, fixtures, args.swift, rules)
                report["verify"] = checks
                if checks["outside_allow_list"] or not all(
                        v for k, v in checks.items() if k != "outside_allow_list"):
                    raise Refusal("staged_tree_verification_failed")
                report["staged_bytes"] = sum(f.stat().st_size for f in args.stage.rglob("*")
                                             if f.is_file() and ".git" not in f.relative_to(args.stage).parts)
        report["passed"] = True
        print(json.dumps(report, sort_keys=True))
        return 0
    except Refusal as exc:
        report.update({"passed": False, "reason": str(exc)})
    except Exception:
        report.update({"passed": False, "reason": "unexpected_validation_failure"})
    print(json.dumps(report, sort_keys=True))
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
