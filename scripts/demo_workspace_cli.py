#!/usr/bin/env python3
"""Template for the seeded workspace's real, offline CLI dispatcher.

prepare in demo_workspace_launch.py binds these constants into a private copy.
The underlying CLI supplies all data; a refused action never returns fake JSON.
"""
import hashlib
import os
from pathlib import Path
import sys

BACKEND_SHA256 = "__DEMO_BACKEND_SHA256__"
ROOT = "__DEMO_ROOT__"

# These initial live-demo surfaces need no provider or credential operation.
READ_FLAGS = {
    "stream": {"--interval": 1},
    "status": {"--json": 0},
    "projects": {"--json": 0},
    "project-dashboard": {"--json": 0},
    "activity": {"--json": 0, "--news-json": 0, "--limit": 1},
    "git": {"--json": 0},
    "diff": {"--json": 0, "--staged": 0, "--stat": 0},
    "log": {"--json": 0, "--lines": 1},
    "stats": {"--json": 0},
    "tokens": {"--json": 0, "--archive-only": 0, "--period": 1},
    "inbox": {"--json": 0, "--no-prs": 0},
    "op": {"--json": 0},
    "queue": {"--json": 0, "--receipts": 0},
    "groups": {"--json": 0},
    "reminders": {"--json": 0},
    "version": {"--json": 0},
    "roadmap": {"--json": 0, "--board": 0, "--sort": 1,
                "--set": 1, "--expect-id": 1, "--status": 1,
                "--task-state": 1, "--toggle-task": 1},
    "week": {"--json": 0, "--week": 1, "--commit": 1, "--uncommit": 1},
}
PROJECTS = {"Harbor Desk", "Harbor API", "Harbor Pocket", "Harbor Guide", "Harbor Ops"}


def permitted(args):
    # Closed read-only routes needed by the current seeded Plan and Agents
    # panes. These do not admit install, sign-in, smoke or execution verbs.
    if args and args[0] == "plan":
        return args == ["plan", "--json"]
    if args and args[0] == "setup":
        return args == ["setup", "agents", "--json"]
    if args and args[0] == "queue" and "--period" in args:
        # Overview's bounded read stays in the private demo state; it cannot
        # create a receipt, start a worker or read an owner workspace.
        return args == ["queue", "--receipts", "--json", "--period", "30d", "--all-workspaces"]
    if args and args[0] == "sessions":
        return args == ["sessions", "--view", "--page", "--json", "--agent", "codex",
                        "--account", "default", "--session", "harbor-capture-history",
                        "--limit", "40", "--", "Harbor Desk"]
    if not args or args[0] not in READ_FLAGS:
        return False
    verb, rest = args[0], list(args[1:])
    if verb == "projects" and rest[:1] == ["dashboard"]:
        rest.pop(0)
        verb = "project-dashboard"
    if verb == "op":
        if not rest or rest.pop(0) not in {"ls", "show", "status", "report"}:
            return False
    positionals = []
    while rest:
        word = rest.pop(0)
        if word.startswith("-"):
            # No equals spelling or flag abbreviation can evade the inventory.
            if word not in READ_FLAGS[verb]:
                return False
            if READ_FLAGS[verb][word]:
                if not rest or rest[0].startswith("-"):
                    return False
                value = rest.pop(0)
                if word in {"--commit", "--uncommit"} and not any(
                    value.startswith(p + "@m-") for p in PROJECTS
                ):
                    return False
        else:
            positionals.append(word)
    if verb == "op":
        return len(positionals) <= 1
    if verb == "roadmap" and any(x in args for x in
                                {"--set", "--expect-id", "--status", "--task-state", "--toggle-task"}):
        return len(positionals) == 1 and positionals[0] in PROJECTS
    return len(positionals) <= 1 and all(p in PROJECTS for p in positionals)


def main():
    os.umask(0o077)
    args = sys.argv[1:]
    if not permitted(args):
        print("Demo workspace: this action is unavailable. Use local planning, files and Git; "
              "provider, credential, execution and service actions are disabled.", file=sys.stderr)
        return 78
    root = Path(ROOT)
    backend = root / "bin/commandem-core"
    if (root.resolve() != root or not (root / ".commandem-demo-workspace.json").is_file()
            or backend.is_symlink() or not backend.is_file()
            or backend.stat().st_size > 256 * 1024 * 1024
            or hashlib.sha256(backend.read_bytes()).hexdigest() != BACKEND_SHA256):
        print("Demo workspace: the pinned local CLI is unavailable or changed.", file=sys.stderr)
        return 78
    # Do not inherit the invoking shell's credentials or provider profiles.
    env = {"HOME": str(root / "home"), "CFFIXED_USER_HOME": str(root / "home"),
           "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "en_US.UTF-8",
           "TMPDIR": str(root / "tmp"), "COMMANDEM_HOME": str(root / "state"),
           "COMMANDEM_SUPPORT_DIR": str(root / "state"), "COMMANDEM_NO_DOTENV": "1",
           "COMMANDEM_NO_WEEK_BG": "1", "COMMANDEM_SEEDED_DEMO": "1", "CLAUDE_CONFIG_DIR": str(root / "providers/claude"),
           "CODEX_HOME": str(root / "providers/codex"), "GEMINI_CLI_HOME": str(root / "providers/gemini"),
           "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
           "GIT_TERMINAL_PROMPT": "0"}
    if args[0] == "inbox" and "--no-prs" not in args:
        args.append("--no-prs")
    os.chdir(root)
    os.execve(str(backend), [str(backend), *args], env)


if __name__ == "__main__":
    sys.exit(main())
