#!/usr/bin/env python3
"""Write the per-build, machine-readable changelog bundled with Commandem."""

from __future__ import annotations

import json
import re
import subprocess
import sys
from pathlib import Path


VISIBLE_COMMIT = re.compile(
    r"^(feat|fix|perf)(?:\(([^)]*)\))?(!)?:\s*(.+)$", re.IGNORECASE
)


sys.path.insert(0, str(Path(__file__).resolve().parent))
import private_names  # noqa: E402  (names come from this machine at run time, none live here)


def private_pattern() -> re.Pattern[str]:
    """A change whose subject names a private project or contains a home path is dropped.

    Release notes ship inside the app. Names come from the registry and the
    optional private list (scripts/private_names.py); with none (a contributor's
    machine) only the home-path rule applies.
    """
    names = private_names.all_names()
    alternation = "(?i)(?<![A-Za-z0-9])(" + "|".join(map(re.escape, names)) + ")(?![A-Za-z0-9])|" if names else ""
    return re.compile(alternation + r"/Users/[A-Za-z0-9._-]+/")


def git(*args: str) -> str:
    return subprocess.check_output(["git", *args], text=True).strip()


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: gen-build-changes.py OUTPUT", file=sys.stderr)
        return 2

    tag = git("describe", "--tags", "--abbrev=0")
    target = git("rev-parse", "HEAD")
    raw = git("log", "--reverse", "--format=%H%x09%s", f"{tag}..HEAD")
    private = private_pattern()
    changes: list[dict[str, object]] = []
    for build, line in enumerate(raw.splitlines(), start=1):
        commit, separator, subject = line.partition("\t")
        if not separator:
            continue
        match = VISIBLE_COMMIT.match(subject)
        if not match:
            continue
        kind, scope, breaking, summary = match.groups()
        if private.search(subject):
            continue
        changes.append(
            {
                "build": build,
                "commit": commit,
                "kind": kind.lower(),
                "scope": scope or None,
                "breaking": bool(breaking),
                "summary": summary.strip(),
            }
        )

    document = {
        "schema": 1,
        "base_tag": tag,
        "target_commit": target,
        "target_build": len(raw.splitlines()) if raw else 0,
        "changes": changes,
    }
    output = Path(sys.argv[1])
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(json.dumps(document, indent=2) + "\n", encoding="utf-8")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
