#!/usr/bin/env python3
"""Opt-in private source manifests; never builds or executes project code.

git-workspace excludes top-level .build/ BEFORE enumeration/content reads.
archive mode records every extracted source file/link, without that exclusion.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import sys


def require_optin():
    if os.environ.get("COMMANDEM_RECEIPT_RESEARCH") != "1":
        raise SystemExit("explicit COMMANDEM_RECEIPT_RESEARCH=1 required")
    # No assert gates are used; also refuse optimized invocation so admission
    # cannot diverge if a later revision accidentally introduces one.
    if sys.flags.optimize:
        raise SystemExit("optimized Python is not admitted for source preparation")
    os.umask(0o077)


def private_directory(path):
    info = path.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700:
        raise SystemExit("scratch directories must be owned regular directories with mode 0700")


def admit_scratch(raw):
    if not raw.is_absolute() or raw.is_symlink():
        raise SystemExit("explicit absolute scratch root must not be a symlink")
    scratch = raw.resolve(strict=True)
    # This project runs on macOS/POSIX. Use canonical /tmp, rather than a
    # caller-controlled TMPDIR (which may itself be a nested study directory).
    system_tmp = Path("/tmp").resolve(strict=True)
    if scratch == system_tmp or not scratch.is_relative_to(system_tmp):
        raise SystemExit("explicit scratch root must be below the system temporary directory")
    private_directory(scratch)
    return scratch


def fresh_output(raw, scratch, source):
    if not raw.is_absolute() or os.path.lexists(raw):
        raise SystemExit("output must be explicit, absolute and fresh")
    parent = raw.parent.resolve(strict=True)
    if not parent.is_relative_to(scratch):
        raise SystemExit("output must stay inside the admitted scratch root")
    check = parent
    while True:
        private_directory(check)
        if check == scratch:
            break
        check = check.parent
    target = parent / raw.name
    if target == source or target.is_relative_to(source):
        raise SystemExit("output must be outside the input repository/source tree")
    return target


def git_environment():
    env = os.environ.copy()
    for key in list(env):
        if key.startswith("GIT_"):
            del env[key]
    env.update(GIT_OPTIONAL_LOCKS="0", GIT_CONFIG_NOSYSTEM="1",
               GIT_CONFIG_GLOBAL=os.devnull)
    return env


def git_command(root, *args):
    return subprocess.check_output(["git", "-c", "core.fsmonitor=false", *args],
                                   cwd=root, env=git_environment())


def sha256_file(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def write_json(target, payload):
    fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as stream:
        json.dump(payload, stream, indent=2)
        stream.write("\n")


def write_manifest(root, raw_target, mode, scratch):
    root = root.resolve(strict=True)
    target = fresh_output(raw_target, scratch, root)
    excluded = []
    revision = tree = None
    if mode == "git-workspace":
        top = Path(os.fsdecode(git_command(root, "rev-parse", "--show-toplevel")).strip()).resolve(strict=True)
        if top != root:
            raise SystemExit("git-workspace root must be the repository top level")
        # The --exclude directory rule prunes untracked enumeration; top
        # pathspecs remove tracked .build entries. Never Python-enumerate it or
        # stat/open a residual path whose first part is .build.
        data = git_command(root, "ls-files", "-z", "--cached", "--others",
                           "--exclude-standard", "--exclude=/.build/", "--", ".",
                           ":(top,exclude).build", ":(top,exclude).build/**")
        paths = sorted({os.fsdecode(value) for value in data.split(b"\0") if value})
        paths = [rel for rel in paths if Path(rel).parts[0] != ".build"]
        excluded = [{"path": ".build/", "scope": "top-level subtree",
                     "reason": "pre-existing build state excluded before descent and file reads",
                     "method": "Git untracked directory exclusion and top pathspec exclusions; residual paths skipped before metadata"}]
        revision = git_command(root, "rev-parse", "HEAD").decode().strip()
        tree = git_command(root, "rev-parse", "HEAD^{tree}").decode().strip()
    elif mode == "archive":
        paths = []
        for directory, dirs, files in os.walk(root, followlinks=False):
            for name in dirs[:]:
                path = Path(directory) / name
                if path.is_symlink():
                    paths.append(str(path.relative_to(root)))
                    dirs.remove(name)
            paths.extend(str((Path(directory) / name).relative_to(root)) for name in files)
        paths.sort()
    else:
        raise SystemExit("unknown manifest mode")
    files = []
    for rel in paths:
        path = root / rel
        try:
            info = path.lstat()
        except FileNotFoundError:
            files.append({"path": rel, "kind": "missing"})
            continue
        if stat.S_ISLNK(info.st_mode):
            data = os.fsencode(os.readlink(path))
            entry = {"path": rel, "kind": "symlink-target",
                     "sha256": hashlib.sha256(data).hexdigest(), "size": len(data)}
        elif stat.S_ISREG(info.st_mode):
            if not path.resolve(strict=True).is_relative_to(root):
                raise SystemExit("source file resolves outside admitted source tree")
            entry = {"path": rel, "kind": "file", "sha256": sha256_file(path), "size": info.st_size}
        else:
            raise SystemExit("manifest source contains unsupported entry")
        files.append(entry)
    write_json(target, {"mode": mode, "git_revision": revision, "git_tree": tree,
                        "excluded": excluded, "files": files})


def main():
    require_optin()
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("mode", choices=["git-workspace", "archive"])
    parser.add_argument("--scratch-root", type=Path, required=True)
    args = parser.parse_args()
    write_manifest(args.root, args.output, args.mode, admit_scratch(args.scratch_root))


if __name__ == "__main__":
    main()
