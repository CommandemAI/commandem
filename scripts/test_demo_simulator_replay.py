import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("demo_simulator_replay", Path(__file__).with_name("demo_simulator_replay.py"))
replay = importlib.util.module_from_spec(spec)
spec.loader.exec_module(replay)


class ProtocolTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="harbor-replay-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.root.chmod(0o700)
        self.steps = [{"input": "HARBOR_FIXED_HANDOFF", "reply": "Received the bounded fictional task."}]

    def run_protocol(self, provider, messages):
        script = self.root / provider
        script.write_bytes(replay.source(provider, self.steps, self.root))
        script.chmod(0o700)
        env = {"HOME": str(self.root), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin"}
        result = subprocess.run([str(script)], cwd=self.root, env=env,
            input=''.join(json.dumps(x)+'\n' for x in messages).encode(),
            capture_output=True, timeout=5)
        rows = [json.loads(line) for line in result.stdout.splitlines()]
        return result, rows

    def test_claude_stream_json_round_trip(self):
        result, rows = self.run_protocol("claude", [{"type":"user", "message":{"role":"user", "content":"HARBOR_FIXED_HANDOFF"}}])
        self.assertEqual(result.returncode, 0, result.stderr.decode())
        self.assertTrue(any(x.get("type")=="system" and x.get("subtype")=="init" for x in rows))
        self.assertTrue(any(x.get("type")=="assistant" and x["message"]["content"][0]["text"]==self.steps[0]["reply"] for x in rows))
        self.assertTrue(any(x.get("type")=="result" and x.get("is_error") is False for x in rows))
        self.received("claude")

    def test_codex_app_server_round_trip(self):
        messages=[{"id":1,"method":"initialize","params":{}}, {"method":"initialized"},
                  {"id":2,"method":"thread/start","params":{}},
                  {"id":3,"method":"turn/start","params":{"threadId":"harbor-sim-codex","input":[{"type":"text","text":"HARBOR_FIXED_HANDOFF"}]}}]
        result, rows = self.run_protocol("codex", messages)
        self.assertEqual(result.returncode,0,result.stderr.decode())
        self.assertTrue(any(x.get("id")==1 and "result" in x for x in rows))
        self.assertTrue(any(x.get("method")=="item/completed" and x["params"]["item"].get("text")==self.steps[0]["reply"] for x in rows))
        self.assertTrue(any(x.get("method")=="turn/completed" for x in rows))
        self.received("codex")

    def test_gemini_acp_round_trip(self):
        messages=[{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}},
                  {"jsonrpc":"2.0","id":2,"method":"session/new","params":{}},
                  {"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"harbor-sim-gemini","prompt":[{"type":"text","text":"HARBOR_FIXED_HANDOFF"}]}}]
        result, rows = self.run_protocol("gemini",messages)
        self.assertEqual(result.returncode,0,result.stderr.decode())
        self.assertTrue(any(x.get("method")=="session/update" and x["params"]["update"].get("sessionUpdate")=="agent_message_chunk" for x in rows))
        self.assertTrue(any(x.get("id")==3 and x.get("result",{}).get("stopReason")=="end_turn" for x in rows))
        self.received("gemini")

    def received(self, provider):
        rows=[json.loads(x) for x in (self.root/".simulation"/(provider+"-received.jsonl")).read_text().splitlines()]
        self.assertEqual(len(rows),1)
        self.assertEqual(rows[0]["step"],0)
        self.assertEqual(rows[0]["bytes"],len("HARBOR_FIXED_HANDOFF"))
        self.assertNotIn("HARBOR_FIXED_HANDOFF",str(rows))

    def test_unexpected_input_never_reports_success(self):
        result, rows=self.run_protocol("claude",[{"type":"user","message":{"content":"UNEXPECTED"}}])
        self.assertNotEqual(result.returncode,0)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input",result.stderr)
        self.assertFalse(any(x.get("type")=="result" and x.get("is_error") is False for x in rows))
        self.assertFalse((self.root/".simulation/claude-received.jsonl").exists())

    def test_unknown_rpc_never_returns_success(self):
        result,rows=self.run_protocol("codex",[{"id":9,"method":"unknown/execute","params":{}}])
        self.assertNotEqual(result.returncode,0)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input",result.stderr)
        self.assertFalse(any(x.get("id")==9 and "result" in x for x in rows))

    def test_duplicate_input_does_not_get_a_second_success(self):
        message={"type":"user","message":{"content":"HARBOR_FIXED_HANDOFF"}}
        result,rows=self.run_protocol("claude",[message,message])
        self.assertEqual(result.returncode,64)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input",result.stderr)
        self.assertEqual(sum(x.get("type")=="result" and x.get("is_error") is False for x in rows),1)
        self.received("claude")

    def test_wrong_codex_session_refuses_before_receiving_turn(self):
        result,rows=self.run_protocol("codex",[
            {"id":1,"method":"initialize","params":{}},{"method":"initialized"},
            {"id":2,"method":"thread/start","params":{}},
            {"id":3,"method":"turn/start","params":{"threadId":"wrong-session","input":[{"type":"text","text":"HARBOR_FIXED_HANDOFF"}]}}])
        self.assertEqual(result.returncode,64)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input",result.stderr)
        self.assertFalse(any(x.get("id")==3 and "result" in x for x in rows))
        self.assertFalse((self.root/".simulation/codex-received.jsonl").exists())


if __name__ == "__main__":
    unittest.main()
