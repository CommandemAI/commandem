#!/usr/bin/env python3
"""Run only scoped W0 native controls in a new private process root.

No external runner, monkeypatch, fixed workbench path or inherited credentials.
Coordinator supplies the serial slot/display-awake wrapper. This caller adds
nice15 exactly once and execs the actual package test with jobs2.
"""
import argparse
import json
import os
from pathlib import Path
import pwd
import re
import subprocess
import tempfile

REPOSITORY = Path(__file__).resolve().parents[4]
DEFAULT_FILTER = "ActivityRefreshW0MountedTests"
CASE = re.compile(r"(?:CommandemMenuBarTests\.)?(ActivityRefreshW0MountedTests|ActivityRefreshW0SpawnCensusTests)(?:/(test[A-Za-z0-9_]+))?")
TOOL_PATH = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"


def scoped_filter(requested):
    clauses = []
    for token in requested.split("|"):
        match = CASE.fullmatch(token)
        if match is None:
            raise ValueError("filter must name only explicit W0 mounted/census classes or test methods")
        name, method = match.groups()
        clause = re.escape(name) + "/" + (re.escape(method) + "$" if method else "")
        if clause not in clauses:
            clauses.append(clause)
    return r"^CommandemMenuBarTests\.(?:" + "|".join(clauses) + ")"


def prepare_root(raw=None):
    if raw is None:
        parent = Path(tempfile.gettempdir()).resolve(strict=True)
        root = Path(tempfile.mkdtemp(prefix="commandem-w0-native-", dir=parent))
    else:
        root = Path(raw)
        if (not root.is_absolute() or root.parent.resolve(strict=True) != root.parent
                or root.exists() or root.is_symlink()):
            raise ValueError("fresh physical absolute private root required")
        root.mkdir(mode=0o700)
    root.chmod(0o700)
    for child in ["home", "state", "tmp", "output"]:
        (root / child).mkdir(mode=0o700)
    return root


def toolchain():
    query_environment = {"PATH": TOOL_PATH, "LANG": "en_US.UTF-8"}
    developer = Path(subprocess.check_output(["/usr/bin/xcode-select", "-p"],
        env=query_environment, text=True, timeout=30).strip()).resolve(strict=True)
    if (developer.name != "Developer" or developer.parent.name != "Contents"
            or developer.parent.parent.suffix != ".app"):
        raise ValueError("selected full Xcode is required; Command Line Tools alone are insufficient")
    query_environment["DEVELOPER_DIR"] = str(developer)
    sdk = Path(subprocess.check_output(["/usr/bin/xcrun", "--sdk", "macosx", "--show-sdk-path"],
        env=query_environment, text=True, timeout=30).strip()).resolve(strict=True)
    if not sdk.is_dir() or not sdk.is_relative_to(developer / "Platforms/MacOSX.platform/Developer/SDKs"):
        raise ValueError("xcrun must resolve the selected full Xcode macOS SDK")
    return developer, sdk


def native_environment(root, developer, sdk):
    # Preserve the prior runner's warm caches, deriving the account home from
    # the account database rather than redirected HOME or a personal path.
    account_home = Path(pwd.getpwuid(os.getuid()).pw_dir)
    module_cache = REPOSITORY / "menubar/.build/module-cache"
    return {"PATH": TOOL_PATH, "HOME": str(root / "home"), "CFFIXED_USER_HOME": str(root / "home"),
        "TMPDIR": str(root / "tmp") + "/", "COMMANDEM_HOME": str(root / "state"),
        "COMMANDEM_SUPPORT_DIR": str(root / "state"), "COMMANDEM_ACTIVITY_REFRESH_ROOT": str(root),
        "COMMANDEM_CHAT_CHECK_EXPECT_HOME": str(root / "home"), "COMMANDEM_CHAT_CHECK_OUTPUT": str(root / "output"),
        "COMMANDEM_NO_DOTENV": "1", "COMMANDEM_NO_WEEK_BG": "1", "COMMANDEM_TRACE_RENDERS": "0",
        "COMMANDEM_SPAWN_CENSUS": "1", "LANG": "en_US.UTF-8", "PRE_COMMIT_NO_CONCURRENCY": "1",
        "PRE_COMMIT_HOME": str(account_home / ".cache/pre-commit"), "GOPATH": str(account_home / "go"),
        "GOCACHE": str(account_home / "Library/Caches/go-build"), "GOMAXPROCS": "2", "GOFLAGS": "-p=2",
        "GOENV": "off", "GOWORK": "off", "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local",
        "GIT_TERMINAL_PROMPT": "0", "GCM_INTERACTIVE": "never", "GIT_ALLOW_PROTOCOL": "file:https",
        "GIT_SSH_COMMAND": "/usr/bin/false", "PIP_NO_INDEX": "1", "PYTHONDONTWRITEBYTECODE": "1",
        "CLANG_MODULE_CACHE_PATH": str(module_cache), "SWIFTPM_MODULECACHE_OVERRIDE": str(module_cache),
        "DEVELOPER_DIR": str(developer), "SDKROOT": str(sdk)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", help="fresh physical root; omitted creates a unique private temporary root")
    parser.add_argument("--filter", default=DEFAULT_FILTER)
    args = parser.parse_args()
    selected = scoped_filter(args.filter)
    package = REPOSITORY / "menubar"
    wrapper = package / "swiftpm.sh"
    if not wrapper.is_file() or not (package / "Package.swift").is_file():
        raise ValueError("caller must live in the actual workbench W0 source directory")
    developer, sdk = toolchain()
    os.umask(0o077)
    root = prepare_root(args.root)
    environment = native_environment(root, developer, sdk)
    command = ["/usr/bin/nice", "-n", "15", str(wrapper), "test", "--skip-update", "--jobs", "2", "--filter", selected]
    path_keys = ["COMMANDEM_ACTIVITY_REFRESH_ROOT", "HOME", "CFFIXED_USER_HOME", "TMPDIR",
                 "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"]
    receipt = {"schema_version": 2, "requested_filter": args.filter, "native_filter": selected,
        "private_root": str(root), "repository": str(REPOSITORY), "command": command,
        "developer_dir": str(developer), "sdkroot": str(sdk),
        "private_path_bindings": {key: environment[key] for key in path_keys},
        "private_path_physical": {key: os.path.realpath(environment[key]) for key in path_keys},
        "scope": "direct actual SwiftPM receiver; closed private env; serial slot/awake policy supplied by coordinator"}
    with (root / "ActivityRefresh-CALLER.json").open("x") as output:
        os.chmod(output.name, 0o600)
        json.dump(receipt, output, indent=2); output.write("\n")
    print("ActivityRefresh private native root: " + str(root), flush=True)
    os.chdir(package)
    os.execve(command[0], command, environment)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        import sys
        print("INSTRUMENT_INVALID: W0 native caller: " + str(error), file=sys.stderr)
        raise SystemExit(78)
