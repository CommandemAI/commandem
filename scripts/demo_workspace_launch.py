#!/usr/bin/env python3
"""Prepare and launch a separate DEBUG app against a real seeded workspace.

This neither builds nor installs the app, changes the owner registry, nor
registers URL handlers. Launch is explicit; prepare never launches anything.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import shlex
import shutil
import stat
import subprocess
import sys


APP_MAX_BYTES = 512 * 1024 * 1024


def digest(path, maximum=256 * 1024 * 1024):
    if path.stat().st_size > maximum:
        raise ValueError("artifact exceeds size limit")
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def admitted_root(value):
    root = Path(value)
    if not root.is_absolute() or root.resolve(strict=True) != root:
        raise ValueError("canonical absolute seeded root required")
    if root.stat().st_uid != os.getuid() or root.stat().st_mode & 0o777 != 0o700:
        raise ValueError("owned private seeded root required")
    marker = root / ".commandem-demo-workspace.json"
    if marker.is_symlink() or marker.stat().st_size > 65536:
        raise ValueError("bounded regular seed marker required")
    data = json.loads(marker.read_text())
    if data.get("schema_version") != 1 or data.get("purpose") != "seeded-demo-workspace":
        raise ValueError("seeded workspace marker required")
    return root


def write_new(path, data, mode=0o600):
    with path.open("xb") as out:
        os.chmod(path, mode)
        out.write(data)


def _copy_private_bundle_directory(source, destination, source_root):
    """Materialize only internal aliases through an owned nofollow root FD.

    Source is read-only. Every destination entry is new and physical, with
    private modes; duplicate framework aliases become independent files.
    """
    relative_source = source.relative_to(source_root).parts
    source_root = source_root.resolve(strict=True)
    root_fd = os.open(source_root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    budget = [0]
    def normalize(parts):
        result = []
        for part in parts:
            if part in ("", "."): continue
            if part == "..":
                if not result: raise ValueError("bundle symlink escapes pinned source root")
                result.pop()
            else: result.append(part)
        return tuple(result)
    def opened(parts):
        parts, links = normalize(parts), set()
        while True:
            fd = os.dup(root_fd)
            try:
                restart = None
                for index, name in enumerate(parts):
                    info = os.stat(name, dir_fd=fd, follow_symlinks=False)
                    if info.st_uid != os.getuid(): raise ValueError("bundle source owner refused")
                    if stat.S_ISLNK(info.st_mode):
                        identity = (info.st_dev, info.st_ino)
                        if identity in links or len(links) >= 32:
                            raise ValueError("bundle symlink cycle or alias bound exceeded")
                        links.add(identity)
                        target = Path(os.readlink(name, dir_fd=fd))
                        if target.is_absolute():
                            try: relative = target.relative_to(source_root).parts
                            except ValueError: raise ValueError("bundle symlink escapes pinned source root")
                        else: relative = parts[:index] + target.parts
                        restart = normalize(relative + parts[index + 1:])
                        break
                    if not (stat.S_ISDIR(info.st_mode) or stat.S_ISREG(info.st_mode)):
                        raise ValueError("bundle source is not a regular file or directory")
                    flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
                    if stat.S_ISDIR(info.st_mode): flags |= os.O_DIRECTORY
                    child = os.open(name, flags, dir_fd=fd)
                    current = os.fstat(child)
                    if (current.st_dev, current.st_ino, stat.S_IFMT(current.st_mode)) != (info.st_dev, info.st_ino, stat.S_IFMT(info.st_mode)):
                        os.close(child)
                        raise ValueError("bundle source changed while opening")
                    os.close(fd)
                    fd = child
                if restart is None:
                    result, fd = fd, -1
                    return result
                parts = restart
            finally:
                if fd >= 0: os.close(fd)
    def is_documented_resource_selfalias(parts, identity):
        # CodeEditLanguages 0.1.20 queryURL appends exactly ONE Resources
        # component to Bundle.module.resourceURL (build.sh documents this).
        # Permit only that exact literal selfalias, not arbitrary cycles.
        expected = ("Resources", "CodeEditLanguages_CodeEditLanguages.bundle", "Resources", "Resources")
        if parts != expected: return False
        parent = opened(parts[:-1])
        try:
            parent_info = os.fstat(parent)
            if (parent_info.st_dev, parent_info.st_ino) != identity: return False
            before = os.stat(parts[-1], dir_fd=parent, follow_symlinks=False)
            if before.st_uid != os.getuid() or not stat.S_ISLNK(before.st_mode): return False
            literal_target = os.readlink(parts[-1], dir_fd=parent)
            after = os.stat(parts[-1], dir_fd=parent, follow_symlinks=False)
            def stamp(info):
                return (info.st_dev, info.st_ino, info.st_mode, info.st_mtime_ns, info.st_ctime_ns)
            if stamp(before) != stamp(after): raise ValueError("bundle resource selfalias changed during copy")
            return literal_target == "."
        finally: os.close(parent)

    def copy(parts, target, active):
        budget[0] += 1
        if budget[0] > 5000: raise ValueError("private bundle entry bound exceeded")
        fd = opened(parts)
        try:
            info = os.fstat(fd)
            identity = (info.st_dev, info.st_ino)
            if stat.S_ISDIR(info.st_mode):
                one_level_resources = identity in active and is_documented_resource_selfalias(parts, identity)
                if identity in active and not one_level_resources:
                    raise ValueError("bundle directory alias cycle refused")
                target.mkdir(mode=0o700)
                for name in sorted(os.listdir(fd)):
                    # One finite physical duplicate only. Omitting the exact
                    # selfalias from this duplicate prevents Resources^N.
                    if one_level_resources and name == "Resources": continue
                    copy(parts + (name,), target / name, active | {identity})
                after = os.fstat(fd)
                if (info.st_mtime_ns, info.st_ctime_ns) != (after.st_mtime_ns, after.st_ctime_ns):
                    raise ValueError("bundle source directory changed during copy")
            else:
                mode = 0o700 if info.st_mode & 0o111 else 0o600
                with os.fdopen(os.dup(fd), "rb") as inp, target.open("xb") as out:
                    os.fchmod(out.fileno(), mode)
                    shutil.copyfileobj(inp, out)
                after = os.fstat(fd)
                if (info.st_size, info.st_mtime_ns, info.st_ctime_ns) != (after.st_size, after.st_mtime_ns, after.st_ctime_ns):
                    raise ValueError("bundle source file changed during copy")
        finally: os.close(fd)
    try:
        root_info = os.fstat(root_fd)
        if root_info.st_uid != os.getuid(): raise ValueError("pinned source root owner refused")
        copy(relative_source, destination, set())
    finally: os.close(root_fd)


def _enforce_private_fixture_tree(root):
    """Signing may create new seal files; keep final fixture admission exact."""
    pending, count = [root], 0
    while pending:
        directory = pending.pop()
        for entry in directory.iterdir():
            count += 1
            if count > 5000: raise ValueError("seeded fixture entry bound exceeded")
            info = entry.lstat()
            if info.st_uid != os.getuid() or stat.S_ISLNK(info.st_mode):
                raise ValueError("private fixture ownership or symlink refused")
            if stat.S_ISDIR(info.st_mode):
                os.chmod(entry, 0o700, follow_symlinks=False)
                pending.append(entry)
            elif stat.S_ISREG(info.st_mode) and info.st_nlink == 1:
                os.chmod(entry, 0o700 if info.st_mode & 0o111 else 0o600, follow_symlinks=False)
            else: raise ValueError("private fixture file type or hardlink refused")


def prepare(root, app_executable, cli):
    target = root / "application/Commandem Demo.app"
    if target.parent.exists() or (root / "bin").exists() or (root / "home/go").exists():
        raise ValueError("demo artifacts already exist; use a fresh seed destination")
    app_executable = app_executable.resolve(strict=True)
    cli = cli.resolve(strict=True)
    # The final private-mode pass covers the whole seed. Candidate inputs
    # must remain outside it so preparation never chmods its own sources.
    for candidate in (app_executable, cli):
        if candidate == root or root in candidate.parents:
            raise ValueError("candidate artifacts must be outside the seeded root")
    for p in [app_executable, cli]:
        if not p.is_file() or not os.access(p, os.X_OK):
            raise ValueError("explicit executable artifact required")
    # Debug symbols make the actual app larger than the independent Go CLI.
    # Bound both before creating the destination, rather than treating the
    # already measured 278 MB Debug app as a 256 MiB CLI artifact.
    digest(app_executable, APP_MAX_BYTES)
    digest(cli)
    for relative in ["application", "application/Commandem Demo.app",
                     "application/Commandem Demo.app/Contents",
                     "application/Commandem Demo.app/Contents/MacOS", "bin", "tmp", "home/go", "home/go/bin"]:
        (root / relative).mkdir(mode=0o700, exist_ok=relative == "tmp")
    backend = root / "bin/commandem-core"
    executable = target / "Contents/MacOS/CommandemDemo"
    for source, destination in [(cli, backend), (app_executable, executable)]:
        with source.open("rb") as inp, destination.open("xb") as out:
            os.chmod(destination, 0o700)
            shutil.copyfileobj(inp, out)
    # A candidate .app's executable links its in-bundle frameworks and loads
    # resource bundles. Preserve those alongside the private copied executable;
    # never modify/sign the source bundle or infer the installed application.
    source_contents = app_executable.parent.parent
    if (app_executable.parent.name == "MacOS" and source_contents.name == "Contents"
            and source_contents.parent.suffix == ".app"):
        for name in ("Resources", "Frameworks"):
            source = source_contents / name
            if os.path.lexists(source):
                _copy_private_bundle_directory(source, target / "Contents" / name, source_contents)
    backend_sha = digest(backend)
    wrapper = root / "home/go/bin/commandem"
    template = Path(__file__).with_name("demo_workspace_cli.py").read_text()
    template = template.replace('#!/usr/bin/env python3', f'#!{Path(sys.executable).resolve()} -IBS', 1)
    template = template.replace('"__DEMO_ROOT__"', repr(str(root)))
    template = template.replace("__DEMO_BACKEND_SHA256__", backend_sha)
    write_new(wrapper, template.encode(), 0o700)
    bundle_id = "com.commandem.seeded-demo." + hashlib.sha256(str(root).encode()).hexdigest()[:16]
    info = {"CFBundleExecutable": "CommandemDemo", "CFBundleIdentifier": bundle_id,
            "CFBundleName": "Commandem Demo", "CFBundleDisplayName": "Commandem Demo",
            "CFBundlePackageType": "APPL", "CFBundleVersion": "1",
            "CFBundleShortVersionString": "0.1.0", "LSMinimumSystemVersion": "13.0",
            "NSHighResolutionCapable": True}
    write_new(target / "Contents/Info.plist", plistlib.dumps(info))
    result = subprocess.run(["/usr/bin/codesign", "--force", "--deep", "--sign", "-", str(target)],
                            capture_output=True, timeout=30)
    if result.returncode:
        raise ValueError("private demo bundle signing failed; prepared files retained")
    binding = {"schema_version": 1, "bundle_id": bundle_id,
               "cli_sha256": digest(wrapper), "backend_sha256": backend_sha,
               "app_sha256": digest(executable, APP_MAX_BYTES), "scope": "offline seeded local planning; no provider turns",
               "source_app_executable_sha256": digest(app_executable, APP_MAX_BYTES)}
    write_new(root / "DEMO_LAUNCH.json", (json.dumps(binding, indent=2) + "\n").encode())
    materialize_tools(root)
    _enforce_private_fixture_tree(root)
    verification = subprocess.run(["/usr/bin/codesign", "--verify", "--deep", "--strict", str(target)],
                                  capture_output=True, timeout=30)
    if verification.returncode:
        raise ValueError("private demo bundle verification failed; prepared files retained")
    return binding


def materialize_tools(root):
    tools = root / "tools"
    tools.mkdir(mode=0o700)
    for name in ["demo_workspace.py", "demo_workspace_cli.py", "demo_workspace_launch.py"]:
        write_new(tools / name, Path(__file__).with_name(name).read_bytes())
    command = "#!/bin/sh\nexec " + " ".join(shlex.quote(x) for x in [
        str(Path(sys.executable).resolve()), "-IBS", str(tools / "demo_workspace_launch.py"),
        "launch", "--root", str(root)]) + "\n"
    write_new(root / "Open Harbor Demo.command", command.encode(), 0o700)
    with (root / "README.md").open("a") as readme:
        readme.write("\n## Open the real demo app\n\n"
                     "Open `Open Harbor Demo.command`. It starts the separate Commandem Demo app, "
                     "with the normal product views reading these real local repositories.\n"
                     "Planning, Files and Git are available; provider chat, shell execution, "
                     "credential actions and services are disabled. The owner app is not relaunched.\n"
                     "The demo banner identifies seeded content. Completed seed tasks and history "
                     "are examples, not evidence of agent work or verified outcomes.\n"
                     "Use the copied tools to create a new destination for a fresh walkthrough; "
                     "existing workspaces are never reset or overwritten.\n")


def environment(root, binding):
    return {"HOME": str(root / "home"), "CFFIXED_USER_HOME": str(root / "home"),
            "TMPDIR": str(root / "tmp"), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            "LANG": "en_US.UTF-8", "COMMANDEM_HOME": str(root / "state"),
            "COMMANDEM_SUPPORT_DIR": str(root / "state"), "COMMANDEM_NO_DOTENV": "1",
            "COMMANDEM_NO_WEEK_BG": "1", "CODEX_HOME": str(root / "providers/codex"),
            "CLAUDE_CONFIG_DIR": str(root / "providers/claude"),
            "GEMINI_CLI_HOME": str(root / "providers/gemini"),
            "COMMANDEM_SEEDED_DEMO": "1", "COMMANDEM_SEEDED_DEMO_ROOT": str(root),
            "COMMANDEM_SEEDED_DEMO_CLI_SHA256": binding["cli_sha256"],
            "COMMANDEM_SEEDED_DEMO_BACKEND_SHA256": binding["backend_sha256"]}


def main():
    # The normal app creates locks/caches using its ordinary modes. Restrict
    # only this demo process and its children, including bundle preparation.
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["prepare", "launch", "cli"])
    parser.add_argument("--root", required=True)
    parser.add_argument("--app-executable", type=Path)
    parser.add_argument("--cli", type=Path)
    args, remaining = parser.parse_known_args()
    root = admitted_root(args.root)
    if args.action == "prepare":
        if remaining or not args.app_executable or not args.cli:
            parser.error("prepare requires --app-executable and --cli, without extra arguments")
        print(json.dumps(prepare(root, args.app_executable, args.cli), indent=2))
        return
    if args.app_executable or args.cli:
        parser.error("artifact arguments belong to prepare only")
    binding = json.loads((root / "DEMO_LAUNCH.json").read_text())
    env = environment(root, binding)
    if args.action == "cli":
        if remaining[:1] == ["--"]:
            remaining.pop(0)
        wrapper = root / "home/go/bin/commandem"
        if digest(wrapper) != binding["cli_sha256"]:
            raise ValueError("demo CLI wrapper changed")
        os.chdir(root)
        os.execve(str(wrapper), [str(wrapper), *remaining], env)
    if remaining:
        parser.error("launch accepts no extra app arguments")
    app = root / "application/Commandem Demo.app/Contents/MacOS/CommandemDemo"
    if digest(app, APP_MAX_BYTES) != binding["app_sha256"]:
        raise ValueError("demo app changed")
    os.chdir(root)
    os.execve(str(app), [str(app)], env)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        print(f"Demo workspace refused: {error}", file=sys.stderr)
        sys.exit(78)
