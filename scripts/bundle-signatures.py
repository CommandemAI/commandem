#!/usr/bin/env python3
"""Sign bundle Mach-O files inside out and audit each architecture's signature."""
import argparse
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys


THIN = {bytes.fromhex(m) for m in ("feedface", "cefaedfe", "feedfacf", "cffaedfe")}
FAT = {bytes.fromhex(m) for m in ("cafebabe", "bebafeca", "cafebabf", "bfbafeca")}
CONTAINERS = {".app", ".appex", ".bundle", ".component", ".framework", ".mdimporter",
              ".plugin", ".qlgenerator", ".service", ".xpc"}
CLI = Path("Contents/Helpers/commandem")
SERVER = Path("Contents/Helpers/commandem-server")
IDENTIFIERS = {CLI: "ai.commandem.cli", SERVER: "ai.commandem.server"}


def walk_error(error):
    raise error


def images(bundle):
    for folder, dirs, files in os.walk(bundle / "Contents", onerror=walk_error):
        dirs.sort()
        for name in sorted(files):
            path = Path(folder) / name
            if path.is_symlink() or not path.is_file():
                continue
            with path.open("rb") as stream:
                magic = stream.read(4)
            if magic in THIN or (magic in FAT and "Mach-O" in subprocess.check_output(
                    ["/usr/bin/file", "-b", str(path)], text=True)):
                yield path.relative_to(bundle)


def nested_containers(paths):
    containers = {}
    for path in paths:
        for parent in path.parents:
            if parent.suffix not in CONTAINERS:
                continue
            inner = path.relative_to(parent).parts
            version = ()
            depth = len(parent.parts)
            if parent.suffix == ".framework" and len(inner) > 2 and inner[0] == "Versions":
                version = ("--bundle-version", inner[1])
                depth += 2
            containers[parent, version] = depth
    return sorted(containers, key=lambda item: (-containers[item], item))


def sign(source, stage, identity, dry_run):
    paths = set(images(source))
    if dry_run:
        paths.update(IDENTIFIERS)
    flags = ["codesign", "--force", "--options", "runtime",
             "--timestamp=none" if identity == "-" else "--timestamp", "--sign", identity]
    commands = []
    for path in sorted(paths, key=lambda path: (-len(path.parts), path)):
        identifier = ["--identifier", IDENTIFIERS[path]] if path in IDENTIFIERS else []
        commands.append(flags + identifier + [str(stage / path)])
    for path, version in nested_containers(paths):
        commands.append(flags + list(version) + [str(stage / path)])
    for argv in commands:
        print("+ " + shlex.join(argv), flush=True)
        if not dry_run:
            subprocess.run(argv, check=True)


def verify(bundle, allow_adhoc):
    paths = list(images(bundle))
    if not paths:
        raise ValueError(f"no Mach-O files found in {bundle / 'Contents'}")
    failures = 0
    for path in paths:
        full_path = bundle / path
        archs = subprocess.check_output(["lipo", "-archs", str(full_path)], text=True).split()
        if not archs:
            raise ValueError(f"no Mach-O slices in {path}")
        for arch in archs:
            label = f"{path} ({arch})"
            result = subprocess.run(["codesign", "-dvvv", "--arch", arch, str(full_path)],
                                    capture_output=True, text=True)
            details = result.stderr + result.stdout
            flags = re.search(r"(?m)^CodeDirectory .*flags=0x[0-9a-f]+\(([^)]*)\)", details)
            faults = []
            if result.returncode:
                faults.append("signature details unavailable")
            else:
                if not flags or "runtime" not in {flag.strip() for flag in flags[1].split(",")}:
                    faults.append("hardened runtime flag missing")
                adhoc = allow_adhoc and re.search(r"(?m)^Signature=adhoc$", details)
                if not adhoc and not re.search(r"(?m)^Timestamp=[ \t]*\S", details):
                    faults.append("secure timestamp missing")
            for fault in faults:
                print(f"FAIL  {label}: {fault}")
                failures += 1
    if not failures:
        print(f"PASS  Mach-O signature flags on {len(paths)} files")
    return bool(failures)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    signing = sub.add_parser("sign")
    signing.add_argument("source", type=Path)
    signing.add_argument("stage", type=Path)
    signing.add_argument("--identity", required=True)
    signing.add_argument("--dry-run", action="store_true")
    audit = sub.add_parser("verify")
    audit.add_argument("bundle", type=Path)
    audit.add_argument("--allow-adhoc", action="store_true")
    args = parser.parse_args()
    try:
        if args.action == "sign":
            sign(args.source, args.stage, args.identity, args.dry_run)
            return 0
        return verify(args.bundle, args.allow_adhoc)
    except (OSError, subprocess.CalledProcessError, ValueError) as error:
        print(f"bundle-signatures: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
