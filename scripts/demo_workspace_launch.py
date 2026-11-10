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


def prepare(root, app_executable, cli):
    target = root / "application/Commandem Demo.app"
    if target.parent.exists() or (root / "bin").exists() or (root / "home/go").exists():
        raise ValueError("demo artifacts already exist; use a fresh seed destination")
    app_executable = app_executable.resolve(strict=True)
    cli = cli.resolve(strict=True)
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
    result = subprocess.run(["/usr/bin/codesign", "--force", "--sign", "-", str(target)],
                            capture_output=True, timeout=30)
    if result.returncode:
        raise ValueError("private demo bundle signing failed; prepared files retained")
    binding = {"schema_version": 1, "bundle_id": bundle_id,
               "cli_sha256": digest(wrapper), "backend_sha256": backend_sha,
               "app_sha256": digest(executable, APP_MAX_BYTES), "scope": "offline seeded local planning; no provider turns",
               "source_app_executable_sha256": digest(app_executable, APP_MAX_BYTES)}
    write_new(root / "DEMO_LAUNCH.json", (json.dumps(binding, indent=2) + "\n").encode())
    materialize_tools(root)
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
