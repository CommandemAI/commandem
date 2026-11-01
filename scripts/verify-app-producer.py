#!/usr/bin/env python3
"""Verify the installed App against the exact producer recorded by the hook.

The worker builds in the common Git directory's private build-tree, not the
primary checkout's .build. Missing or inconsistent producer evidence refuses
verification rather than falling back to a possibly stale primary package.
This script only reads artifacts and runs inspection commands; it installs
nothing and does not restart the App.
"""
import argparse
from pathlib import Path
import plistlib
import re
import stat
import subprocess
import sys


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def run(argv):
    return subprocess.run(argv, capture_output=True, check=False, timeout=30)


def git(repo, *args):
    result = run(["git", "--no-optional-locks", "-C", str(repo), *args])
    require(result.returncode == 0, "cannot read hook producer Git identity")
    return result.stdout.decode().strip()


def regular(path, label):
    metadata = path.lstat()
    require(stat.S_ISREG(metadata.st_mode) and not path.is_symlink(),
            label + " must be a regular, non-symlink file")
    return path.read_bytes()


def info_commit(path, label):
    raw = regular(path, label + " Info.plist")
    info = plistlib.loads(raw)
    require(isinstance(info, dict), label + " Info.plist is not a dictionary")
    commit = info.get("CommandemGitCommit")
    require(isinstance(commit, str) and re.fullmatch(r"[0-9a-f]{40}", commit),
            label + " Info.plist has no full commit identity")
    return commit, raw


def requirement(bundle):
    result = run(["codesign", "-d", "-r-", str(bundle)])
    rows = [line for line in result.stdout.splitlines() + result.stderr.splitlines()
            if line.startswith(b"designated => ")]
    require(result.returncode == 0 and len(rows) == 1 and rows[0] != b"designated => ",
            "cannot read one nonempty signing requirement")
    return rows[0]


def verify(repo, installed):
    repo = repo.resolve(strict=True)
    common = Path(git(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")).resolve(strict=True)
    state = common / "commandem-hook"
    producer = state / "build-tree"
    require(state.is_dir() and not state.is_symlink()
            and producer.is_dir() and not producer.is_symlink(),
            "hook producer directory is missing or redirected")
    marker = state / "last-installed-swift-sha"
    marker_bytes = regular(marker, "hook producer marker")
    require(re.fullmatch(rb"[0-9a-f]{40}\n?", marker_bytes) is not None,
            "hook producer marker is not a full commit identity")
    commit = marker_bytes.decode().strip()
    regular(producer / ".git", "hook producer worktree binding")
    require(Path(git(producer, "rev-parse", "--show-toplevel")).resolve() == producer
            and Path(git(producer, "rev-parse", "--path-format=absolute", "--git-common-dir")).resolve() == common,
            "hook producer is not the recorded repository's worktree")
    require(git(producer, "rev-parse", "HEAD") == commit,
            "hook producer HEAD does not match the installed marker")
    require(not git(producer, "status", "--porcelain=v1", "--untracked-files=no"),
            "hook producer has modified tracked inputs")
    bundle = producer / "menubar/.build/Commandem.app"
    require(bundle.is_dir() and not bundle.is_symlink() and bundle.resolve() == bundle,
            "hook producer App bundle is missing or redirected")
    require(installed.is_dir() and not installed.is_symlink(), "installed App bundle is missing or redirected")
    producer_commit, producer_info = info_commit(bundle / "Contents/Info.plist", "hook producer")
    installed_commit, installed_info = info_commit(installed / "Contents/Info.plist", "installed App")
    require(producer_commit == commit, "hook producer Info.plist does not match the installed marker")
    require(installed_commit == commit, "installed App Info.plist does not match the hook producer")
    app = installed / "Contents/MacOS/Commandem"
    packaged = bundle / "Contents/MacOS/Commandem"
    app_bytes = regular(app, "installed App executable")
    producer_bytes = regular(packaged, "hook producer executable")
    require(app_bytes == producer_bytes, "installed app differs from the hook producer")
    for candidate, label in ((installed, "installed App"), (bundle, "hook producer")):
        require(run(["codesign", "--verify", "--deep", "--strict", str(candidate)]).returncode == 0,
                label + " codesign verification FAILED")
        details = run(["codesign", "-dvv", str(candidate)])
        signing = details.stdout + details.stderr
        require(details.returncode == 0, label + " signing inspection failed")
        require(b"Signature=adhoc" not in signing, label + " is ad-hoc signed")
        require(b"Authority=" in signing, label + " has no persistent signing identity")
    require(requirement(installed) == requirement(bundle),
            "installed signing requirement differs from hook producer")
    # Detect a producer/installation change during inspection instead of
    # accepting evidence from different worker generations.
    require(regular(marker, "hook producer marker") == marker_bytes
            and git(producer, "rev-parse", "HEAD") == commit
            and not git(producer, "status", "--porcelain=v1", "--untracked-files=no")
            and regular(bundle / "Contents/Info.plist", "hook producer Info.plist") == producer_info
            and regular(installed / "Contents/Info.plist", "installed Info.plist") == installed_info
            and regular(app, "installed App executable") == app_bytes
            and regular(packaged, "hook producer executable") == producer_bytes,
            "hook producer or installed App changed during verification")
    print("app: installed executable matches the hook producer (" + commit + ")")
    print("app: installed and producer deep/strict codesign verification passed")
    print("app: persistent signatures and designated requirements match")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, required=True)
    parser.add_argument("--installed-app", type=Path, required=True)
    args = parser.parse_args()
    try:
        verify(args.repo, args.installed_app)
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        print("verify-install: hook producer verification refused: " + str(error), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
