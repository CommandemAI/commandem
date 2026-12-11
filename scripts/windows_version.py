#!/usr/bin/env python3
"""Stamp the Windows package manifest from release/version.env."""

import argparse
from pathlib import Path
import re
import sys


ROOT = Path(__file__).resolve().parents[1]
IDENTITY_VERSION = re.compile(r'(<Identity\b[^>]*\bVersion=")[^"]+(")')
RELEASE_VERSION = re.compile(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-beta\.([1-9][0-9]*))?")


FINAL_BUILD = 1000  # fourth part of a final release: above every beta (betas are 1..999)


def msix_version(marketing: str) -> str:
    """X.Y.Z-beta.N -> X.Y.Z.N; final X.Y.Z -> X.Y.Z.1000 (sorts above all its betas)."""
    match = RELEASE_VERSION.fullmatch(marketing)
    if match is None:
        raise ValueError(f"unsupported Windows release version: {marketing}")
    major, minor, patch = map(int, match.groups()[:3])
    build = int(match[4]) if match[4] else FINAL_BUILD
    if major == 0 or max(major, minor, patch) > 65535 or (match[4] and build >= FINAL_BUILD):
        raise ValueError(f"version is outside Windows package limits: {marketing}")
    return f"{major}.{minor}.{patch}.{build}"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="update the manifest in place")
    args = parser.parse_args()
    versions = re.findall(r"^MARKETING_VERSION=([^\r\n]+)$", (ROOT / "release/version.env").read_text(), re.M)
    if len(versions) != 1:
        print("release/version.env must contain exactly one MARKETING_VERSION", file=sys.stderr)
        return 1
    try:
        version = msix_version(versions[0])
    except ValueError as error:
        print(error, file=sys.stderr)
        return 1
    manifest = ROOT / "windows/Commandem.WinUI/Package.appxmanifest"
    original = manifest.read_text()
    rendered, count = IDENTITY_VERSION.subn(lambda match: match[1] + version + match[2], original)
    if count != 1:
        print("expected exactly one package Identity version", file=sys.stderr)
        return 1
    if rendered != original:
        if not args.write:
            print(f"Windows package manifest is stale; expected {version}. Run scripts/windows_version.py --write.",
                  file=sys.stderr)
            return 1
        manifest.write_text(rendered)
    print(version)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
