#!/usr/bin/env python3
"""Licence guard: CodeEditLanguages and CodeEditSymbols must not return.

Both packages have no licence (GitHub API license: null, no LICENSE file), so
neither may be built into, or shipped in, the app.

  check_no_codeedit_languages.py source [ROOT]   grep guard over menubar/
  check_no_codeedit_languages.py app APP_PATH    packaging check on a built .app

Read-only. No build, no network. Exit 0 clean, 1 on a finding, 2 on bad usage.
"""
from __future__ import annotations

import os
import sys

TOKENS = ("CodeEditLanguages", "CodeEditSymbols", "CodeLanguages_Container")
# Directories never scanned: build output and vendored git state.
SKIP_DIRS = {".build", ".git", "node_modules", ".swiftpm"}
SOURCE_SUFFIXES = (".swift", ".sh", ".resolved", ".json", ".toml", ".md", ".plist")
SOURCE_ROOTS = ("Package.swift", "Package.resolved", "build.sh", "vendor", "Sources", "Tests",
                "LanguageSupport", "GestureSupport", "RelaunchSupport", "Tools")
CHUNK = 1 << 20


def scan_text(path: str) -> list[str]:
    try:
        with open(path, "rb") as fh:
            data = fh.read()
    except OSError:
        return []
    return [f"{path}: mentions {t}" for t in TOKENS if t.encode() in data]


def has_content(path: str) -> bool:
    """True if the directory holds any file outside SKIP_DIRS.

    A leftover directory that is empty apart from build/SwiftPM scratch (an
    untracked stub from an earlier checkout) ships nothing and is not a finding.
    """
    for _, dirnames, filenames in os.walk(path):
        dirnames[:] = [d for d in dirnames if d not in SKIP_DIRS]
        if filenames:
            return True
    return False


def source_findings(root: str) -> list[str]:
    out: list[str] = []
    menubar = os.path.join(root, "menubar")
    for rel in SOURCE_ROOTS:
        base = os.path.join(menubar, rel)
        if os.path.isfile(base):
            out += scan_text(base)
            continue
        for dirpath, dirnames, filenames in os.walk(base):
            dirnames[:] = [d for d in dirnames if d not in SKIP_DIRS]
            for name in filenames:
                if name.endswith(SOURCE_SUFFIXES) or name == "Package.resolved":
                    out += scan_text(os.path.join(dirpath, name))
            for d in dirnames:
                for t in TOKENS:
                    if t in d and has_content(os.path.join(dirpath, d)):
                        out.append(f"{os.path.join(dirpath, d)}: directory name contains {t}")
    return out


def binary_mentions(path: str) -> list[str]:
    """Stream a file for the tokens (symbol or path strings of the removed packages)."""
    found: set[str] = set()
    keep = max(len(t) for t in TOKENS)
    tail = b""
    try:
        with open(path, "rb") as fh:
            while True:
                block = fh.read(CHUNK)
                if not block:
                    break
                buf = tail + block
                for t in TOKENS:
                    if t.encode() in buf:
                        found.add(t)
                tail = buf[-keep:]
    except OSError:
        return []
    return [f"{path}: binary contains {t}" for t in sorted(found)]


def app_findings(app: str) -> list[str]:
    out: list[str] = []
    if not os.path.isdir(app):
        return [f"{app}: not a directory"]
    for dirpath, dirnames, filenames in os.walk(app):
        for name in dirnames + filenames:
            for t in TOKENS:
                if t in name:
                    out.append(f"{os.path.join(dirpath, name)}: name contains {t}")
    macos = os.path.join(app, "Contents", "MacOS")
    if os.path.isdir(macos):
        for name in sorted(os.listdir(macos)):
            out += binary_mentions(os.path.join(macos, name))
    return out


def main(argv: list[str]) -> int:
    if len(argv) >= 2 and argv[1] == "source":
        root = argv[2] if len(argv) > 2 else os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
        findings = source_findings(os.path.abspath(root))
    elif len(argv) == 3 and argv[1] == "app":
        findings = app_findings(argv[2])
    else:
        print(__doc__, file=sys.stderr)
        return 2
    for line in findings:
        print(line)
    if findings:
        print(f"FAIL: {len(findings)} finding(s): an unlicensed package is present", file=sys.stderr)
        return 1
    print("ok: no CodeEditLanguages / CodeEditSymbols")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
