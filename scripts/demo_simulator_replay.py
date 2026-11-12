"""Generate sealed stdio replay programs; no network/model implementation."""
import hashlib
import fcntl
import json
import os
from pathlib import Path
import stat
import subprocess
import re
import sys


NOTES = {
    "announce-plan": ("claude", "@harbor-build", "Check Harbor Desk's local checkout rule: allow available equipment and refuse an overdue borrower. Keep it offline."),
    "check-and-announce-build": ("codex", "@harbor-review", "Local fixture check passed: 2 tests, 0 failures (python3 -I checks.py). Please review those two cases; production integration is unverified."),
    "announce-review": ("gemini", "@harbor-plan", "The fixture covers available stock and an overdue borrower. Keep the broader checkout flow marked unverified.")
}


def pinned_file(path, expected, executable=False):
    path = Path(path)
    if not path.is_absolute() or path.resolve(strict=True) != path:
        raise ValueError("physical action artifact required")
    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(stream.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1
                or not 0 < info.st_size <= (268435456 if executable else 65536)
                or stat.S_IMODE(info.st_mode) not in ((0o700,) if executable else (0o600, 0o700))
                or hashlib.file_digest(stream, "sha256").hexdigest() != expected):
            raise ValueError("bound action artifact changed or unsafe")
    return path


def source(provider, steps, workspace, *, operations=None):
    if provider not in ("claude", "codex", "gemini") or not 1 <= len(steps) <= 8:
        raise ValueError("fixed provider and bounded replay required")
    for step in steps:
        if (set(step) not in ({"input", "reply"}, {"input", "reply", "action"})
                or any(not isinstance(step[k], str) or not 1 <= len(step[k].encode()) <= 8192 for k in ("input", "reply"))):
            raise ValueError("bounded input/reply replay required")
        if "action" in step and (step["action"] not in NOTES or NOTES[step["action"]][0] != provider):
            raise ValueError("fixed provider action required")
    if any("action" in step for step in steps):
        if (not isinstance(operations, dict) or set(operations) != {"cli", "checks"}
                or not isinstance(operations["cli"], dict) or set(operations["cli"]) != {"path", "sha256"}
                or not isinstance(operations["checks"], dict) or set(operations["checks"]) != {"checks.py", "harbor.py"}):
            raise ValueError("pinned CLI and local check operations required")
        pinned_file(operations["cli"]["path"], operations["cli"]["sha256"], executable=True)
        for name, digest in operations["checks"].items():
            pinned_file(Path(workspace) / name, digest)
    workspace = Path(workspace)
    if not workspace.is_absolute() or workspace.resolve(strict=True) != workspace:
        raise ValueError("physical replay workspace required")
    template = Path(__file__).read_text().rsplit("\n# REPLAY_ENTRY\n", 1)[0]
    config = {"provider": provider, "steps": steps, "workspace": str(workspace), "operations": operations}
    program = '#!' + sys.executable + ' -I\n' + template + '\nrun(' + repr(config) + ')\n'
    compile(program, 'harbor-simulator', 'exec')
    return program.encode()


def run(config):
    provider = config["provider"]
    workspace = Path(config["workspace"])
    if Path.cwd().resolve() != workspace:
        raise SystemExit(64)
    session = "harbor-sim-" + provider
    phase, index = 0, 0

    def send(value):
        print(json.dumps(value, ensure_ascii=False), flush=True)

    def reject():
        print("Harbor simulator refused unexpected protocol/input; no model was called.", file=sys.stderr)
        raise SystemExit(64)

    def text(blocks):
        if isinstance(blocks, str):
            return blocks
        if not isinstance(blocks, list) or not blocks:
            reject()
        pieces = []
        for block in blocks:
            if not isinstance(block, dict) or block.get("type") != "text" or not isinstance(block.get("text"), str):
                reject()
            pieces.append(block["text"])
        return "\n".join(pieces)

    def directory():
        directory = workspace / ".simulation"
        if not directory.exists():
            directory.mkdir(mode=0o700)
        info = directory.lstat()
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700:
            reject()
        return directory

    configuration_pin = hashlib.sha256(json.dumps(config, sort_keys=True).encode()).hexdigest()

    def record(kind, value):
        path = directory() / (provider + "-" + kind + ".jsonl")
        fd = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
        with os.fdopen(fd, "a") as output:
            info = os.fstat(output.fileno())
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1 or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > 65536:
                reject()
            output.write(json.dumps(value) + "\n")
            output.flush()
            os.fsync(output.fileno())

    def act(action):
        operations = config["operations"]
        evidence = {"action": action, "step": index, "outcome": "refused"}
        try:
            # Recheck before use; the outer app/proxy manifest also pins the replay.
            cli = pinned_file(operations["cli"]["path"], operations["cli"]["sha256"], executable=True)
            address = os.environ.get("COMMANDEM_CHAT_ADDRESS", "")
            if (os.environ.get("COMMANDEM_CHAT_AGENT") != provider
                    or re.fullmatch(re.escape(provider) + r"@[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}", address) is None
                    or os.environ.get("COMMANDEM_CHAT_PROJECT") != "Harbor Desk"
                    or not os.environ.get("COMMANDEM_CHAT_PREFERENCE_KEY")):
                raise ValueError("actual inherited chat identity required")
            if action == "check-and-announce-build":
                for name, digest in operations["checks"].items():
                    pinned_file(workspace / name, digest)
                check = subprocess.run([sys.executable, "-I", str(workspace / "checks.py"), "-v"],
                    cwd=workspace, stdin=subprocess.DEVNULL, capture_output=True, timeout=10)
                output = (check.stdout + check.stderr).decode("utf-8", errors="replace")
                evidence.update(check_exit=check.returncode, check_output=output[:16384])
                if (check.returncode != 0 or len(output) > 16384
                        or "test_healthy" not in output or "test_opposite" not in output
                        or re.search(r"Ran 2 tests in [0-9.]+s\s+OK\s*$", output) is None):
                    evidence["outcome"] = "check_failed"
                    raise ValueError("local fixture check refused")
            _, target, note = NOTES[action]
            result = subprocess.run([str(cli), "announce", "--to", target, "--yes", "--", "Harbor Desk", note],
                cwd=workspace, stdin=subprocess.DEVNULL, capture_output=True, timeout=10)
            evidence.update(announce_exit=result.returncode,
                            announce_output=(result.stdout + result.stderr).decode("utf-8", errors="replace")[:8192])
            if result.returncode != 0:
                raise ValueError("local note staging refused")
            evidence["outcome"] = "staged"  # Watcher delivery is a separate real receipt.
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            record("actions", evidence)
            print("Harbor simulator action refused: " + str(error), file=sys.stderr)
            raise SystemExit(64)
        record("actions", evidence)

    def received(value):
        nonlocal index
        if index >= len(config["steps"]) or config["steps"][index]["input"] not in value:
            reject()
        record("received", {"step": index, "configuration_sha256": configuration_pin, "bytes": len(value.encode()),
                            "input_sha256": hashlib.sha256(value.encode()).hexdigest(),
                            "process_id": os.getpid(), "session": session})
        step = config["steps"][index]
        if "action" in step:
            act(step["action"])
        # Consume the fixed action once before returning its protocol success.
        # A crash with an uncompleted input instead refuses the next process.
        record("completed", {"step": index, "configuration_sha256": configuration_pin,
                             "input_sha256": hashlib.sha256(value.encode()).hexdigest()})
        index += 1
        return step["reply"]

    if sys.argv[1:] == ["--version"]:
        print("Harbor " + provider + " simulator 1.0.0 (no model)")
        return
    def journal(kind):
        path = directory() / (provider + "-" + kind + ".jsonl")
        try:
            fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
        except FileNotFoundError:
            return []
        with os.fdopen(fd, "rb") as stream:
            info = os.fstat(stream.fileno())
            if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1
                    or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > 65536):
                reject()
            packet = stream.read(65537)
        try:
            rows = [json.loads(line) for line in packet.splitlines()]
        except (ValueError, UnicodeError):
            reject()
        if len(rows) > len(config["steps"]):
            reject()
        for ordinal, row in enumerate(rows):
            if (not isinstance(row, dict) or row.get("step") != ordinal
                    or row.get("configuration_sha256") != configuration_pin):
                reject()
        return rows

    lock_path = directory() / (provider + "-replay.lock")
    lock_fd = os.open(lock_path, os.O_WRONLY | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    lock_info = os.fstat(lock_fd)
    if (not stat.S_ISREG(lock_info.st_mode) or lock_info.st_uid != os.getuid() or lock_info.st_nlink != 1
            or stat.S_IMODE(lock_info.st_mode) != 0o600 or lock_info.st_size != 0):
        reject()
    try:
        fcntl.flock(lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        reject()
    completed, received_before = journal("completed"), journal("received")
    if (len(completed) != len(received_before)
            or any(a.get("input_sha256") != b.get("input_sha256") for a, b in zip(completed, received_before))):
        reject()  # Unknown prior action/response is not a retry authority.
    index = len(completed)
    initial_index = index
    if provider == "claude":
        send({"type": "system", "subtype": "init", "session_id": session, "tools": [], "model": "simulated"})
    for _ in range(64):
        raw = sys.stdin.buffer.readline(65537)
        if not raw:
            if index == initial_index:
                reject()
            return
        if len(raw) > 65536:
            reject()
        try:
            message = json.loads(raw)
        except (ValueError, UnicodeError):
            reject()
        if not isinstance(message, dict):
            reject()
        if provider == "claude":
            if message.get("type") != "user" or not isinstance(message.get("message"), dict):
                reject()
            reply = received(text(message["message"].get("content")))
            send({"type": "assistant", "session_id": session, "message": {"id": "harbor-message-" + str(index), "role": "assistant", "content": [{"type": "text", "text": reply}]}})
            send({"type": "result", "subtype": "success", "is_error": False, "session_id": session, "result": reply})
            continue
        method, params = message.get("method"), message.get("params", {})
        if not isinstance(params, dict):
            reject()
        request_id = message.get("id")
        def response(value):
            if request_id is None:
                reject()
            value = {"id": request_id, "result": value}
            if provider == "gemini":
                value["jsonrpc"] = "2.0"
            send(value)
        if method == "initialize" and phase == 0:
            phase = 1
            response({"userAgent": "Harbor simulator"} if provider == "codex" else {
                "protocolVersion": 1, "agentInfo": {"name": "Harbor simulator", "version": "1.0.0"},
                "agentCapabilities": {"loadSession": True}})
        elif provider == "codex" and method == "initialized" and phase == 1:
            phase = 2
        elif provider == "codex" and method in ("thread/start", "thread/resume") and phase == 2:
            if method == "thread/resume" and params.get("threadId") != session:
                reject()
            phase = 3
            response({"thread": {"id": session}})
        elif provider == "codex" and method == "turn/start" and phase == 3 and params.get("threadId") == session:
            reply = received(text(params.get("input")))
            turn = "harbor-turn-" + str(index)
            response({"turn": {"id": turn}})
            send({"method": "item/completed", "params": {"threadId": session, "turnId": turn,
                 "item": {"type": "agentMessage", "id": "harbor-answer-" + str(index), "text": reply}}})
            send({"method": "turn/completed", "params": {"threadId": session, "turn": {"id": turn, "status": "completed"}}})
        elif provider == "gemini" and method in ("session/new", "session/load") and phase == 1:
            if method == "session/load" and params.get("sessionId") != session:
                reject()
            phase = 2
            response({"sessionId": session})
            send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": session,
                 "update": {"sessionUpdate": "available_commands_update", "availableCommands": []}}})
        elif provider == "gemini" and method == "session/prompt" and phase == 2 and params.get("sessionId") == session:
            reply = received(text(params.get("prompt")))
            send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": session,
                 "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": reply}}}})
            response({"stopReason": "end_turn"})
        else:
            reject()
    reject()


# REPLAY_ENTRY
if __name__ == "__main__":
    raise SystemExit("Generate an owned replay executable; this module is not a provider CLI.")
