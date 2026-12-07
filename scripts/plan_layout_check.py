#!/usr/bin/env python3
"""Assert the Plan pane's real-window layout from an Accessibility frame dump (axframes dump).

Trigger: the capstone demo frames (2026-12-06) showed the Plan Resources/Accounts strip drawn over the
window toolbar at 1024pt. Measured in the VM: the Plan header at y=8 with the window top at y=30, the
Resources row at y=46 inside the toolbar band (30-70), the operation footer at y=809 below the window
bottom (710). This reads the same dump and fails on any of those, so a layout regression is red.

    plan_layout_check.py DUMP.txt          exit 0 pass, 1 fail, 2 instrument invalid
"""
import re
import sys

FRAME = re.compile(r"frame=(-?\d+),(-?\d+),(-?\d+),(-?\d+)")


def frames(path):
    rows = []
    for line in open(path, errors="replace"):
        m = FRAME.search(line)
        if m:
            rows.append((line.rstrip("\n"), tuple(int(x) for x in m.groups())))
    return rows


def first(rows, pred):
    for line, f in rows:
        if pred(line):
            return line, f
    return None


def main(path):
    rows = frames(path)
    win = first(rows, lambda l: l.startswith("[AXWindow]"))
    tool = first(rows, lambda l: l.lstrip().startswith("[AXToolbar]"))
    search = first(rows, lambda l: "id=plan.header.search" in l)
    resources = first(rows, lambda l: "[AXStaticText]" in l and "val=Resources " in l + " ")
    footer = first(rows, lambda l: "id=operation.preview" in l)
    missing = [n for n, v in (("window", win), ("toolbar", tool), ("plan.header.search", search), ("Resources strip", resources)) if v is None]
    if missing:
        print("INSTRUMENT_INVALID: not in the dump: " + ", ".join(missing))
        return 2
    wx, wy, ww, wh = win[1]
    tx, ty, tw, th = tool[1]
    toolbar_bottom = ty + th
    fails = []
    if search[1][1] < toolbar_bottom:
        fails.append(f"header search top y={search[1][1]} is above the toolbar bottom y={toolbar_bottom} (window top y={wy})")
    if resources[1][1] < toolbar_bottom:
        fails.append(f"Resources strip y={resources[1][1]} overlaps the toolbar band y={ty}..{toolbar_bottom}")
    if footer and footer[1][1] + footer[1][3] > wy + wh:
        fails.append(f"operation footer bottom y={footer[1][1] + footer[1][3]} is below the window bottom y={wy + wh}")
    for f in fails:
        print("FAIL: " + f)
    print("PASS" if not fails else f"{len(fails)} failure(s)")
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
