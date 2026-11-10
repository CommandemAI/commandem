#!/usr/bin/env python3
"""Opt-in preparation only: exact archive plus one guarded library harness.

Requires Python 3.12+ for tarfile's data filter. Never builds or executes Go.
Existing preparation receipts remain historical; this creates a NEW output.
"""
import argparse
import hashlib
from pathlib import Path
import os
import stat
import subprocess
import sys
import tarfile

# Importing a shared helper must not create __pycache__ in a reviewed checkout.
sys.dont_write_bytecode = True
from manifest import (admit_scratch, fresh_output, git_command, git_environment,
                      require_optin, sha256_file, write_json, write_manifest)

REVISION = "a293ec3d6a2dfeeafd749e0adc589be9d6ba8926"
R2_HARNESS_SHA256 = "a48597a48131f42db7166a24ef454aebf47ebedae21c05d3934b46d1b72942c5"


def main():
    require_optin()
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repository", type=Path)
    parser.add_argument("output", type=Path, help="new directory below explicit scratch")
    parser.add_argument("--scratch-root", type=Path, required=True)
    args = parser.parse_args()
    scratch = admit_scratch(args.scratch_root)
    repo = args.repository.resolve(strict=True)
    top = Path(os.fsdecode(git_command(repo, "rev-parse", "--show-toplevel")).strip()).resolve(strict=True)
    if repo != top:
        raise SystemExit("repository must be its actual top-level checkout")
    out = fresh_output(args.output, scratch, repo)
    actual = git_command(repo, "rev-parse", REVISION + "^{commit}").decode().strip()
    if actual != REVISION:
        raise SystemExit("historical revision did not resolve exactly")
    tree = git_command(repo, "rev-parse", REVISION + "^{tree}").decode().strip()
    template = Path(__file__).with_name("historical_main.go.tmpl")
    template_bytes = template.read_bytes()
    if hashlib.sha256(template_bytes).hexdigest() != R2_HARNESS_SHA256:
        raise SystemExit("template differs from the measured guarded r2 harness bytes")
    out.mkdir(mode=0o700)
    archive = out / "historical-source.tar"
    fd = os.open(archive, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "wb") as sink:
        subprocess.run(["git", "-c", "core.fsmonitor=false", "archive", "--format=tar", REVISION],
                       cwd=repo, env=git_environment(), stdout=sink, check=True)
    source = out / "source"
    source.mkdir(mode=0o700)
    with tarfile.open(archive) as bundle:
        bundle.extractall(source, filter="data")
    # Archive digest preserves Git's original modes; extracted research sources
    # are private. Never chmod a symlink target.
    for directory, dirs, files in os.walk(source, followlinks=False):
        Path(directory).chmod(0o700)
        for name in dirs[:]:
            path = Path(directory) / name
            if path.is_symlink():
                dirs.remove(name)
        for name in files:
            path = Path(directory) / name
            if not path.is_symlink():
                if not stat.S_ISREG(path.lstat().st_mode):
                    raise SystemExit("archive contains unsupported entry")
                path.chmod(0o600)
    # Full ORIGINAL source manifest: no .build exclusion in archive mode,
    # and no harness has been added yet.
    write_manifest(source, out / "SOURCE_FILES.json", "archive", scratch)
    runs = (source / "internal/agents/runs.go").read_text()
    agents = (source / "internal/agents/agents.go").read_text()
    if "session_recovery" in runs or "const storeSchemaVersion = 2" not in agents:
        raise SystemExit("historical defined-field/schema boundary differs")
    helper = source / "cmd/receipt-lifecycle-writer/main.go"
    helper.parent.mkdir(mode=0o700, exist_ok=False)
    fd = os.open(helper, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "wb") as sink:
        sink.write(template_bytes)
    identity = {
        "revision": REVISION, "tree": tree,
        "archive_sha256": sha256_file(archive),
        "original_source_manifest_sha256": sha256_file(out / "SOURCE_FILES.json"),
        "harness_relative_path": "cmd/receipt-lifecycle-writer/main.go",
        "harness_template": "historical_main.go.tmpl",
        "harness_sha256": sha256_file(helper),
        "scope": "exact Git archive plus one guarded r2 harness; preparation only; prior preparation receipts remain historical",
    }
    write_json(fresh_output(out / "SOURCE_IDENTITY.json", scratch, source), identity)
    write_manifest(source, out / "HARNESS_SOURCE_FILES.json", "archive", scratch)
    print("Prepared a new exact archive and guarded harness; no build/test/Go execution.")


if __name__ == "__main__":
    main()
