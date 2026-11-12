"""Generate sealed stdio replay programs; no network/model implementation."""
import hashlib
import json
import os
from pathlib import Path
import stat
import sys


def source(provider, steps, workspace):
    if provider not in ("claude", "codex", "gemini") or not 1 <= len(steps) <= 8:
        raise ValueError("fixed provider and bounded replay required")
    for step in steps:
        if set(step) != {"input", "reply"} or any(not isinstance(v, str) or not 1 <= len(v.encode()) <= 8192 for v in step.values()):
            raise ValueError("bounded input/reply replay required")
    workspace = Path(workspace)
    if not workspace.is_absolute() or workspace.resolve(strict=True) != workspace:
        raise ValueError("physical replay workspace required")
    template = Path(__file__).read_text().rsplit("\n# REPLAY_ENTRY\n", 1)[0]
    config = {"provider": provider, "steps": steps, "workspace": str(workspace)}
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

    def received(value):
        nonlocal index
        if index >= len(config["steps"]) or config["steps"][index]["input"] not in value:
            reject()
        directory = workspace / ".simulation"
        if not directory.exists():
            directory.mkdir(mode=0o700)
        info = directory.lstat()
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700:
            reject()
        path = directory / (provider + "-received.jsonl")
        fd = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "a") as output:
            info = os.fstat(output.fileno())
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1 or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > 65536:
                reject()
            output.write(json.dumps({"step": index, "bytes": len(value.encode()),
                                     "input_sha256": hashlib.sha256(value.encode()).hexdigest(),
                                     "process_id": os.getpid(), "session": session}) + "\n")
        reply = config["steps"][index]["reply"]
        index += 1
        return reply

    if sys.argv[1:] == ["--version"]:
        print("Harbor " + provider + " simulator 1.0.0 (no model)")
        return
    if provider == "claude":
        send({"type": "system", "subtype": "init", "session_id": session, "tools": [], "model": "simulated"})
    for _ in range(64):
        raw = sys.stdin.buffer.readline(65537)
        if not raw:
            if index != len(config["steps"]):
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
