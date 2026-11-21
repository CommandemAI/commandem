#!/usr/bin/env python3
"""Check every bundled Mach-O slice without resolving against the build host."""
import argparse
from dataclasses import dataclass
import os
from pathlib import Path
import plistlib
import re
import subprocess
import sys


MACHO_MAGICS = {bytes.fromhex(value) for value in (
    "feedface", "cefaedfe", "feedfacf", "cffaedfe",
    "cafebabe", "bebafeca", "cafebabf", "bfbafeca",
)}
DEPENDENCY_COMMANDS = {
    "LC_LOAD_DYLIB", "LC_LOAD_WEAK_DYLIB", "LC_REEXPORT_DYLIB",
    "LC_LAZY_LOAD_DYLIB", "LC_LOAD_UPWARD_DYLIB", "LC_LOAD_DYLINKER",
}


@dataclass(frozen=True)
class Image:
    executable: bool
    rpaths: tuple
    dependencies: tuple


def tool(*args):
    result = subprocess.run(args, capture_output=True, text=True, check=True)
    return result.stdout


def inspect(path, arch):
    output = tool("otool", "-arch", arch, "-l", path)
    commands = re.split(r"(?m)^Load command [0-9]+\n", output)[1:]
    if not commands:
        raise ValueError(f"no load command inventory for {path} ({arch})")
    executable, rpaths, dependencies = False, [], []
    for block in commands:
        command = re.search(r"(?m)^\s*cmd (LC_\w+)\s*$", block)
        if not command:
            raise ValueError(f"malformed load command in {path} ({arch})")
        command = command[1]
        executable |= command in {"LC_MAIN", "LC_UNIXTHREAD"}
        if command == "LC_RPATH" or command in DEPENDENCY_COMMANDS:
            field = "path" if command == "LC_RPATH" else "name"
            value = re.search(rf"(?m)^\s*{field} (.+) \(offset [0-9]+\)\s*$", block)
            if not value:
                raise ValueError(f"missing {field} for {command} in {path} ({arch})")
            (rpaths if command == "LC_RPATH" else dependencies).append(value[1])
    return Image(executable, tuple(rpaths), tuple(dependencies))


def inventory(bundle):
    images = {}
    for path in sorted((bundle / "Contents").rglob("*")):
        if path.is_symlink() or not path.is_file():
            continue
        with path.open("rb") as stream:
            if stream.read(4) not in MACHO_MAGICS:
                continue
        archs = tool("lipo", "-archs", path).split()
        if not archs:
            raise ValueError(f"no Mach-O slices in {path}")
        images[path] = {arch: inspect(path, arch) for arch in archs}
    return images


def system_path(path):
    normalized = os.path.normpath(path)
    return normalized.startswith(("/usr/lib/", "/System/")) or normalized in {"/System", "/usr/lib"}


def expand(path, loader, executable):
    for prefix, parent in (("@loader_path", loader.parent), ("@executable_path", executable.parent)):
        if path == prefix or path.startswith(prefix + "/"):
            return (parent / path[len(prefix):].lstrip("/")).resolve()
    return None


def check(bundle, images):
    with (bundle / "Contents/Info.plist").open("rb") as stream:
        name = plistlib.load(stream)["CFBundleExecutable"]
    main = bundle / "Contents/MacOS" / name
    if main not in images or not all(image.executable for image in images[main].values()):
        raise ValueError("the main app executable is not a recognized Mach-O entry point")
    faults = set()
    covered, visited = set(), set()

    def walk(path, arch, executable, inherited):
        image = images[path][arch]
        covered.add((path, arch))
        label = f"{path.relative_to(bundle)} ({arch})"
        search = []
        for entry in image.rpaths:
            directory = expand(entry, path, executable)
            if directory is not None and directory.is_relative_to(bundle):
                search.append(directory)
            elif not system_path(entry):
                faults.add(f"{label}: run path escapes the bundle: {entry}")
        search = tuple(dict.fromkeys((*search, *inherited)))
        state = (path, arch, executable, search)
        if state in visited:
            return
        visited.add(state)
        for dependency in image.dependencies:
            if system_path(dependency):
                continue
            if dependency.startswith("@rpath/"):
                candidates = [(directory / dependency.removeprefix("@rpath/")).resolve()
                              for directory in search]
            else:
                candidates = [expand(dependency, path, executable)]
            if any(candidate is not None and not candidate.is_relative_to(bundle) for candidate in candidates):
                faults.add(f"{label}: dependency escapes the bundle: {dependency}")
                continue
            target = next((candidate for candidate in candidates
                           if candidate is not None and candidate.is_file()), None)
            if target not in images or arch not in images[target]:
                faults.add(f"{label}: dependency does not resolve inside the bundle: {dependency}")
            else:
                walk(target, arch, executable, search)

    for path, slices in images.items():
        for arch, image in slices.items():
            if image.executable:
                walk(path, arch, path, ())
    # Also check code reached only by dlopen and framework slices not used by
    # the main executable, resolving those against the containing app.
    for path, slices in images.items():
        for arch in slices:
            if (path, arch) not in covered:
                directories = (expand(entry, main, main)
                               for entry in next(iter(images[main].values())).rpaths)
                walk(path, arch, main, tuple(d for d in directories if d and d.is_relative_to(bundle)))
    return sorted(faults)


def embed_swift(bundle, identity):
    images = inventory(bundle)
    if not images:
        raise ValueError("no Mach-O images to scan for Swift runtimes")
    frameworks = bundle / "Contents/Frameworks"
    compiler_root = Path(tool("xcrun", "--find", "swift-stdlib-tool").strip()).parent.parent
    scan = ["--platform", "macosx"]
    for path in images:
        scan.extend(("--scan-executable", path))
    libraries = tool("xcrun", "swift-stdlib-tool", "--print", *scan).splitlines()
    names = {Path(line).name for line in libraries if line.strip()}
    for path, slices in images.items():
        rpaths = {rpath for image in slices.values() for rpath in image.rpaths}
        for rpath in sorted(rpaths):
            directory = Path(rpath)
            if (directory.parent.parent == compiler_root / "lib"
                    and directory.parent.name.startswith("swift")
                    and directory.name == "macosx"):
                tool("install_name_tool", "-delete_rpath", rpath, path)
        bundle_rpath = "@executable_path/" + os.path.relpath(frameworks, path.parent)
        if bundle_rpath not in rpaths and any(
            image.executable and any(dep.removeprefix("@rpath/") in names
                                     for dep in image.dependencies if dep.startswith("@rpath/"))
            for image in slices.values()
        ):
            tool("install_name_tool", "-add_rpath", bundle_rpath, path)
    if not names:
        return
    tool("xcrun", "swift-stdlib-tool", "--copy", "--destination", frameworks, *scan)
    for name in sorted(names):
        library = frameworks / name
        if not name.startswith("libswift") or not name.endswith(".dylib") or not library.is_file():
            raise ValueError(f"Swift runtime was not copied as expected: {name}")
        tool("codesign", "--force", "--timestamp=none", "--sign", identity, library)
        print(f"embedded Swift runtime: {name}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("bundle", type=Path)
    parser.add_argument("--embed-swift", metavar="SIGNING_IDENTITY",
                        help="copy and sign the selected toolchain's Swift runtimes before checking")
    args = parser.parse_args()
    bundle = args.bundle.resolve()
    try:
        if args.embed_swift is not None:
            embed_swift(bundle, args.embed_swift)
        images = inventory(bundle)
        errors = check(bundle, images)
    except subprocess.CalledProcessError as err:
        errors = [f"{err}: {err.stderr.strip()}"]
    except (OSError, ValueError, KeyError) as err:
        errors = [str(err)]
    if errors:
        for err in errors:
            print(f"bundle linkage: {err}", file=sys.stderr)
        return 1
    print(f"bundle linkage PASS: {len(images)} Mach-O images")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
