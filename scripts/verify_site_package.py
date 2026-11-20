#!/usr/bin/env python3
"""Compare deployment output with a fresh build of tracked publication inputs.

The caller's output is read only. Build in a private temporary directory and
reject extra files, stale bytes and links; never clean a failed package.
"""
import argparse
from contextlib import contextmanager
from hashlib import sha256
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parent.parent
INPUTS = ("gallery", "examples/plugins", "internal/skill/builtin",
          "scripts/build-gallery.py", "scripts/site_content.py",
          "scripts/site_styles.py", "scripts/site_screenshots.py")
LIMIT_FILES = 4096
LIMIT_BYTES = 512 * 1024 * 1024


def regular_file(path):
    return stat.S_ISREG(path.lstat().st_mode)


def output_inventory(folder):
    if folder.is_symlink() or not folder.is_dir():
        raise ValueError("package directory is missing or linked")
    entries, total = {}, 0
    for parent, directories, files in os.walk(folder, followlinks=False):
        for name in directories:
            if (Path(parent) / name).is_symlink():
                raise ValueError("package contains a linked directory")
        for name in files:
            path = Path(parent) / name
            if not regular_file(path):
                raise ValueError("package contains a linked or special file")
            total += path.stat().st_size
            if len(entries) >= LIMIT_FILES or total > LIMIT_BYTES:
                raise ValueError("package exceeds the file or byte limit")
            digest = sha256()
            with path.open("rb") as stream:
                for block in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(block)
            entries[path.relative_to(folder).as_posix()] = digest.hexdigest()
    return entries


def inventory_errors(expected, actual):
    return (["missing output: " + name for name in sorted(expected.keys() - actual.keys())]
            + ["unexpected output: " + name for name in sorted(actual.keys() - expected.keys())]
            + ["changed output: " + name for name in sorted(expected.keys() & actual.keys())
               if expected[name] != actual[name]])


def copy_tracked_inputs(root, destination):
    result = subprocess.run(["git", "ls-files", "-z", "--", *INPUTS],
                            cwd=root, check=True, capture_output=True, timeout=10)
    names = [os.fsdecode(name) for name in result.stdout.split(b"\0") if name]
    if not names or len(names) > LIMIT_FILES:
        raise ValueError("publication input inventory is empty or too large")
    total = 0
    for name in names:
        relative = Path(name)
        if relative.is_absolute() or ".." in relative.parts:
            raise ValueError("invalid tracked publication input")
        source = root / relative
        if any((root / parent).is_symlink() for parent in (relative, *relative.parents)):
            raise ValueError("publication inputs contain a link")
        if not regular_file(source):
            raise ValueError("publication input is not a regular file")
        total += source.stat().st_size
        if total > LIMIT_BYTES:
            raise ValueError("publication inputs exceed the byte limit")
        target = destination / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, target)


@contextmanager
def isolated_build(root):
    with tempfile.TemporaryDirectory(prefix="commandem-site-package-") as temporary:
        fixture = Path(temporary)
        copy_tracked_inputs(root, fixture)
        output = fixture / "dist"
        output.mkdir()
        binary = fixture / "commandem"
        compiled = subprocess.run(["go", "build", "-o", str(binary), "./cmd/commandem"],
                                  cwd=root, capture_output=True, timeout=120)
        if compiled.returncode:
            raise ValueError("source CLI build failed")
        # Generate both reviewed catalog inputs with the fresh source CLI.
        # The caller's dist may contain stale or merged catalog data.
        for name, args in (
            ("recipes.json", ("recipe", "export", "--json")),
            ("official-plugins.json", ("plugins", "official", "--json")),
        ):
            exported = subprocess.run([str(binary), *args], cwd=root,
                                      capture_output=True, timeout=30)
            if exported.returncode:
                raise ValueError(f"fresh CLI export failed for {name}")
            (output / name).write_bytes(exported.stdout)
        built = subprocess.run([sys.executable, str(fixture / "scripts/build-gallery.py")],
                               cwd=fixture, capture_output=True, timeout=60)
        if built.returncode:
            details = built.stderr.decode(errors="replace").strip().splitlines()
            reason = details[-1][:500] if details else f"exit {built.returncode}"
            raise ValueError(f"isolated website build failed: {reason}")
        yield output


def verify_package(root, output):
    before = output_inventory(output)
    with isolated_build(root) as expected:
        errors = inventory_errors(output_inventory(expected), before)
    if output_inventory(output) != before:
        errors.append("package changed during verification; rebuild and retry")
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=Path, default=ROOT / "dist",
                        help="existing package to inspect without modifying it")
    args = parser.parse_args()
    try:
        errors = verify_package(ROOT, args.dist.absolute())
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        # Native command output may contain environment or account diagnostics.
        # Never print it as part of a publication gate.
        print("site package verification failed: " +
              (str(exc) if isinstance(exc, ValueError) else type(exc).__name__), file=sys.stderr)
        return 1
    if errors:
        print("site package verification failed:", file=sys.stderr)
        for error in errors[:40]:
            print("- " + error, file=sys.stderr)
        if len(errors) > 40:
            print(f"- {len(errors) - 40} additional mismatches", file=sys.stderr)
        return 1
    print("site package verification passed: exact tracked-input build; caller output unchanged")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
