#!/usr/bin/env python3
"""Template for the seeded workspace's real, offline CLI dispatcher.

prepare in demo_workspace_launch.py binds these constants into a private copy.
The underlying CLI supplies all data; a refused action never returns fake JSON.
"""
import hashlib
import json
import stat
import re
import os
from pathlib import Path
import sys

BACKEND_SHA256 = "__DEMO_BACKEND_SHA256__"
ROOT = "__DEMO_ROOT__"
SIMULATION_SHA256 = ""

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


def permitted(args, *, simulation=False):
    if simulation:
        if args == ["announce", "name", "ls", "--json"]:
            return True
        if (len(args) == 7 and args[:4] == ["announce", "name", "ensure", "Harbor Desk"]
                and args[4] in ("claude", "codex", "gemini") and args[6] == "--json"
                and (args[5] == "Harbor Desk" or args[5].startswith("Harbor Desk\x01"))
                and len(args[5].encode()) <= 4096
                and all(ord(c) >= 32 or c == "\x01" for c in args[5]) and "\x7f" not in args[5]):
            return True
        if (len(args) == 6 and args[:2] == ["chat", "--agent"]
                and args[2] in ("claude", "codex", "gemini")
                and args[3:] == ["--mode", "default", "Harbor Desk"]):
            return True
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


def simulation_environment(root, env, args):
    # This branch exists only in the separately generated, pinned simulation
    # wrapper. The ordinary offline wrapper never admits chat or name writes.
    if (os.environ.get("COMMANDEM_SEEDED_DEMO_SIMULATION") != "1"
            or os.environ.get("COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256") != SIMULATION_SHA256):
        raise ValueError("exact simulation selection required")
    path = root / "SIMULATION.json"
    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(stream.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1
                or stat.S_IMODE(info.st_mode) != 0o600 or not 0 < info.st_size <= 65536):
            raise ValueError("private bounded simulation binding required")
        packet = stream.read(65537)
    if hashlib.sha256(packet).hexdigest() != SIMULATION_SHA256:
        raise ValueError("simulation binding changed")
    binding = json.loads(packet)
    overrides = {"COMMANDEM_" + p.upper() + "_BIN": os.environ.get("COMMANDEM_" + p.upper() + "_BIN")
                 for p in ("claude", "codex", "gemini")}
    if args[0] in ("chat", "announce"):
        admit(root, binding, overrides)  # Embedded from the pinned admission source.
    state = root / "projects/harbor-desk/.simulation/state"
    for path in (root / "projects/harbor-desk/.simulation", state, state / "projects"):
        info = path.lstat()
        if (path.resolve(strict=True) != path or not stat.S_ISDIR(info.st_mode)
                or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700):
            raise ValueError("private workspace simulation state required")
    env.update({"COMMANDEM_HOME": str(state), "COMMANDEM_SUPPORT_DIR": str(state),
                "COMMANDEM_SEEDED_DEMO_ROOT": str(root), "COMMANDEM_SEEDED_DEMO_SIMULATION": "1",
                "COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256": SIMULATION_SHA256, **overrides})
    if args[0] == "chat":
        agent = args[2]
        key = os.environ.get("COMMANDEM_CHAT_PREFERENCE_KEY", "")
        address = os.environ.get("COMMANDEM_CHAT_ADDRESS", "")
        if (os.environ.get("COMMANDEM_CHAT_AGENT") != agent
                or os.environ.get("COMMANDEM_CHAT_PROJECT") != "Harbor Desk"
                or re.fullmatch(re.escape(agent) + r"@[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}", address) is None
                or (key != "Harbor Desk" and not key.startswith("Harbor Desk\x01"))
                or len(key.encode()) > 4096 or any(ord(c) < 32 and c != "\x01" or c == "\x7f" for c in key)):
            raise ValueError("actual inherited Harbor chat identity required")
        for key in ("COMMANDEM_CHAT_AGENT", "COMMANDEM_CHAT_ADDRESS", "COMMANDEM_CHAT_PROJECT",
                    "COMMANDEM_CHAT_PREFERENCE_KEY", "COMMANDEM_CHAT_APPROVE",
                    "COMMANDEM_APPROVAL_CONVERSATION", "COMMANDEM_CHAT_HISTORY_DISPLAY", "COMMANDEM_CHAT_ROLE"):
            if key in os.environ:
                env[key] = os.environ[key]
        env["COMMANDEM_CHAT_NO_SEED"] = "1"
    return env


def main():
    os.umask(0o077)
    args = sys.argv[1:]
    if not permitted(args, simulation=bool(SIMULATION_SHA256)):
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
    if SIMULATION_SHA256:
        try:
            env = simulation_environment(root, env, args)
        except (OSError, ValueError, KeyError) as error:
            print("Demo simulation refused: " + str(error), file=sys.stderr)
            return 78
    if args[0] == "inbox" and "--no-prs" not in args:
        args.append("--no-prs")
    os.chdir(root)
    os.execve(str(backend), [str(backend), *args], env)


if __name__ == "__main__":
    sys.exit(main())
