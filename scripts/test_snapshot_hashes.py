"""Tests for scripts/snapshot_hashes.py (Mission m-e0a9666c).

Synthesizes small PNGs with the standard library so no render is needed. The
planted-change control: recoloring exactly one view must list exactly that view;
an unchanged rerun lists none.
"""
import os
import struct
import sys
import tempfile
import unittest
import zlib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import snapshot_hashes as sh


def write_png(path, w, h, pixel):
    raw = b"".join(b"\x00" + b"".join(bytes(pixel(x, y)) for x in range(w)) for y in range(h))

    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body))

    data = (b"\x89PNG\r\n\x1a\n"
            + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw))
            + chunk(b"IEND", b""))
    with open(path, "wb") as f:
        f.write(data)


def half(color_left, color_right):
    return lambda x, y: color_left if x < 16 else color_right


class SnapshotHashTests(unittest.TestCase):
    def setUp(self):
        self._on_main = sh.on_main
        sh.on_main = lambda: False  # never depend on the branch the test runs on
        self.addCleanup(setattr, sh, "on_main", self._on_main)
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = os.path.join(self.tmp.name, "snaps")
        os.makedirs(self.dir)
        self.manifest = os.path.join(self.tmp.name, "manifest.txt")
        write_png(os.path.join(self.dir, "a-view.png"), 32, 32, half((20, 20, 20), (200, 200, 200)))
        write_png(os.path.join(self.dir, "b-view.png"), 32, 32, half((200, 30, 30), (30, 30, 200)))
        write_png(os.path.join(self.dir, "c-view.png"), 32, 32, lambda x, y: (90, 90, 90))

    def tearDown(self):
        self.tmp.cleanup()

    def test_unchanged_run_lists_none(self):
        sh.write_manifest(self.manifest, sh.scan(self.dir))
        changed = sh.changed_views(sh.read_manifest(self.manifest), sh.scan(self.dir))
        self.assertEqual(changed, [])

    def test_planted_color_change_lists_exactly_that_view(self):
        sh.write_manifest(self.manifest, sh.scan(self.dir))
        # Same layout, one view's colors changed (red/blue become green/blue).
        write_png(os.path.join(self.dir, "b-view.png"), 32, 32, half((30, 200, 30), (30, 30, 200)))
        changed = sh.changed_views(sh.read_manifest(self.manifest), sh.scan(self.dir))
        self.assertEqual(changed, ["b-view"])

    def test_new_and_removed_views_are_reported_separately_not_as_changed(self):
        sh.write_manifest(self.manifest, sh.scan(self.dir))
        os.remove(os.path.join(self.dir, "c-view.png"))
        write_png(os.path.join(self.dir, "d-view.png"), 32, 32, lambda x, y: (1, 2, 3))
        old, new = sh.read_manifest(self.manifest), sh.scan(self.dir)
        self.assertEqual(sh.changed_views(old, new), [])
        self.assertEqual(sh.added_views(old, new), ["d-view"])
        self.assertEqual(sh.removed_views(old, new), ["c-view"])

    def test_report_never_blocks(self):
        sh.write_manifest(self.manifest, sh.scan(self.dir))
        write_png(os.path.join(self.dir, "a-view.png"), 32, 32, lambda x, y: (0, 255, 0))
        self.assertEqual(sh.main([self.dir, "--manifest", self.manifest]), 0)

    def test_non_main_run_does_not_overwrite_baseline(self):
        sh.write_manifest(self.manifest, sh.scan(self.dir))
        before = open(self.manifest).read()
        write_png(os.path.join(self.dir, "a-view.png"), 32, 32, lambda x, y: (0, 255, 0))
        sh.main([self.dir, "--manifest", self.manifest])
        self.assertEqual(open(self.manifest).read(), before)
        sh.main([self.dir, "--manifest", self.manifest, "--record"])
        self.assertNotEqual(open(self.manifest).read(), before)


if __name__ == "__main__":
    unittest.main()
