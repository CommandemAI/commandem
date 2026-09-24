#!/usr/bin/env python3
"""Copy a REAL participant's downloaded responses file into commandem's
private support directory at mode 0600, keyed by a random id -- design.md's
"Data and reproducibility": "Store raw responses under the private support
directory at mode 0600, keyed by random participant IDs."

This never runs automatically; the coordinator invokes it by hand once per
returned responses_<pid>.json file from runner.html. It refuses to overwrite
an existing file and validates the JSON shape before copying, so a corrupt
or wrong-schema file is rejected rather than silently accepted.

Usage: scripts/receipt_study/collect_responses.py <responses.json>
"""
import json
import os
import secrets
import sys
from pathlib import Path


def support_dir():
    env = os.environ.get("COMMANDEM_HOME") or os.environ.get("POLARIS_HOME")
    if env:
        return Path(env)
    if sys.platform == "darwin":
        return Path.home() / "Library" / "Application Support" / "commandem"
    xdg = os.environ.get("XDG_DATA_HOME")
    if xdg:
        return Path(xdg) / "commandem"
    return Path.home() / ".local" / "share" / "commandem"


def validate_shape(payload):
    required = {"schema_version", "participant_id", "responses", "qualitative"}
    missing = required - set(payload)
    if missing:
        raise ValueError("responses file missing required keys: %s" % missing)
    if not isinstance(payload["responses"], list) or not payload["responses"]:
        raise ValueError("responses file has no scored responses")


def collect(src_path):
    payload = json.loads(src_path.read_text())
    validate_shape(payload)

    dest_dir = support_dir() / "receipt_study" / "responses"
    dest_dir.mkdir(parents=True, exist_ok=True)
    random_id = secrets.token_hex(8)
    dest_path = dest_dir / ("%s.json" % random_id)
    if dest_path.exists():
        raise FileExistsError("collision on random id, retry: %s" % dest_path)

    dest_path.write_text(json.dumps(payload, indent=2) + "\n")
    os.chmod(dest_path, 0o600)
    return dest_path


def main():
    if len(sys.argv) != 2:
        print("usage: collect_responses.py <responses.json>", file=sys.stderr)
        return 2
    dest = collect(Path(sys.argv[1]))
    print("stored %s (mode 0600)" % dest)
    return 0


if __name__ == "__main__":
    sys.exit(main())
