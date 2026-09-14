#!/usr/bin/env python3
"""Reject Mach-O components that require Rosetta; never execute inspected files."""
import argparse
from pathlib import Path
import subprocess
import sys

MACHO = {bytes.fromhex(x) for x in (
    'feedface', 'cefaedfe', 'feedfacf', 'cffaedfe',
    'cafebabe', 'bebafeca', 'cafebabf', 'bfbafeca',
)}


def audit(paths, required='arm64'):
    failures, checked = [], 0
    seen = set()
    for root in map(Path, paths):
        if not root.exists():
            failures.append(f'{root}: missing artifact')
            continue
        files = sorted(root.rglob('*')) if root.is_dir() else [root]
        for path in files:
            if not path.is_file() or path.resolve() in seen:
                continue
            seen.add(path.resolve())
            with path.open('rb') as stream:
                magic = stream.read(4)
            if magic not in MACHO:
                continue  # resources and scripts carry no Mach-O architecture
            checked += 1
            result = subprocess.run(['/usr/bin/lipo', '-archs', str(path)],
                                    capture_output=True, text=True, check=False)
            if result.returncode:
                failures.append(f'{path}: cannot inspect Mach-O architecture')
            elif required not in result.stdout.split():
                failures.append(f'{path}: needs {required}; contains {result.stdout.strip()} (Rosetta dependency)')
    if not checked:
        failures.append('no Mach-O executables found; architecture check cannot pass')
    return checked, failures


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--arch', default='arm64', choices=['arm64', 'x86_64'])
    parser.add_argument('--helpers', type=Path, help='Also inspect installed commandem-* helpers in this directory')
    parser.add_argument('paths', nargs='+', type=Path)
    args = parser.parse_args()
    paths = args.paths
    if args.helpers:
        paths += sorted(args.helpers.glob('commandem-*'))
    checked, failures = audit(paths, args.arch)
    for failure in failures:
        print('architecture FAIL: ' + failure, file=sys.stderr)
    if failures:
        return 1
    print(f'architecture PASS: {checked} Mach-O components support {args.arch}; no translation needed for these artifacts')
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
