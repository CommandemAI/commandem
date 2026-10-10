#!/usr/bin/env python3
"""Read-only compiled CLI controls over exported synthetic Swift journal rows."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile


def run_control(cli, rows):
    with tempfile.TemporaryDirectory(prefix="notification-metrics-") as directory:
        journal = Path(directory) / "interaction_events.jsonl"
        journal.write_text("".join(json.dumps(row) + "\n" for row in rows))
        journal.chmod(0o600)
        environment = os.environ.copy()
        environment["COMMANDEM_HOME"] = directory
        environment["COMMANDEM_NO_DOTENV"] = "1"
        result = subprocess.run(
            [str(cli), "metrics", "--family", "notification", "--json"],
            env=environment, capture_output=True, text=True, timeout=15, check=True)
        report = json.loads(result.stdout)["metrics"]
        assert report["invalid_rows"] == 0, report
        assert report["expired_rows"] == 0, report
        notifications = report["notifications"]
        return {
            "unique_events": report["unique_events"],
            "opened": notifications["opened"],
            "acted": notifications["acted"],
            "dismiss": notifications["actions"].get("dismiss", 0),
            "submitted": notifications["submitted"],
            "presented": notifications["presented"],
        }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", required=True, type=Path)
    parser.add_argument("--swift-journal", required=True, type=Path)
    parser.add_argument("--receipt", required=True, type=Path)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    raw = args.swift_journal.read_bytes()
    rows = [json.loads(line) for line in raw.splitlines() if line]
    assert len(rows) == 2, "requires the two actual synthetic Swift-written rows"
    by_stage = {row["stage"]: row for row in rows}
    assert set(by_stage) == {"acted", "opened"}
    assert by_stage["acted"]["action_class"] == "dismiss"
    assert by_stage["opened"]["action_class"] == "default"
    assert len({row["notification_id"] for row in rows}) == 1
    assert all(row["privacy_mode"] == "standard" and
               row["family"] == "notification" and
               row["producer"] == "macos_app" and
               row["attempt"] == 3 and row["redaction"] == "content-free"
               for row in rows)
    for forbidden in [b"request-canary", b"notification-response-", b"REFERENCE_CANARY",
                      b"TITLE_CANARY", b"BODY_CANARY"]:
        assert forbidden not in raw, "synthetic route/content canary leaked into journal"

    controls = {}
    for name, selected, expected in [
        ("dismiss_only", [by_stage["acted"]], (1, 0, 1, 1)),
        ("open_only", [by_stage["opened"]], (1, 1, 0, 0)),
        ("both", rows, (2, 1, 1, 1)),
        ("duplicate_dismiss", [by_stage["acted"]] * 2, (1, 0, 1, 1)),
        ("duplicate_open", [by_stage["opened"]] * 2, (1, 1, 0, 0)),
        ("duplicate_both", rows * 2, (2, 1, 1, 1)),
    ]:
        actual = run_control(cli, selected)
        observed = tuple(actual[key] for key in ["unique_events", "opened", "acted", "dismiss"])
        assert observed == expected, (name, observed, expected)
        assert actual["submitted"] == actual["presented"] == 0, actual
        controls[name] = {"verdict": "PASS", **actual}

    receipt = {
        "schema_version": 1,
        "verdict": "PASS",
        "cli_sha256": hashlib.sha256(cli.read_bytes()).hexdigest(),
        "swift_journal_sha256": hashlib.sha256(raw).hexdigest(),
        "controls": controls,
        "os_notification_actions": 0,
        "provider_calls": 0,
        "limit": "Synthetic response rows; no native delivery or banner visibility claim.",
    }
    args.receipt.write_text(json.dumps(receipt, indent=2) + "\n")
    print(json.dumps(receipt, indent=2))


if __name__ == "__main__":
    main()
