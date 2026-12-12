#!/usr/bin/env python3
"""Print the private strings a release artifact must not carry, one per line.

No names live in this file. They come from this machine at run time:
  1. the project registry (`commandem repos --json`): each project name and
     the folder name of its working directory, with workbench suffixes folded
     away; Commandem and Pathem (a shipped integration) are never listed;
  2. an optional private list, one string per line ('#' comments allowed), at
     $COMMANDEM_RELEASE_PRIVATE_LIST or <support dir>/release-private-strings.txt.

With neither source (a contributor's machine) it prints nothing and says so on
stderr; callers then skip the name rule and keep the generic home-path rule.
"""
import json
import os
import re
import subprocess
import sys
from pathlib import Path

EXEMPT = ("commandem", "pathem")
# Folder names that are ordinary words, not project identities.
GENERIC = {"website", "portfolio", "workspace", "projects", "project", "scratch", "sandbox"}
SUFFIX = re.compile(r"-(claude|codex|grok|gemini|antigravity)(-\d+)*$")


def registry_names() -> list[str]:
    try:
        # Exits non-zero when some repo is unreadable but still prints the list.
        out = subprocess.run(["commandem", "repos", "--json"], text=True, capture_output=True,
                             timeout=60).stdout
        repos = json.loads(out).get("repos", [])
    except (OSError, subprocess.SubprocessError, ValueError):
        return []
    names = set()
    for r in repos:
        for raw in (r.get("project", ""), os.path.basename(r.get("working_dir", "") or "")):
            name = SUFFIX.sub("", raw)
            # Dotted names are domains; they collide with bundle ids, so the
            # private list carries those instead.
            if len(name) >= 5 and "." not in name and name.lower() not in GENERIC \
                    and not name.lower().startswith(EXEMPT):
                names.add(name)
    return sorted(names)


def private_list() -> list[str]:
    path = os.environ.get("COMMANDEM_RELEASE_PRIVATE_LIST")
    if not path:
        support = os.environ.get("COMMANDEM_SUPPORT_DIR") or str(Path.home() / "Library/Application Support/Commandem")
        path = str(Path(support) / "release-private-strings.txt")
    try:
        lines = Path(path).read_text(encoding="utf-8").splitlines()
    except OSError:
        return []
    return [l.strip() for l in lines if l.strip() and not l.lstrip().startswith("#")]


def all_names() -> list[str]:
    return sorted(set(registry_names()) | set(private_list()), key=len, reverse=True)


def main() -> int:
    names = all_names()
    if not names:
        print("private_names: no project registry or private list on this machine; the name rule is skipped",
              file=sys.stderr)
    print("\n".join(names))
    return 0


if __name__ == "__main__":
    sys.exit(main())
