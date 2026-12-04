"""Fake Agent Client Protocol peer shared by the copilot, opencode and
cursor-agent fakes (no network, no provider calls, nothing real is run).

One long-lived process per chat, speaking JSON-RPC over stdio like the real
CLIs. Sessions persist to FAKE_ACP_STATE (default ~/.fake-acp-<agent>) so a
relaunched process can session/load and replay history, exactly the part of
the protocol the your-day flows depend on.

Prompt text selects behavior (same "fake:<name> " convention as the other fakes):
  <plain text>        reply "FAKE-<agent> reply N context=<user turns so far>
                      prev=<previous user text>"; proves two messages share context
  fake:slow <text>    stream a partial reply, then wait up to FAKE_AGENT_SLOW_SECONDS
                      for session/cancel and answer stopReason "cancelled"
  fake:tool <cmd>     ask session/request_permission for the shell command <cmd>,
                      run nothing, report the decision in the reply
Models: FAKE_ACP_MODELS=a,b,c makes session/new report them (the unstable
"models" field); unset reports none, the honest unknown.
The copilot fake also writes the session files the real CLI keeps, in the real
shape: <COPILOT_HOME or ~/.copilot>/session-state/<id>/{workspace.yaml,events.jsonl}
(events.jsonl only once a turn has run, like the real CLI). session.start data.version
is the JSON NUMBER 1, as in real sessions. Commandem reads these to show a saved
session when a tab opens, without starting the agent.
"""
import json
import os
import queue
import sys
import threading
import time

sys.path.insert(0, os.path.dirname(os.path.realpath(__file__)))
from fakeagent_common import log, new_id, now_iso, slow_seconds, acp_check_images, flag_true  # noqa: E402


class Peer:
    def __init__(self, agent):
        self.agent = agent
        self.inbox = queue.Queue()
        self.state_dir = os.environ.get("FAKE_ACP_STATE") or os.path.join(
            os.path.expanduser("~"), ".fake-acp-" + agent)
        os.makedirs(self.state_dir, exist_ok=True)
        self.next_id = 100

    # -- wire ---------------------------------------------------------
    def send(self, obj):
        obj["jsonrpc"] = "2.0"
        try:
            sys.stdout.write(json.dumps(obj) + "\n")
            sys.stdout.flush()
        except (BrokenPipeError, OSError):
            os._exit(0)

    def respond(self, mid, result):
        self.send({"id": mid, "result": result})

    def update(self, sid, upd):
        self.send({"method": "session/update", "params": {"sessionId": sid, "update": upd}})

    def text(self, sid, kind, text, message_id=None, ts=None):
        upd = {"sessionUpdate": kind, "content": {"type": "text", "text": text}}
        if message_id:
            upd["messageId"] = message_id
        if ts:
            upd["timestamp"] = ts
        self.update(sid, upd)

    def reader(self):
        for line in sys.stdin:
            line = line.strip()
            if not line:
                continue
            try:
                self.inbox.put(json.loads(line))
            except ValueError:
                continue
        self.inbox.put(None)

    # -- sessions -----------------------------------------------------
    def path(self, sid):
        return os.path.join(self.state_dir, sid + ".json")

    def load(self, sid):
        try:
            with open(self.path(sid)) as f:
                return json.load(f)
        except (OSError, ValueError):
            return None

    def save(self, sid, rows):
        tmp = self.path(sid) + ".tmp"
        with open(tmp, "w") as f:
            json.dump(rows, f)
        os.replace(tmp, self.path(sid))
        if self.agent == "copilot":
            self.write_copilot_files(sid, rows)

    def write_copilot_files(self, sid, rows):
        """Mirror the saved turns into the real Copilot session-state shape."""
        root = os.environ.get("COPILOT_HOME") or os.path.join(os.path.expanduser("~"), ".copilot")
        folder = os.path.join(root, "session-state", sid)
        os.makedirs(folder, exist_ok=True)
        started = now_iso()
        with open(os.path.join(folder, "workspace.yaml"), "w") as f:
            f.write("id: %s\ncwd: %s\nclient_name: fake\ncreated_at: %s\nupdated_at: %s\n" % (
                sid, os.getcwd(), started, started))
        if not rows:
            return  # a session that never ran a turn has no event log
        events = [{"id": "e0", "parentId": None, "timestamp": rows[0]["ts"], "type": "session.start", "data": {
            "sessionId": sid, "version": 1, "producer": "copilot-agent", "copilotVersion": "0.0.0-fake",
            "startTime": rows[0]["ts"], "contextTier": None,
            "context": {"cwd": os.getcwd()}, "remoteSteerable": False, "alreadyInUse": False,
            "providerRouting": {"capiEnabled": True}}}]
        for i, row in enumerate(rows):
            if row["role"] == "user":
                data = {"content": row["text"], "transformedContent": row["text"] + " (with injected context)",
                        "messageId": "m%d" % i, "interactionId": "i%d" % i}
                kind = "user.message"
            else:
                data = {"content": row["text"], "phase": "final_answer", "messageId": "m%d" % i, "toolRequests": []}
                kind = "assistant.message"
            events.append({"id": "e%d" % (i + 1), "parentId": events[-1]["id"], "timestamp": row["ts"],
                           "type": kind, "data": data})
        tmp = os.path.join(folder, "events.jsonl.tmp")
        with open(tmp, "w") as f:
            for e in events:
                f.write(json.dumps(e) + "\n")
        os.replace(tmp, os.path.join(folder, "events.jsonl"))

    # -- loop ---------------------------------------------------------
    def serve(self):
        threading.Thread(target=self.reader, daemon=True).start()
        sessions = {}
        log(self.agent, "peer-start")
        while True:
            msg = self.inbox.get()
            if msg is None:
                return 0
            method = msg.get("method")
            mid = msg.get("id")
            params = msg.get("params") or {}
            if method == "initialize":
                self.respond(mid, {"protocolVersion": 1,
                                   "agentCapabilities": {"loadSession": True,
                                                         "promptCapabilities": {"image": os.environ.get("FAKE_ACP_IMAGE", "").lower() in ("1", "true", "yes")}},
                                   "agentInfo": {"name": "fake-" + self.agent, "version": "0.0.0-fake"}})
            elif method == "session/new":
                sid = new_id()
                sessions[sid] = []
                self.save(sid, [])
                result = {"sessionId": sid}
                models = [m for m in os.environ.get("FAKE_ACP_MODELS", "").split(",") if m]
                if models:
                    result["models"] = {"currentModelId": models[0],
                                        "availableModels": [{"modelId": m, "name": m} for m in models]}
                log(self.agent, "session-new", session=sid)
                self.respond(mid, result)
            elif method == "session/load":
                sid = params.get("sessionId", "")
                rows = self.load(sid)
                if rows is None:
                    self.send({"id": mid, "error": {"code": -32002, "message": "session not found"}})
                    continue
                sessions[sid] = rows
                log(self.agent, "session-load", session=sid, rows=len(rows))
                for i, row in enumerate(rows):
                    kind = "user_message_chunk" if row["role"] == "user" else "agent_message_chunk"
                    self.text(sid, kind, row["text"], message_id="m%d" % i, ts=row["ts"])
                self.respond(mid, {})
            elif method == "session/prompt":
                self.prompt(mid, params, sessions)
            elif method == "session/cancel":
                pass  # outside a prompt there is nothing to cancel
            elif mid is not None and method is not None:
                self.send({"id": mid, "error": {"code": -32601, "message": "method not found"}})

    def prompt(self, mid, params, sessions):
        sid = params.get("sessionId", "")
        prompt = "".join(p.get("text", "") for p in params.get("prompt", []) if p.get("type") == "text")
        n_images, image_error = acp_check_images(params.get("prompt", []), flag_true("FAKE_ACP_IMAGE"))
        if image_error:
            log(self.agent, "image-refused", session=sid, error=image_error)
            self.send({"id": mid, "error": {"code": -32602, "message": image_error}})
            return
        if n_images:
            log(self.agent, "image", session=sid, count=n_images)
        rows = sessions.setdefault(sid, self.load(sid) or [])
        prior_users = [r["text"] for r in rows if r["role"] == "user"]
        rows.append({"role": "user", "text": prompt, "ts": now_iso() + ""})
        script, rest = "reply", prompt
        if prompt.startswith("fake:"):
            head, _, rest = prompt.partition(" ")
            script = head[5:]
        log(self.agent, "turn", session=sid, script=script, prompt=prompt[:200], context=len(prior_users))
        reply = "FAKE-%s reply %d context=%d prev=%s" % (
            self.agent, len(prior_users) + 1, len(prior_users), (prior_users[-1] if prior_users else "none")[:60])
        if script == "slow":
            self.text(sid, "agent_message_chunk", "working on it... ")
            deadline = time.time() + slow_seconds()
            while time.time() < deadline:
                try:
                    msg = self.inbox.get(timeout=0.1)
                except queue.Empty:
                    continue
                if msg is None:
                    return
                if msg.get("method") == "session/cancel":
                    log(self.agent, "cancelled", session=sid)
                    rows.pop()  # a stopped turn is not part of the saved context
                    self.respond(mid, {"stopReason": "cancelled"})
                    return
            self.text(sid, "agent_message_chunk", reply)
        elif script == "tool":
            self.next_id += 1
            req = self.next_id
            self.send({"id": req, "method": "session/request_permission", "params": {
                "sessionId": sid,
                "toolCall": {"toolCallId": "t%d" % req, "title": rest, "kind": "execute",
                             "status": "pending", "rawInput": {"command": rest}},
                "options": [{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
                            {"optionId": "deny", "name": "Reject", "kind": "reject_once"}]}})
            decision = "none"
            while True:
                msg = self.inbox.get()
                if msg is None:
                    return
                if msg.get("id") == req and "method" not in msg:
                    out = (msg.get("result") or {}).get("outcome") or {}
                    decision = out.get("optionId") or out.get("outcome") or "none"
                    break
                if msg.get("method") == "session/cancel":
                    self.respond(mid, {"stopReason": "cancelled"})
                    return
            log(self.agent, "permission", session=sid, command=rest, decision=decision)
            reply = "FAKE-%s ran nothing; decision=%s command=%s" % (self.agent, decision, rest)
            self.text(sid, "agent_message_chunk", reply)
        else:
            self.text(sid, "agent_message_chunk", reply)
        rows.append({"role": "assistant", "text": reply, "ts": now_iso()})
        self.save(sid, rows)
        self.respond(mid, {"stopReason": "end_turn"})
