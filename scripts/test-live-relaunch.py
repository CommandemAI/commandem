#!/usr/bin/env python3
"""Dedicated hermetic merge gate; zero-selected or skipped runtime tests refuse."""
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
SOURCE = ROOT / "menubar/Tests/CommandemMenuBarTests/LiveChatRelaunchRuntimeTests.swift"


def admitted(output, expected, code):
    passed = set(re.findall(r"LiveChatRelaunchRuntimeTests (test\w+)\]' passed", output))
    return code == 0 and bool(expected) and passed == expected and "skipped" not in output.lower()


def main():
    expected = set(re.findall(r"func (test\w+)\(", SOURCE.read_text()))
    env = dict(os.environ, COMMANDEM_LIVE_RELAUNCH_TEST="1", COMMANDEM_STARTUP_HISTORY_TEST="1")
    child = subprocess.Popen([str(ROOT / "menubar/swiftpm.sh"), "test", "--jobs", "2",
                              "--filter", "LiveChatRelaunchRuntimeTests"],
                             cwd=ROOT / "menubar", env=env, stdout=subprocess.PIPE,
                             stderr=subprocess.STDOUT, text=True)
    lines = []
    for line in child.stdout:
        print(line, end="", flush=True)
        lines.append(line)
    code = child.wait()
    if not admitted("".join(lines), expected, code):
        print("Relaunch gate refused: every runtime method must pass, none skipped.", file=sys.stderr)
        return 1
    print(f"Relaunch merge gate: {len(expected)} methods passed without skips.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
