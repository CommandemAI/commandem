import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import selectors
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
        script.write_bytes(replay.source(provider, self.steps, self.root, operations=self.operations) if hasattr(self, "operations") else replay.source(provider, self.steps, self.root))
        script.chmod(0o700)
        env = {"HOME": str(self.root), "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
               "COMMANDEM_CHAT_AGENT": provider, "COMMANDEM_CHAT_PROJECT": "Harbor Desk",
               "COMMANDEM_CHAT_PREFERENCE_KEY": "Harbor Desk::" + provider,
               "COMMANDEM_CHAT_ADDRESS": provider + "@11111111-2222-3333-4444-555555555555"}
        if getattr(self, "omit_identity", False):
            env.pop("COMMANDEM_CHAT_ADDRESS")
        if hasattr(self, "before_run"):
            self.before_run()
        result = subprocess.run([str(script)], cwd=self.root, env=env,
            input=''.join(json.dumps(x)+'\n' for x in messages).encode(),
            capture_output=True, timeout=5)
        rows = [json.loads(line) for line in result.stdout.splitlines()]
        return result, rows

    def action_fixture(self, failing=False):
        cli = self.root / "commandem-core"
        cli.write_text("#!" + os.sys.executable + " -I\nfrom pathlib import Path\nimport json, sys\nPath('announced.json').write_text(json.dumps(sys.argv[1:]))\n")
        cli.chmod(0o700)
        (self.root / "harbor.py").write_text("def allowed(value): return value > 0\n")
        (self.root / "checks.py").write_text(
            "import unittest\nclass Rules(unittest.TestCase):\n"
            " def test_healthy(self): self.assertTrue(" + ("False" if failing else "True") + ")\n"
            " def test_opposite(self): self.assertFalse(False)\n"
            "if __name__ == '__main__': unittest.main()\n")
        for name in ("harbor.py", "checks.py"):
            (self.root / name).chmod(0o600)
        def digest(path): return hashlib.sha256(path.read_bytes()).hexdigest()
        self.operations = {"cli": {"path": str(cli), "sha256": digest(cli)},
                           "checks": {name: digest(self.root / name) for name in ("checks.py", "harbor.py")}}
        self.steps[0]["action"] = "check-and-announce-build"

    def action_protocol(self):
        return self.run_protocol("codex", [
            {"id":1,"method":"initialize","params":{}},{"method":"initialized"},
            {"id":2,"method":"thread/start","params":{}},
            {"id":3,"method":"turn/start","params":{"threadId":"harbor-sim-codex","input":[{"type":"text","text":"HARBOR_FIXED_HANDOFF"}]}}])

    def test_build_checks_really_run_before_note_is_staged(self):
        self.action_fixture()
        result, rows = self.action_protocol()
        self.assertEqual(result.returncode, 0, result.stderr.decode())
        args = json.loads((self.root / "announced.json").read_text())
        self.assertEqual(args[:6], ["announce", "--to", "@harbor-review", "--yes", "--", "Harbor Desk"])
        self.assertNotIn("--from", args)
        self.assertIn("2 tests, 0 failures", args[-1])
        record = json.loads((self.root / ".simulation/codex-actions.jsonl").read_text())
        self.assertEqual(record["check_exit"], 0)
        self.assertIn("Ran 2 tests", record["check_output"])
        self.assertEqual(record["announce_exit"], 0)
        self.assertEqual(record["outcome"], "staged")
        self.assertNotIn("delivered", record)

    def test_failed_check_never_stages_passed_note_or_reply(self):
        self.action_fixture(failing=True)
        result, rows = self.action_protocol()
        self.assertEqual(result.returncode, 64)
        self.assertIn(b"local fixture check refused", result.stderr)
        self.assertFalse((self.root / "announced.json").exists())
        self.assertFalse(any(x.get("method") == "turn/completed" for x in rows))
        record = json.loads((self.root / ".simulation/codex-actions.jsonl").read_text())
        self.assertNotEqual(record["check_exit"], 0)
        self.assertEqual(record["outcome"], "check_failed")

    def test_changed_check_refuses_at_use_before_running_or_staging(self):
        self.action_fixture()
        self.before_run = lambda: (self.root / "checks.py").write_text("raise SystemExit(0)\n")
        result, rows = self.action_protocol()
        self.assertEqual(result.returncode, 64)
        self.assertIn(b"bound action artifact changed or unsafe", result.stderr)
        self.assertFalse((self.root / "announced.json").exists())
        self.assertFalse(any(x.get("method") == "turn/completed" for x in rows))

    def test_missing_actual_chat_identity_never_stages(self):
        self.action_fixture()
        self.omit_identity = True
        result, rows = self.action_protocol()
        self.assertEqual(result.returncode, 64)
        self.assertIn(b"actual inherited chat identity required", result.stderr)
        self.assertFalse((self.root / "announced.json").exists())

    def test_wrong_provider_action_is_rejected_before_generation(self):
        self.action_fixture()
        with self.assertRaisesRegex(ValueError, "fixed provider action"):
            replay.source("claude", self.steps, self.root, operations=self.operations)

    def test_announce_failure_never_reports_staged_or_turn_success(self):
        self.action_fixture()
        cli = self.root / "commandem-core"
        cli.write_text("#!/bin/sh\nexit 9\n")
        self.operations["cli"]["sha256"] = hashlib.sha256(cli.read_bytes()).hexdigest()
        result, rows = self.action_protocol()
        self.assertEqual(result.returncode, 64)
        self.assertIn(b"local note staging refused", result.stderr)
        record = json.loads((self.root / ".simulation/codex-actions.jsonl").read_text())
        self.assertEqual(record["check_exit"], 0)
        self.assertEqual(record["announce_exit"], 9)
        self.assertEqual(record["outcome"], "refused")
        self.assertFalse(any(x.get("method") == "turn/completed" for x in rows))

    def test_codex_replay_continues_across_actual_per_turn_server_processes(self):
        self.steps = [{"input": "HARBOR_FIXED_HANDOFF", "reply": "Initial turn received."},
                      {"input": "HARBOR_SECOND_NOTE", "reply": "The actual follow-up arrived."}]
        def handshake(method):
            return [{"id":1,"method":"initialize","params":{}},{"method":"initialized"},
                    {"id":2,"method":method,"params":{"threadId":"harbor-sim-codex"}}]
        def turn(value):
            return {"id":3,"method":"turn/start","params":{"threadId":"harbor-sim-codex","input":[{"type":"text","text":value}]}}
        first, _ = self.run_protocol("codex", handshake("thread/start") + [turn("HARBOR_FIXED_HANDOFF")])
        self.assertEqual(first.returncode, 0, first.stderr.decode())
        second, rows = self.run_protocol("codex", handshake("thread/resume") + [turn("HARBOR_SECOND_NOTE")])
        self.assertEqual(second.returncode, 0, second.stderr.decode())
        self.assertTrue(any(x.get("method") == "item/completed" and x["params"]["item"].get("text") == self.steps[1]["reply"] for x in rows))
        received = [json.loads(x) for x in (self.root / ".simulation/codex-received.jsonl").read_text().splitlines()]
        self.assertEqual([x["step"] for x in received], [0, 1])
        self.assertNotEqual(received[0]["process_id"], received[1]["process_id"])

    def test_uncompleted_failed_action_refuses_a_new_process_without_repeating_it(self):
        self.action_fixture(failing=True)
        first, _ = self.action_protocol()
        self.assertEqual(first.returncode, 64)
        second, rows = self.action_protocol()
        self.assertEqual(second.returncode, 64)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input", second.stderr)
        self.assertEqual(len((self.root / ".simulation/codex-actions.jsonl").read_text().splitlines()), 1)
        self.assertEqual(len((self.root / ".simulation/codex-received.jsonl").read_text().splitlines()), 1)
        self.assertFalse((self.root / "announced.json").exists())
        self.assertFalse(any(x.get("method") == "turn/completed" for x in rows))

    def test_changed_configuration_cannot_adopt_an_older_replay_cursor(self):
        result, _ = self.run_protocol("claude", [{"type":"user", "message":{"content":"HARBOR_FIXED_HANDOFF"}}])
        self.assertEqual(result.returncode, 0)
        self.steps[0]["reply"] = "Different replay configuration."
        result, rows = self.run_protocol("claude", [{"type":"user", "message":{"content":"HARBOR_FIXED_HANDOFF"}}])
        self.assertEqual(result.returncode, 64)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input", result.stderr)
        self.assertFalse(any(x.get("type") == "result" for x in rows))

    def test_wrong_followup_after_process_restart_does_not_advance_cursor(self):
        self.steps.append({"input":"HARBOR_SECOND_NOTE", "reply":"Second note received."})
        message = {"type":"user", "message":{"content":"HARBOR_FIXED_HANDOFF"}}
        first, _ = self.run_protocol("claude", [message])
        self.assertEqual(first.returncode, 0)
        second, rows = self.run_protocol("claude", [message])
        self.assertEqual(second.returncode, 64)
        self.assertIn(b"Harbor simulator refused unexpected protocol/input", second.stderr)
        self.assertEqual(len((self.root / ".simulation/claude-received.jsonl").read_text().splitlines()), 1)
        self.assertFalse(any(x.get("type") == "result" for x in rows))

    def test_only_one_process_can_own_a_provider_replay_cursor(self):
        script = self.root / "claude"
        script.write_bytes(replay.source("claude", self.steps, self.root)); script.chmod(0o700)
        process = subprocess.Popen([str(script)], cwd=self.root,
            env={"HOME":str(self.root),"PATH":"/usr/bin:/bin:/usr/sbin:/sbin"},
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, bufsize=0)
        try:
            process.stdin.write(b'{"type":"user","message":{"content":"HARBOR_FIXED_HANDOFF"}}\n')
            with selectors.DefaultSelector() as watch:
                watch.register(process.stdout, selectors.EVENT_READ)
                while True:
                    self.assertTrue(watch.select(3), "healthy owner must complete its real turn")
                    row = json.loads(process.stdout.readline())
                    if row.get("type") == "result": break
            second, rows = self.run_protocol("claude", [{"type":"user","message":{"content":"HARBOR_FIXED_HANDOFF"}}])
            self.assertEqual(second.returncode, 64)
            self.assertIn(b"Harbor simulator refused unexpected protocol/input", second.stderr)
            self.assertFalse(any(x.get("type") == "result" for x in rows))
            self.received("claude")
        finally:
            process.stdin.close(); process.stdin = None
            process.communicate(timeout=3)
        self.assertEqual(process.returncode, 0)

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
