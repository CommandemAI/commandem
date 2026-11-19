#!/usr/bin/env python3
"""Protocol checks for the muse, goose, acp and localserver fakes.
Usage: selftest_protocols.py <fakes-dir> <muse|goose|acp|local>
Exit 0 when the fake shows its key behavior, 1 (with a reason) when not.
selftest.sh runs each check against the real fakes (must pass) and against a
mutated copy (must fail): a check that cannot fail proves nothing."""
import json
import os
import re
import subprocess
import sys
import tempfile
import time
import urllib.request


def fail(msg):
    print("FAIL: " + msg, file=sys.stderr)
    sys.exit(1)


def rpc(cmd, lines, env, timeout=20):
    p = subprocess.run(cmd, input="\n".join(json.dumps(l) for l in lines) + "\n", capture_output=True,
                       text=True, env=env, timeout=timeout)
    return [json.loads(l) for l in p.stdout.splitlines() if l.strip().startswith("{")]


def result(msgs, rid):
    for m in msgs:
        if m.get("id") == rid and "result" in m:
            return m["result"]
    fail("no result for request %r" % rid)


def reply_texts(msgs):
    out = []
    for m in msgs:
        if m.get("method") == "item/completed":
            it = m["params"]["item"]
            if it["kind"] == "agentMessage":
                out.append(it["text"])
        if m.get("method") == "session/update":
            u = m["params"]["update"]
            if u["sessionUpdate"] == "agent_message_chunk":
                out.append(u["content"]["text"])
    return out


def check_muse(d, env):
    cmd = [os.path.join(d, "muse"), "serve"]
    hello = [{"jsonrpc": "2.0", "id": "i", "method": "initialize", "params": {}},
             {"jsonrpc": "2.0", "method": "initialized", "params": {}}]
    ws = tempfile.mkdtemp()
    one = rpc(cmd, hello + [
        {"jsonrpc": "2.0", "id": "s", "method": "session/start", "params": {"commandId": "c", "workspaceRoot": ws, "approvalMode": "promptUnmatched"}},
        {"jsonrpc": "2.0", "id": "t", "method": "turn/start", "params": {"commandId": "c", "input": [{"type": "text", "text": "first muse message"}]}}], env)
    sid = result(one, "s")["session"]["sessionId"]
    if not any(m.get("method") == "turn/completed" and m["params"]["terminal"] == "completed" for m in one):
        fail("muse turn never completed")
    two = rpc(cmd, hello + [
        {"jsonrpc": "2.0", "id": "r", "method": "session/resume", "params": {"commandId": "c", "sessionId": sid, "excludeItems": False, "history": "inline"}},
        {"jsonrpc": "2.0", "id": "t", "method": "turn/start", "params": {"commandId": "c", "input": [{"type": "text", "text": "second"}]}}], env)
    items = result(two, "r")["history"].get("items", [])
    if [i["kind"] for i in items] != ["userMessage", "agentMessage"]:
        fail("resume did not replay the saved turn inline: %r" % items)
    if not any("turn 2 | remembers: first muse message" in t for t in reply_texts(two)):
        fail("second turn lost the first turn's context")


def check_goose(d, env):
    g = os.path.join(d, "goose")
    v = subprocess.run([g, "--version"], capture_output=True, text=True, env=env).stdout.strip()
    if not re.fullmatch(r"\d+\.\d+\.\d+", v):
        fail("--version %r is not Block's bare semver (identity probe would refuse it)" % v)
    base = [g, "run", "--output-format", "stream-json", "--name", "n-" + str(os.getpid())]
    subprocess.run(base + ["--text", "first goose message"], capture_output=True, text=True, env=env)
    out = subprocess.run(base[:2] + ["--output-format", "stream-json", "--resume", "--name", base[-1], "--text", "second"],
                         capture_output=True, text=True, env=env).stdout
    lines = [json.loads(l) for l in out.splitlines() if l.startswith("{")]
    text = "".join(c.get("text", "") for l in lines if l["type"] == "message" for c in l["message"]["content"])
    if "turn 2 | remembers: first goose message" not in text:
        fail("resumed goose turn lost context: %r" % text)
    if lines[-1].get("type") != "complete":
        fail("no terminal complete line")


def check_acp(d, env):
    cmd = [os.path.join(d, "acp")]
    ws = tempfile.mkdtemp()
    init = {"jsonrpc": "2.0", "id": "i", "method": "initialize", "params": {"protocolVersion": 1}}
    one = rpc(cmd, [init, {"jsonrpc": "2.0", "id": "n", "method": "session/new", "params": {"cwd": ws}}], env)
    sid = result(one, "n")["sessionId"]
    first = rpc(cmd, [init, {"jsonrpc": "2.0", "id": "l", "method": "session/load", "params": {"sessionId": sid, "cwd": ws}},
                      {"jsonrpc": "2.0", "id": "p", "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "first acp message"}]}}], env)
    if result(first, "p").get("stopReason") != "end_turn":
        fail("prompt did not end the turn")
    two = rpc(cmd, [init, {"jsonrpc": "2.0", "id": "l", "method": "session/load", "params": {"sessionId": sid, "cwd": ws}},
                    {"jsonrpc": "2.0", "id": "p", "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "second"}]}}], env)
    kinds = [m["params"]["update"]["sessionUpdate"] for m in two if m.get("method") == "session/update"]
    if kinds[:2] != ["user_message_chunk", "agent_message_chunk"]:
        fail("session/load did not replay history before answering: %r" % kinds)
    if not any("turn 2 | remembers: first acp message" in t for t in reply_texts(two)):
        fail("second acp turn lost context")


def check_local(d, env):
    pf = os.path.join(tempfile.mkdtemp(), "port")
    srv = subprocess.Popen([os.path.join(d, "localserver"), "--port-file", pf], env=env)
    try:
        for _ in range(100):
            if os.path.exists(pf):
                break
            time.sleep(0.05)
        else:
            fail("server never wrote its port")
        base = "http://127.0.0.1:%s/v1" % open(pf).read()
        models = json.load(urllib.request.urlopen(base + "/models"))
        if not models["data"]:
            fail("/v1/models empty")
        body = {"stream": True, "messages": [{"role": "user", "content": "first local message"},
                                              {"role": "assistant", "content": "x"}, {"role": "user", "content": "second"}]}
        req = urllib.request.Request(base + "/chat/completions", json.dumps(body).encode(), {"Content-Type": "application/json"})
        raw = urllib.request.urlopen(req, timeout=10).read().decode()
        if not raw.rstrip().endswith("data: [DONE]"):
            fail("stream not terminated with [DONE]")
        text = "".join(json.loads(l[6:])["choices"][0]["delta"].get("content") or ""
                       for l in raw.splitlines() if l.startswith("data: {"))
        if "turn 2 | remembers: first local message" not in text:
            fail("server ignored message history: %r" % text)
    finally:
        srv.kill()


if __name__ == "__main__":
    d, which = sys.argv[1], sys.argv[2]
    env = dict(os.environ, HOME=tempfile.mkdtemp(), FAKE_AGENT_LOG=os.path.join(tempfile.mkdtemp(), "log"))
    {"muse": check_muse, "goose": check_goose, "acp": check_acp, "local": check_local}[which](d, env)
    print("ok " + which)
