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


def reply_text(agent, prompt):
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
