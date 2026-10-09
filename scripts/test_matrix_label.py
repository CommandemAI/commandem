"""Synthetic interactive-flow controls with no commandem/provider process."""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest import mock

SCRIPT = Path(__file__).with_name("matrix-label.py")
spec = importlib.util.spec_from_file_location("matrix_label", SCRIPT)
helper = importlib.util.module_from_spec(spec)
spec.loader.exec_module(helper)
TRACES = []


def corpus(ready=False, counts_met=False):
    return {"labels": 120 if counts_met else 10, "minimum_labels": 120,
            "cross_provider_labels": 30 if counts_met else 3, "minimum_cross_provider_labels": 30,
            "projects": 9, "minimum_projects": 8, "related": 7, "unrelated": 3,
            "ready": ready, "blocked_reason": "synthetic incomplete coverage"}


def candidate(number=0):
    return {"from": f"synthetic-from-{number}", "to": f"synthetic-to-{number}",
            "from_project": "synthetic-a", "to_project": "synthetic-b",
            "from_provider": "claude", "to_provider": "codex",
            "from_title": "synthetic A", "to_title": "synthetic B",
            "features": {"similarity": .5}, "reasons": ["synthetic-control"]}


class FakeBackend:
    def __init__(self, rows=None, status=None, refuse=False, interrupted_save=False, ack=None, empty_after=False):
        self.rows = rows if rows is not None else [candidate()]
        self.status = status if status is not None else corpus()
        self.refuse = refuse
        self.interrupted_save = interrupted_save
        self.ack = ack
        self.empty_after = empty_after
        self.calls = []
        self.saved = []
        self.queues = 0

    def __call__(self, argv, **kwargs):
        self.calls.append(argv)
        if argv[1:3] == ["sessions", "--learning-status"]:
            body, code = {"corpus": self.status}, 0
        elif argv[1:3] == ["sessions", "--label-queue"]:
            self.queues += 1
            if self.queues > 1:
                if not self.empty_after:
                    raise RuntimeError("SYNTHETIC_REPEATED_QUEUE_GUARD")
                body, code = {"candidates": []}, 0
            else:
                body, code = {"candidates": self.rows}, 0
        elif argv[1:3] == ["sessions", "--label-batch"]:
            batch = json.loads(argv[3])
            if self.interrupted_save:
                raise KeyboardInterrupt
            if self.ack is not None:
                body, code = self.ack, 0
            elif self.refuse:
                body, code = {"recorded": False, "labels_added": 0, "labels": 10}, 1
            else:
                self.saved.append(batch)
                body, code = {"recorded": True, "labels_added": len(batch), "labels": 10 + sum(len(b) for b in self.saved)}, 0
        else:
            raise AssertionError("unscoped subprocess request")
        return subprocess.CompletedProcess(argv, code, json.dumps(body), "")


def run_flow(backend, keys, general=True):
    output = io.StringIO()
    iterator = iter(keys)
    def key():
        try:
            return next(iterator)
        except StopIteration:
            raise RuntimeError("SYNTHETIC_EXHAUSTED_KEY_GUARD")
    try:
        with mock.patch.object(helper.subprocess, "run", side_effect=backend), \
             mock.patch.object(helper, "read_key", side_effect=key), \
             mock.patch.object(helper.sys, "argv", [str(SCRIPT)] + (["--general"] if general else [])), \
             contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            helper.main()
    finally:
        TRACES.append({"keys": keys, "calls": backend.calls, "acknowledged_by_fake": backend.saved,
                       "queue_calls": backend.queues, "stdout": output.getvalue(),
                       "real_cli_or_provider_calls": 0})
    return output.getvalue()


class LabelFlowTests(unittest.TestCase):
    def test_interrupt_flushes_one_pending_judgment(self):
        backend = FakeBackend(rows=[candidate(0), candidate(1)])
        output = run_flow(backend, ["r", "\x03"])
        self.assertEqual(backend.saved, [[{"from": "synthetic-from-0", "to": "synthetic-to-0", "label": "related"}]])
        self.assertIn("Recorded 1 judgment(s)", output)

    def test_completed_batch_is_not_repeated_on_interrupt(self):
        backend = FakeBackend(rows=[candidate(i) for i in range(11)])
        output = run_flow(backend, ["u"] * 10 + ["\x03"])
        self.assertEqual(len(backend.saved), 1)
        self.assertEqual(len(backend.saved[0]), 10)
        self.assertIn("Recorded 10 judgment(s)", output)

    def test_quit_flushes_partial_once(self):
        backend = FakeBackend(rows=[candidate(0), candidate(1)])
        output = run_flow(backend, ["u", "q"])
        self.assertEqual(len(backend.saved), 1)
        self.assertEqual(backend.saved[0][0]["label"], "unrelated")
        self.assertIn("Recorded 1 judgment(s)", output)

    def test_all_skip_terminates_without_refetch(self):
        backend = FakeBackend(rows=[candidate(0), candidate(1)])
        run_flow(backend, ["s", "s"])
        self.assertEqual(backend.queues, 1)
        self.assertEqual(backend.saved, [])

    def test_count_only_status_does_not_claim_readiness(self):
        backend = FakeBackend(status=corpus(counts_met=True))
        run_flow(backend, ["s"])
        self.assertEqual(backend.queues, 1)

    def test_ready_status_never_fetches_queue(self):
        backend = FakeBackend(status=corpus(ready=True, counts_met=True))
        run_flow(backend, [])
        self.assertEqual(backend.queues, 0)
        self.assertEqual(backend.saved, [])

    def test_backend_refusal_does_not_claim_saved_or_retry(self):
        backend = FakeBackend(rows=[candidate(0), candidate(1)], refuse=True)
        with self.assertRaises(SystemExit):
            run_flow(backend, ["r", "q"])
        self.assertEqual(backend.saved, [])
        self.assertEqual(sum("--label-batch" in call for call in backend.calls), 1)

    def test_unknown_keys_do_not_infer_a_label(self):
        backend = FakeBackend(rows=[candidate(0), candidate(1)])
        run_flow(backend, ["x", "?", "u", "q"])
        self.assertEqual(len(backend.saved[0]), 1)
        self.assertEqual(backend.saved[0][0]["label"], "unrelated")

    def test_interrupt_during_save_never_retries_or_claims_ack(self):
        backend = FakeBackend(rows=[candidate(0), candidate(1)], interrupted_save=True)
        output = run_flow(backend, ["r", "q"])
        self.assertEqual(sum("--label-batch" in call for call in backend.calls), 1)
        self.assertEqual(backend.saved, [])
        self.assertIn("outcome is unknown", output)
        self.assertIn("Recorded 0 judgment(s)", output)

    def test_malformed_ack_does_not_count_or_retry(self):
        for ack in ({"recorded": True, "labels_added": True, "labels": 11},
                    {"recorded": True, "labels_added": 0, "labels": 10},
                    {"recorded": False, "labels_added": 1, "labels": 11}):
            backend = FakeBackend(rows=[candidate(0), candidate(1)], ack=ack)
            with self.assertRaises(SystemExit):
                run_flow(backend, ["u", "q"])
            self.assertEqual(sum("--label-batch" in call for call in backend.calls), 1)
            self.assertEqual(backend.saved, [])

    def test_ordinary_completion_flushes_partial_once(self):
        backend = FakeBackend(rows=[candidate(0)], empty_after=True)
        run_flow(backend, ["r"])
        self.assertEqual(len(backend.saved), 1)
        self.assertEqual(len(backend.saved[0]), 1)


if __name__ == "__main__":
    import sys
    if len(sys.argv) == 3 and sys.argv[1] == "--save-traces":
        root = Path(sys.argv[2])
        suite = unittest.defaultTestLoader.loadTestsFromTestCase(LabelFlowTests)
        result = unittest.TextTestRunner(verbosity=2).run(suite)
        fd = os.open(root / "controls.json", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as stream:
            json.dump({"tests_run": result.testsRun, "failures": len(result.failures),
                       "errors": len(result.errors), "traces": TRACES,
                       "real_cli_or_provider_calls": 0}, stream, sort_keys=True, indent=2)
            stream.write("\n")
        sys.exit(0 if result.wasSuccessful() else 1)
    else:
        unittest.main()
