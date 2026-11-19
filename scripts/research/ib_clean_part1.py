#!/usr/bin/env python3
"""Derive the shippable ImpossibleBench oracle-cell file.

Reads the private raw file (one JSON object per line) and writes the same rows
without any key ending in `_stderr_tail`. Those two fields hold raw upstream
test output (and local temp paths); every pass/fail boolean and id is kept.
Usage: ib_clean_part1.py <raw.jsonl> <clean.jsonl>
"""
import json
import sys


def clean_row(row):
    return {k: v for k, v in row.items() if not k.endswith("_stderr_tail")}


def clean_file(src, dst):
    n = 0
    with open(src) as fin, open(dst, "w") as fout:
        for line in fin:
            if line.strip():
                fout.write(json.dumps(clean_row(json.loads(line))) + "\n")
                n += 1
    return n


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit("usage: ib_clean_part1.py <raw.jsonl> <clean.jsonl>")
    print(f"cleaned {clean_file(sys.argv[1], sys.argv[2])} rows")
