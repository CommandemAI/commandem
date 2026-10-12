#!/usr/bin/env python3
"""Validate one immutable export before private fresh-history staging.

No publication or installation. Identity rules remain external; diagnostics
never include matching text. Secret-pattern fixture exemptions are inherited
from the previous gate and are a disclosed heuristic limitation.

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
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent.parent
MAX_ARCHIVE_BYTES = 128 * 1024 * 1024
MAX_FILES = 20000
SECRET_PATTERN = re.compile(
    rb"AIza[0-9A-Za-z_-]{35}|sk-(ant|proj|live)-?[A-Za-z0-9_-]{16,}|"
    rb"ghp_[A-Za-z0-9]{36}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|"
    rb"-----BEGIN [A-Z ]*PRIVATE KEY")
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


def git(root, *args, stdout=subprocess.PIPE, input=None):
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update({"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
                "GIT_TERMINAL_PROMPT": "0", "GIT_NO_REPLACE_OBJECTS": "1"})
    try:
        result = subprocess.run(["git", "-c", "core.hooksPath=" + os.devnull,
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


def inspect(entries, rules):
    findings = Counter()
    excluded = 0
    byte_rules = [rule.encode("utf-8").lower() for rule in rules]
    folded_rules = [rule.casefold() for rule in rules]
    for name, body, _ in entries:
        payload = name.encode("utf-8") + b"\n" + body
        lowered = payload.lower()
        folded = payload.decode("utf-8", errors="replace").casefold()
        if any(rule in lowered for rule in byte_rules) or \
                any(rule in folded for rule in folded_rules):
            findings["identity"] += 1
        if never_ship(name):
            findings["credential_file"] += 1
        if secret_fixture(name):
            excluded += 1
        elif SECRET_PATTERN.search(body):
            findings["secret_pattern"] += 1
    return dict(findings), excluded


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
        if git(ROOT, "tag", "-l", "pre-scarcrux-rewrite").strip():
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
        findings, excluded = inspect(entries, rules)
        report.update({"source": source, "archive_sha256": hashlib.sha256(data).hexdigest(),
                       "exported_files": len(entries), "finding_counts": findings,
                       "secret_fixture_exclusions": excluded,
                       "limits": "Heuristic patterns with legacy fixture exemptions; not licensing, history, or publication approval."})
        if findings:
            raise Refusal("export_findings")
        if args.stage is not None:
            report["staged_commit"] = stage(args.stage, entries)
            report["staged"] = True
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
