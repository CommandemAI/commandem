import json
import os
import struct
import sys
import tempfile
import unittest
import zlib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import ios_snapshots as s


def write_png(path, w, h):
    def chunk(t, d):
        c = struct.pack(">I", len(d)) + t + d
        return c + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)
    raw = b"".join(b"\x00" + b"\x00\x00\x00" * w for _ in range(h))
    with open(path, "wb") as f:
        f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
                + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def fill(out, skip=None, wrong_size=None):
    for st in s.STORE_SETS:
        d = os.path.join(out, st["set"])
        os.makedirs(d)
        for i, scene in enumerate(s.STORE_SCENES, 1):
            name = f"{i:02d}-{scene}.png"
            if (st["set"], scene) == skip:
                continue
            w, h = st["size"]
            if (st["set"], scene) == wrong_size:
                w -= 1
            write_png(os.path.join(d, name), w, h)


class StoreModeTest(unittest.TestCase):
    def test_required_sets_and_scenes(self):
        self.assertEqual([x["set"] for x in s.STORE_SETS], ["iphone-6.9", "iphone-6.5", "ipad-13"])
        self.assertEqual(s.STORE_SCENES, ["needs_you", "chats", "fleet", "bridge", "project"])
        self.assertEqual({x["set"]: x["size"] for x in s.STORE_SETS},
                         {"iphone-6.9": (1320, 2868), "iphone-6.5": (1242, 2688), "ipad-13": (2064, 2752)})

    def test_complete_set_passes(self):
        with tempfile.TemporaryDirectory() as d:
            fill(d)
            self.assertEqual(s.verify_store(d), [])

    def test_missing_scene_fails(self):
        with tempfile.TemporaryDirectory() as d:
            fill(d, skip=("ipad-13", "bridge"))
            problems = s.verify_store(d)
            self.assertEqual(len(problems), 1)
            self.assertIn("ipad-13", problems[0])
            self.assertIn("bridge", problems[0])

    def test_only_set_verification_ignores_other_sets(self):
        with tempfile.TemporaryDirectory() as d:
            fill(d, skip=("iphone-6.9", "chats"))
            only = [x for x in s.STORE_SETS if x["set"] == "ipad-13"]
            self.assertEqual(s.verify_store(d, only), [])
            self.assertTrue(s.verify_store(d))

    def test_wrong_pixel_size_fails(self):
        with tempfile.TemporaryDirectory() as d:
            fill(d, wrong_size=("iphone-6.9", "fleet"))
            self.assertTrue(any("1319x2868" in p for p in s.verify_store(d)))

    def test_store_mode_exits_nonzero_on_missing_scene_without_simulator(self):
        with tempfile.TemporaryDirectory() as d:
            fill(d, skip=("iphone-6.5", "chats"))
            self.assertEqual(s.main(["--store", "--verify-only", "--out", d]), 1)
        with tempfile.TemporaryDirectory() as d:
            fill(d)
            self.assertEqual(s.main(["--store", "--verify-only", "--out", d]), 0)


class SimulatorHygieneTest(unittest.TestCase):
    def setUp(self):
        self.calls = []
        self._run, self._shut, self._still = s.run, s.shutdown, s.still_running
        s.OURS.clear()
        s.still_running = lambda udids: []
        s.run = lambda cmd, **kw: self.calls.append(cmd) or ""
        s.shutdown = lambda udid: self.calls.append(["shutdown", udid])

    def tearDown(self):
        s.run, s.shutdown, s.still_running = self._run, self._shut, self._still
        s.OURS.clear()

    def test_every_booted_device_is_shut_down_one_at_a_time(self):
        for udid in ("A", "B", "C"):
            with s.booted_device(udid, "Shutdown"):
                booted = [c for c in self.calls if c[:3] == ["xcrun", "simctl", "boot"]]
                downs = [c for c in self.calls if c[0] == "shutdown"]
                self.assertEqual(len(booted) - len(downs), 1)  # never two up at once
        self.assertEqual([c[1] for c in self.calls if c[0] == "shutdown"], ["A", "B", "C"])

    def test_shutdown_happens_on_failure_and_kill(self):
        for exc in (RuntimeError, SystemExit):
            self.calls.clear()
            with self.assertRaises(exc):
                with s.booted_device("X", "Shutdown"):
                    raise exc()
            self.assertIn(["shutdown", "X"], self.calls)

    def test_already_booted_device_is_left_alone(self):
        with s.booted_device("Y", "Booted"):
            pass
        self.assertNotIn(["shutdown", "Y"], self.calls)
        self.assertFalse([c for c in self.calls if c[:3] == ["xcrun", "simctl", "boot"]])

    def test_refuses_next_set_while_an_earlier_one_still_runs(self):
        with s.booted_device("A", "Shutdown"):
            pass
        s.still_running = lambda udids: ["A"]  # shutdown did not take
        self.calls.clear()
        with self.assertRaises(SystemExit):
            with s.booted_device("B", "Shutdown"):
                self.fail("must not boot B")
        self.assertFalse([c for c in self.calls if c[:3] == ["xcrun", "simctl", "boot"]])

    def test_load_is_rechecked_before_each_set(self):
        loads = iter([(10.0, 0, 0), (150.0, 0, 0)])
        real = os.getloadavg
        os.getloadavg = lambda: next(loads)
        try:
            with s.booted_device("A", "Shutdown"):
                pass
            self.calls.clear()
            with self.assertRaises(SystemExit):
                with s.booted_device("B", "Shutdown"):
                    self.fail("must not boot B under load 150")
        finally:
            os.getloadavg = real
        self.assertFalse([c for c in self.calls if c[:3] == ["xcrun", "simctl", "boot"]])

    def test_load_gate(self):
        self.assertIsNotNone(s.load_refusal(100.0))
        self.assertIsNotNone(s.load_refusal(808.0))
        self.assertIsNone(s.load_refusal(99.0))


if __name__ == "__main__":
    unittest.main()
