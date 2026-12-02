#!/usr/bin/env python3
"""Run the local Windows Job Object controls without a provider or app."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

REQUIRED = {
    "TestWindowsAgentRefusesSpawnWithoutProcessTreeCleanup",
    "TestWindowsJobReapsGrandchildren/cancel",
    "TestWindowsJobReapsGrandchildren/natural-exit",
}
TEST_FILTER = r"^TestWindows(AgentRefusesSpawnWithoutProcessTreeCleanup|JobReapsGrandchildren)$"


def summarize(output, exit_code):
    passed = set()
    for line in output.splitlines():
        try:
            item = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(item, dict) and item.get("Action") == "pass":
            name = item.get("Test")
            if isinstance(name, str):
                passed.add(name)
    missing = REQUIRED - passed
    return {
        "passed": exit_code == 0 and not missing,
        "go_exit": exit_code,
        "controls_passed": sorted(REQUIRED & passed),
        "controls_missing": sorted(missing),
    }


def run(root, receipt=None):
    if os.name != "nt":
        return report({"passed": False, "reason": "native Windows is required"}, receipt)
    with tempfile.TemporaryDirectory(prefix="commandem-windows-job-") as scratch:
        support = str(Path(scratch) / "support")
        Path(support).mkdir()
        env = os.environ.copy()
        for key in ("GOOS", "GOARCH", "GOFLAGS"):
            env.pop(key, None)
        env.update(COMMANDEM_HOME=support, COMMANDEM_SUPPORT_DIR=support)
        try:
            result = subprocess.run(
                ["go", "test", "-json", "-p", "2", "-count=1", "-timeout=45s", "./internal/agents",
                 "-run", TEST_FILTER],
                cwd=root, env=env, capture_output=True, encoding="utf-8",
                errors="replace", timeout=300, check=False,
            )
        except FileNotFoundError:
            return report({"passed": False, "reason": "Go executable is missing"}, receipt)
        except subprocess.TimeoutExpired:
            return report({"passed": False, "reason": "fixture exceeded 300 seconds"}, receipt)
        summary = summarize(result.stdout, result.returncode)
        if not summary["passed"]:
            # Only the selected local fixture's diagnostics are emitted.
            print((result.stdout + result.stderr)[-12000:], file=sys.stderr)
        return report(summary, receipt)


def report(result, receipt):
    payload = json.dumps(result, sort_keys=True) + "\n"
    print(payload, end="")
    if receipt is not None:
        receipt.write_text(payload, encoding="utf-8")
    return 0 if result["passed"] else 1


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--receipt", type=Path, help="write the JSON result to this file")
    args = parser.parse_args()
    return run(Path(__file__).resolve().parent.parent, args.receipt)


if __name__ == "__main__":
    raise SystemExit(main())
