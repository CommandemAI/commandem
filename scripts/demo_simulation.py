"""Private simulation admission; not yet wired into the offline-demo launcher.

This is an accident guard for owned fixtures, not a same-UID security sandbox.
All bindings are checked before Popen; callers own a finite wait and cleanup.
"""
import hashlib
import os
from pathlib import Path
import stat
import subprocess

PROVIDERS = ("claude", "codex", "gemini")


def artifact(root, record, prefix, maximum):
    if not isinstance(record, dict) or set(record) != {"path", "sha256"}:
        raise ValueError("exact artifact binding required")
    name, expected = record["path"], record["sha256"]
    if (not isinstance(name, str) or not name.startswith(prefix)
            or any(part in ("", ".", "..") for part in name.split("/"))
            or not isinstance(expected, str) or len(expected) != 64
            or any(c not in "0123456789abcdef" for c in expected)):
        raise ValueError("canonical relative path and digest required")
    path = root / name
    for item in [*reversed(path.parents), path]:
        if item != root and root not in item.parents:
            continue
        info = item.lstat()
        if info.st_uid != os.getuid() or stat.S_ISLNK(info.st_mode):
            raise ValueError("owned nonsymlink artifact required")
        if item != path and (not stat.S_ISDIR(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o700):
            raise ValueError("private artifact directory required")
    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as source:
        info = os.fstat(source.fileno())
        if (not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o700
                or info.st_nlink != 1 or not 0 < info.st_size <= maximum):
            raise ValueError("bounded private executable required")
        if hashlib.file_digest(source, "sha256").hexdigest() != expected:
            raise ValueError("bound executable changed")
    if path.resolve(strict=True) != path:
        raise ValueError("physical artifact path required")
    return path


def admit(root, binding, overrides):
    root = Path(root)
    if not root.is_absolute() or root.resolve(strict=True) != root:
        raise ValueError("physical absolute simulation root required")
    info = root.lstat()
    if (not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid()
            or stat.S_IMODE(info.st_mode) != 0o700):
        raise ValueError("private owned simulation root required")
    if (not isinstance(binding, dict) or set(binding) != {"schema_version", "app", "simulators"}
            or type(binding["schema_version"]) is not int or binding["schema_version"] != 1
            or not isinstance(binding["simulators"], dict)
            or set(binding["simulators"]) != set(PROVIDERS)):
        raise ValueError("exact simulation binding required")
    keys = {"COMMANDEM_" + name.upper() + "_BIN" for name in PROVIDERS}
    if set(overrides) != keys:
        raise ValueError("all three explicit simulator overrides required")
    app = artifact(root, binding["app"], "application/", 512 * 1024 * 1024)
    resolved = {}
    for name in PROVIDERS:
        record = binding["simulators"][name]
        if not isinstance(record, dict) or record.get("path") != "simulators/" + name:
            raise ValueError("fixed simulator location required")
        path = artifact(root, record, "simulators/", 1024 * 1024)
        key = "COMMANDEM_" + name.upper() + "_BIN"
        if overrides[key] != str(path):
            raise ValueError("simulator override does not match bound executable")
        resolved[key] = str(path)
    return app, {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": str(root / "home"), **resolved}


def start(root, binding, overrides):
    """Refuse before even app launch if any simulator binding is invalid."""
    app, env = admit(root, binding, overrides)
    return subprocess.Popen([str(app)], cwd=root, env=env,
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, start_new_session=True)


def cli_source(root, backend_sha256, manifest_sha256):
    """Generate the separate replay wrapper, retaining the offline allowlist."""
    for pin in (backend_sha256, manifest_sha256):
        if not isinstance(pin, str) or len(pin) != 64 or any(c not in "0123456789abcdef" for c in pin):
            raise ValueError("exact CLI/manifest pins required")
    template = Path(__file__).with_name("demo_workspace_cli.py").read_text()
    template = template.replace('ROOT = "__DEMO_ROOT__"', 'ROOT = ' + repr(str(root)))
    template = template.replace("__DEMO_BACKEND_SHA256__", backend_sha256)
    template = template.replace('SIMULATION_SHA256 = ""', 'SIMULATION_SHA256 = ' + repr(manifest_sha256), 1)
    program = "#!" + os.sys.executable + " -IBS\n" + Path(__file__).read_text() + "\n" + template
    compile(program, "harbor-simulation-cli", "exec")
    return program.encode()
