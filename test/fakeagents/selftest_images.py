#!/usr/bin/env python3
"""Image-input selftest for the fake agents (Mission m-08794a0d).

Built from RECORDED evidence only (no live CLI call; the real CLIs' help was
blocked by the approval hook, so it is not a source): the 2026-12-03 native
Grok ACP initialize (promptCapabilities.image = true), Gemini's "@path"
workspace rule as shipped in 19bb74614, and the ACP image content block. Each
fake must ACCEPT an image only where the real peer would and REFUSE it
otherwise; every positive check has a control whose correct result differs.

usage: selftest_images.py <fakeagents dir>
"""
import base64
import json
import os
import subprocess
import sys
import tempfile

here = os.path.abspath(sys.argv[1]) if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__))
PNG = base64.b64encode(b"\x89PNG\r\n\x1a\n" + b"\0" * 16).decode()
NOT_AN_IMAGE = base64.b64encode(b"just text pretending").decode()


def fail(msg):
    print("fakeagents image selftest FAILED: " + msg, file=sys.stderr)
    sys.exit(1)


def rpc_session(argv, env_extra, prompts):
    """Runs one ACP peer, returns the responses by id."""
    env = dict(os.environ, **env_extra)
    lines = [{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}},
             {"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": {"cwd": "/tmp"}}]
    out = subprocess.run(argv, input="\n".join(json.dumps(m) for m in lines) + "\n", capture_output=True,
                         text=True, env=env, timeout=30).stdout
    sid = next(json.loads(l)["result"]["sessionId"] for l in out.splitlines() if '"sessionId"' in l and '"id": 2' in l)
    reqs = [{"jsonrpc": "2.0", "id": 10 + i, "method": "session/prompt",
             "params": {"sessionId": sid, "prompt": p}} for i, p in enumerate(prompts)]
    out2 = subprocess.run(argv, input="\n".join(json.dumps(m) for m in lines + reqs) + "\n",
                          capture_output=True, text=True, env=env, timeout=30).stdout
    res = {}
    for l in out2.splitlines():
        try:
            m = json.loads(l)
        except ValueError:
            continue
        if "id" in m and ("result" in m or "error" in m):
            res[m["id"]] = m
    return res, out2


def img(data, mime="image/png"):
    return {"type": "image", "mimeType": mime, "data": data}


def acp_peer_checks(name, argv, flag, extra=None):
    base = dict(extra or {}, FAKE_AGENT_LOG=os.path.join(tempfile.mkdtemp(), "log"))
    prompts = [[{"type": "text", "text": "look"}, img(PNG)],
               [{"type": "text", "text": "bad"}, img(NOT_AN_IMAGE)],
               [{"type": "text", "text": "bad64"}, img("***not-base64***")]]
    # Control: the peer did not advertise image input, so it must refuse an image.
    res, out = rpc_session(argv, base, prompts)
    init = [json.loads(l) for l in out.splitlines() if '"protocolVersion"' in l][0]
    if init["result"]["agentCapabilities"]["promptCapabilities"]["image"] is not False:
        fail(name + ": default must not advertise image input")
    if "error" not in res[10] or res[10]["error"]["code"] != -32602:
        fail(name + ": a peer without promptCapabilities.image must refuse an image block")
    # Advertised: accepts a real image, still refuses a fake one and bad base64.
    res, out = rpc_session(argv, dict(base, **{flag: "1"}), prompts)
    init = [json.loads(l) for l in out.splitlines() if '"protocolVersion"' in l][0]
    if init["result"]["agentCapabilities"]["promptCapabilities"]["image"] is not True:
        fail(name + ": %s=1 must advertise image input" % flag)
    if "result" not in res[10]:
        fail(name + ": an advertised peer must accept a real PNG: %r" % res.get(10))
    for rid, why in ((11, "non-image bytes"), (12, "invalid base64")):
        if "error" not in res[rid]:
            fail(name + ": must refuse " + why)


acp_peer_checks("grok", [os.path.join(here, "grok"), "agent", "--no-leader", "stdio"], "FAKE_GROK_IMAGE",
                {"GROK_HOME": tempfile.mkdtemp()})
acp_peer_checks("copilot (generic ACP)", [os.path.join(here, "copilot"), "--acp"], "FAKE_ACP_IMAGE",
                {"HOME": tempfile.mkdtemp()})
acp_peer_checks("gemini --acp", [os.path.join(here, "gemini"), "--acp"], "FAKE_GEMINI_ACP_IMAGE",
                {"HOME": tempfile.mkdtemp()})

# Gemini headless: images ride "@path" tokens, only inside the workspace.
home = tempfile.mkdtemp()
ws = tempfile.mkdtemp()
staging = tempfile.mkdtemp()
outside = tempfile.mkdtemp()
png = b"\x89PNG\r\n\x1a\n" + b"\0" * 16
for d in (staging, outside):
    open(os.path.join(d, "p.png"), "wb").write(png)
env = dict(os.environ, HOME=home, FAKE_AGENT_LOG=os.path.join(home, "log"))


def gem(prompt, *extra):
    return subprocess.run([os.path.join(here, "gemini"), "-o", "stream-json", *extra, "-p", prompt],
                          capture_output=True, text=True, cwd=ws, env=env, timeout=30)


ok = gem("@%s\n\nwhat is this" % os.path.join(staging, "p.png"), "--include-directories", staging)
if ok.returncode != 0 or "saw 1 image" not in ok.stdout:
    fail("gemini headless must read an @path inside --include-directories: %r" % ok.stdout)
refused = gem("@%s\n\nwhat is this" % os.path.join(outside, "p.png"))
if refused.returncode == 0 or "not in the workspace" not in refused.stdout:
    fail("gemini headless must refuse an @path outside the workspace: %r" % refused.stdout)
plain = gem("no images here")
if plain.returncode != 0 or "saw" in plain.stdout:
    fail("control: a text-only prompt must not report an image")
print("fakeagents image selftest: PASS")
