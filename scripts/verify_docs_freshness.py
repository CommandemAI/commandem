#!/usr/bin/env python3
"""Fail closed when handbook review evidence is missing, stale or changed.

This is a review reminder, not a semantic correctness claim. There is no
automatic restamping: a maintainer must review the affected contracts, update
the handbook and its manifest, and rerun the CLI/browser checks.
"""
from datetime import date
from hashlib import sha256
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
CONTRACTS = (
    "Makefile",
    "menubar/build.sh",
    "cmd/commandem/account.go",
    "cmd/commandem/cobracmd.go",
    "cmd/commandem/comment.go",
    "cmd/commandem/comments.go",
    "cmd/commandem/notes.go",
    "cmd/commandem/roles.go",
    "cmd/commandem/transition.go",
    "internal/collabsync/delivery_retry.go",
    "menubar/Sources/CommandemMenuBar/ProjectSavedViews.swift",
    "menubar/Sources/CommandemMenuBar/SettingsWindow.swift",
    "menubar/Sources/CommandemMenuBar/AgentModelPreferences.swift",
    "menubar/Sources/CommandemMenuBar/NotificationPreferences.swift",
    "menubar/Sources/CommandemMenuBar/NotificationCenterView.swift",
)
REVIEW_FILES = ("gallery/docs.html",) + CONTRACTS
MAX_AGE_DAYS = 30


class Metadata(HTMLParser):
    def __init__(self):
        super().__init__()
        self.values = {}
        self.duplicates = set()

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        name = values.get("name", "")
        if tag == "meta" and name.startswith("commandem-docs-"):
            if name in self.values:
                self.duplicates.add(name)
            self.values[name] = values.get("content", "")


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate manifest key: " + key)
        result[key] = value
    return result


def freshness_errors(root, today):
    errors = []
    try:
        manifest = json.loads((root / "gallery/docs-review.json").read_text(),
                              object_pairs_hook=unique_object)
        if not isinstance(manifest, dict) or set(manifest) != {"schema", "reviewed", "source", "release", "sha256"}:
            raise ValueError("unexpected review manifest fields")
        if type(manifest["schema"]) is not int or manifest["schema"] != 1:
            raise ValueError("unsupported review manifest schema")
        if not isinstance(manifest["source"], str) or not re.fullmatch(r"[0-9a-f]{8,40}", manifest["source"]):
            raise ValueError("invalid reviewed source commit")
        if not isinstance(manifest["release"], str) or not manifest["release"].strip():
            raise ValueError("missing reviewed release label")
        reviewed = date.fromisoformat(manifest["reviewed"])
        age = (today - reviewed).days
        if age < 0 or age > MAX_AGE_DAYS:
            errors.append(f"handbook review age is {age} days; required 0..{MAX_AGE_DAYS}")
        hashes = manifest["sha256"]
        if not isinstance(hashes, dict) or set(hashes) != set(REVIEW_FILES):
            raise ValueError("review coverage differs from the required handbook contracts")
        for path in REVIEW_FILES:
            digest = hashes[path]
            if not isinstance(digest, str) or not re.fullmatch(r"[0-9a-f]{64}", digest):
                raise ValueError("invalid digest for " + path)
            if sha256((root / path).read_bytes()).hexdigest() != digest:
                errors.append("reviewed file changed: " + path)
        metadata = Metadata()
        metadata.feed((root / "gallery/docs.html").read_text())
        if metadata.duplicates:
            errors.append("duplicate handbook review metadata")
        for field in ("reviewed", "source", "release"):
            if metadata.values.get("commandem-docs-" + field) != manifest[field]:
                errors.append("handbook metadata differs from review manifest: " + field)
        return errors, manifest
    except (OSError, ValueError, TypeError, KeyError) as exc:
        return ["invalid handbook review evidence: " + str(exc)], None


def source_errors(root, manifest):
    """Prove the claimed source actually contains the pinned code contracts."""
    errors = []
    try:
        subprocess.run(["git", "merge-base", "--is-ancestor", manifest["source"], "HEAD"],
                       cwd=root, check=True, capture_output=True)
        for path in CONTRACTS:
            result = subprocess.run(["git", "show", manifest["source"] + ":" + path],
                                    cwd=root, check=True, capture_output=True)
            if sha256(result.stdout).hexdigest() != manifest["sha256"][path]:
                errors.append("reviewed source does not contain pinned contract: " + path)
    except (OSError, subprocess.CalledProcessError):
        errors.append("reviewed source is unavailable or is not an ancestor; run this release gate in the repository")
    return errors


def main():
    errors, manifest = freshness_errors(ROOT, date.today())
    if manifest is not None:
        errors.extend(source_errors(ROOT, manifest))
    if errors:
        print("handbook freshness check failed:", file=sys.stderr)
        for error in errors:
            print("- " + error, file=sys.stderr)
        print("Review changed contracts and examples before updating docs-review.json; do not auto-restamp.", file=sys.stderr)
        return 1
    print(f"handbook freshness passed: {manifest['release']}, source {manifest['source']}, reviewed {manifest['reviewed']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
