"""Shared helpers for the your-day fake agents (no network, no provider calls).

Script selection: FAKE_AGENT_SCRIPT=<name>, or a per-prompt override when the
user text starts with "fake:<name> ". Scripts:
  reply          one short assistant reply, then the terminal event
  slow-reply     a partial reply, then FAKE_AGENT_SLOW_SECONDS (default 8) of
                 silence, then the final reply (a turn in progress)
  tool-calls     asks the agent's own PreToolUse hook about each command in
                 FAKE_AGENT_TOOL_COMMANDS (JSON list or a path to a JSON file)
                 and reports the hook decision; never executes anything
  never-result   a reply with no terminal event (stuck turn); the transcript does
                 not record the turn as ended, so nothing can recover it
  never-result-ended  like never-result, but the agent's own transcript records the
                 turn as ended (what stuck-turn recovery reads); the per-turn
                 agents (codex, gemini, antigravity) also stay alive forever
  never-result-hang  per-turn agents only: reply, no terminal event, no ended record,
                 and the process never exits (claude's process always stays alive)
  error-transient  claude only: the turn ends with a provider overload error (529); use
                 "fake:error-transient <text>" for one turn, later turns reply normally
  resume         like reply, and honors a resumed session id (replays it)
Every call is recorded as one JSON line in $FAKE_AGENT_LOG (default
$HOME/fakeagent.log) so a flow can prove what the agent was sent.
"""
import json
import os
import sys
import time
import uuid


def now_iso():
    t = time.time()
    return time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(t)) + ".%03dZ" % int((t % 1) * 1000)


def log(agent, event, **fields):
    path = os.environ.get("FAKE_AGENT_LOG") or os.path.join(os.path.expanduser("~"), "fakeagent.log")
    if agent == "antigravity" and event == "doctor-live" and os.environ.get("FAKE_AGY_DOCTOR_HOME_LOG") == "1":
        path = os.path.join(os.environ["HOME"], ".gemini", "fake-doctor-home.jsonl")
    try:
        with open(path, "a") as f:
            f.write(json.dumps(dict(ts=now_iso(), agent=agent, pid=os.getpid(), event=event, **fields)) + "\n")
    except OSError:
        pass


try:  # a killed app closes our pipes; keep running (an orphan) instead of dying
    import signal
    signal.signal(signal.SIGPIPE, signal.SIG_IGN)
except (ImportError, ValueError):
    pass


def emit(obj):
    try:
        sys.stdout.write(json.dumps(obj) + "\n")
        sys.stdout.flush()
    except (BrokenPipeError, OSError):
        log("fake", "stdout-closed")


def pick_script(text):
    name = os.environ.get("FAKE_AGENT_SCRIPT", "reply")
    if text.startswith("fake:"):
        head, _, rest = text.partition(" ")
        return head[5:], rest
    return name, text


DOCTOR_TOKEN_FILE = "doctor-live-token.txt"
HOME_VARS = ("CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "GROK_HOME", "HOME")


def argv_model():
    """The model the turn was asked for (--model X / -m X), or ''."""
    argv = sys.argv[1:]
    for flag in ("--model", "-m"):
        if flag in argv and argv.index(flag) + 1 < len(argv):
            return argv[argv.index(flag) + 1]
    return ""


def doctor_fail_if_requested(agent):
    """`commandem doctor --live` scenarios: FAKE_DOCTOR_FAIL=model makes the turn
    fail like a provider rejecting the model (stderr + exit 1)."""
    if os.environ.get("FAKE_DOCTOR_FAIL") == "model" and DOCTOR_TOKEN_FILE in " ".join(sys.argv):
        log(agent, "doctor-live-fail", model=argv_model())
        sys.stderr.write("Error: model not found: %s\n" % (argv_model() or "default"))
        sys.exit(1)


def doctor_reply(agent, prompt):
    """The `commandem doctor --live` turn: READY + a model name, and the token
    from the one file in the working directory. Records the account-home
    environment this process actually started with, so a flow can prove which
    root a turn ran under. Knobs: FAKE_DOCTOR_MODEL (reported model),
    FAKE_DOCTOR_NO_TOKEN=1 (do not read the file)."""
    if DOCTOR_TOKEN_FILE not in prompt or "READY" not in prompt:
        return None
    model = os.environ.get("FAKE_DOCTOR_MODEL") or argv_model() or "fake-%s-default" % agent
    token = ""
    if os.environ.get("FAKE_DOCTOR_NO_TOKEN") != "1":
        try:
            token = open(os.path.join(os.getcwd(), DOCTOR_TOKEN_FILE)).read().strip()
        except OSError:
            token = ""
    log(agent, "doctor-live", model=model, cwd=os.getcwd(),
        homes={k: os.environ.get(k, "") for k in HOME_VARS})
    return "READY %s\nTOKEN %s" % (model, token)


def reply_text(agent, prompt):
    d = doctor_reply(agent, prompt)
    if d is not None:
        return d
    return "FAKE-%s reply to: %s" % (agent, prompt.strip()[:80])


def tool_commands():
    raw = os.environ.get("FAKE_AGENT_TOOL_COMMANDS", "[]")
    if os.path.exists(raw):
        raw = open(raw).read()
    try:
        return json.loads(raw)
    except ValueError:
        return []


def slow_seconds():
    try:
        return float(os.environ.get("FAKE_AGENT_SLOW_SECONDS", "8"))
    except ValueError:
        return 8.0


def new_id():
    return str(uuid.uuid4())



# --- transcript store (one JSONL per session) -------------------------------

def transcript_path(agent, sid, *parts):
    """$HOME/.fakeagent/<agent>/[parts...]/<sid>.jsonl, created on demand."""
    d = os.path.join(os.path.expanduser("~"), ".fakeagent", agent, *parts)
    os.makedirs(d, exist_ok=True)
    return os.path.join(d, sid + ".jsonl")


def transcript_append(path, role, text):
    with open(path, "a") as f:
        f.write(json.dumps({"role": role, "text": text, "ts": now_iso(), "id": new_id()}) + "\n")


def transcript_read(path):
    try:
        with open(path) as f:
            return [json.loads(l) for l in f if l.strip()]
    except (OSError, ValueError):
        return []


def context_reply(agent, prompt, prior_user_texts):
    """Reply text that proves context carried: turn number and the first
    earlier user message (empty history reads 'turn 1')."""
    n = len(prior_user_texts) + 1
    tail = " | remembers: %s" % prior_user_texts[0].strip()[:60] if prior_user_texts else ""
    return "FAKE-%s reply to: %s [turn %d%s]" % (agent, prompt.strip()[:80], n, tail)


# --- shared ACP (Agent Client Protocol) peer ---------------------------------
# JSON-RPC 2.0 over newline-delimited stdio, the wire acpengine.go speaks:
# initialize, session/new, session/load (streams history updates, then
# answers), session/prompt (session/update chunks, optional
# session/request_permission round trips, then {stopReason}), session/cancel.
# Used by the acp:<name> fake and reusable by any ACP-based fake (Grok,
# OpenCode, Copilot, Cursor): pass agent=<name>, agent_info, and a store dir.

def _stdin_queue():
    import queue
    import threading
    q = queue.Queue()

    def reader():
        for line in sys.stdin:
            line = line.strip()
            if not line:
                continue
            try:
                q.put(json.loads(line))
            except ValueError:
                pass
        q.put(None)
    threading.Thread(target=reader, daemon=True).start()
    return q


def acp_serve(agent, agent_info=None, load_session=True, session_prefix="sess"):
    import queue
    q = _stdin_queue()
    state = {"cwd": os.getcwd(), "n": 0}

    def send(obj):
        obj.setdefault("jsonrpc", "2.0")
        emit(obj)

    def update(sid, u):
        send({"method": "session/update", "params": {"sessionId": sid, "update": u}})

    def chunk(sid, kind, text, mid=None, ts=None):
        u = {"sessionUpdate": kind, "content": {"type": "text", "text": text}}
        if mid:
            u["messageId"] = mid
        if ts:
            u["timestamp"] = ts
        update(sid, u)

    def tpath(sid):
        return transcript_path(agent, sid)

    def prompt(msg):
        p = msg.get("params") or {}
        sid = p.get("sessionId", "")
        text = "".join(b.get("text", "") for b in p.get("prompt", []) if isinstance(b, dict))
        script, text = pick_script(text)
        tp = tpath(sid)
        prior = [r["text"] for r in transcript_read(tp) if r["role"] == "user"]
        resumed = bool(prior) and state.get("loaded") == sid
        log(agent, "turn", session=sid, resumed=resumed, script=script, prompt=text[:200])
        transcript_append(tp, "user", text)
        answer = context_reply(agent, text, prior)
        if script == "slow-reply":
            chunk(sid, "agent_message_chunk", "working on it... ")
            deadline = time.time() + slow_seconds()
            while time.time() < deadline:
                try:
                    m = q.get(timeout=0.1)
                except queue.Empty:
                    continue
                if m is None:
                    return
                if m.get("method") == "session/cancel":
                    send({"id": msg["id"], "result": {"stopReason": "cancelled"}})
                    return
        if script == "tool-calls":
            for n, c in enumerate(tool_commands()):
                rid = "perm-%d" % n
                send({"id": rid, "method": "session/request_permission", "params": {
                    "sessionId": sid,
                    "toolCall": {"toolCallId": "call-%d" % n, "title": c, "kind": "execute", "status": "pending"},
                    "options": [
                        {"optionId": "allow_once", "name": "Allow", "kind": "allow_once"},
                        {"optionId": "reject", "name": "Reject", "kind": "reject_once"}]}})
                decision = None
                while decision is None:
                    m = q.get()
                    if m is None:
                        return
                    if m.get("method") is None and m.get("id") == rid:
                        out = (m.get("result") or {}).get("outcome") or {}
                        decision = out.get("optionId") or out.get("outcome") or "none"
                log(agent, "permission", command=c, decision=decision)
                update(sid, {"sessionUpdate": "tool_call_update", "toolCallId": "call-%d" % n, "title": c,
                             "kind": "execute", "status": "completed" if decision == "allow_once" else "failed",
                             "content": [{"type": "content", "content": {"type": "text", "text": "decision=%s" % decision}}]})
        chunk(sid, "agent_message_chunk", answer)
        transcript_append(tp, "assistant", answer)
        if script == "never-result":
            return
        send({"id": msg["id"], "result": {"stopReason": "end_turn", "usage": {"inputTokens": 10, "outputTokens": 5, "totalTokens": 15}}})

    while True:
        m = q.get()
        if m is None:
            return 0
        method = m.get("method")
        if method == "initialize":
            send({"id": m["id"], "result": {"protocolVersion": 1,
                                             "agentInfo": agent_info or {"name": agent, "version": "0.0.0-fake"},
                                             "agentCapabilities": {"loadSession": load_session}}})
        elif method == "session/new":
            state["n"] += 1
            sid = "%s-%s" % (session_prefix, new_id()[:8])
            state["cwd"] = (m.get("params") or {}).get("cwd", state["cwd"])
            transcript_path(agent, sid)
            log(agent, "session-new", session=sid)
            send({"id": m["id"], "result": {"sessionId": sid}})
        elif method == "session/load":
            sid = (m.get("params") or {}).get("sessionId", "")
            state["loaded"] = sid
            log(agent, "session-load", session=sid)
            for r in transcript_read(tpath(sid)):
                chunk(sid, "user_message_chunk" if r["role"] == "user" else "agent_message_chunk",
                      r["text"], mid=r["id"], ts=r["ts"])
            send({"id": m["id"], "result": {}})
        elif method == "session/prompt":
            prompt(m)
        elif method == "session/cancel":
            pass
        elif m.get("id") is not None and method:
            send({"id": m["id"], "error": {"code": -32601, "message": "method not found"}})

def records_end(script):
    """Does the agent's own transcript record this turn as ended?"""
    return script not in ("never-result", "never-result-hang")


def hangs(script):
    """Per-turn agents: stay alive after the reply instead of exiting."""
    return script in ("never-result-ended", "never-result-hang")


def hang():
    while True:
        time.sleep(60)


def append_jsonl(path, obj):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "a") as f:
        f.write(json.dumps(obj) + "\n")


# ---- image input (m-08794a0d) ------------------------------------------------
# Built from RECORDED evidence only, never a live CLI call (the CLI help was
# blocked by the approval hook): the 2026-12-03 native Grok ACP initialize
# (promptCapabilities.image = true), Gemini's "@path" workspace rule as
# implemented on main in 19bb74614 (attachGeminiChatImages), and the ACP image
# content block {"type":"image","mimeType":...,"data":<base64>}.
import base64 as _b64

_IMAGE_MAGIC = {
    "image/png": (b"\x89PNG\r\n\x1a\n",),
    "image/jpeg": (b"\xff\xd8\xff",),
    "image/gif": (b"GIF87a", b"GIF89a"),
    "image/webp": (b"RIFF",),
}


def image_ok(mime, raw):
    """True when `raw` really is the image type `mime` claims."""
    return any(raw.startswith(m) for m in _IMAGE_MAGIC.get(mime, ()))


def acp_image_blocks(prompt_blocks):
    return [b for b in prompt_blocks if isinstance(b, dict) and b.get("type") == "image"]


def acp_check_images(prompt_blocks, advertised):
    """(count, error). A peer that did not advertise promptCapabilities.image
    refuses any image block (JSON-RPC invalid params); one that did validates
    each block's mimeType, base64 payload and magic bytes."""
    blocks = acp_image_blocks(prompt_blocks)
    if not blocks:
        return 0, None
    if not advertised:
        return 0, "image content is not supported by this agent"
    for i, b in enumerate(blocks):
        try:
            raw = _b64.b64decode(b.get("data", ""), validate=True)
        except Exception:
            return 0, "image %d is not valid base64" % (i + 1)
        if not image_ok(b.get("mimeType", ""), raw):
            return 0, "image %d is not a supported image" % (i + 1)
    return len(blocks), None


def flag_true(name):
    return os.environ.get(name, "").lower() in ("1", "true", "yes")


def gemini_image_refs(argv, prompt, cwd):
    """Gemini headless reads images through "@<path>" tokens in the -p prompt,
    and only inside its workspace: the CLI refuses an absolute @path outside the
    cwd or an --include-directories entry. Returns (paths, error)."""
    allowed = [os.path.realpath(cwd)]
    i = 0
    while i < len(argv):
        if argv[i] == "--include-directories" and i + 1 < len(argv):
            allowed.append(os.path.realpath(argv[i + 1]))
            i += 1
        i += 1
    paths = []
    for tok in prompt.replace("\\ ", "\0").split():
        if not tok.startswith("@") or len(tok) < 2:
            continue
        path = tok[1:].replace("\0", " ")
        real = os.path.realpath(path)
        if not any(real == a or real.startswith(a + os.sep) for a in allowed):
            return [], "path %s is not in the workspace" % path
        if not os.path.exists(real):
            return [], "file not found: %s" % path
        paths.append(real)
    return paths, None
