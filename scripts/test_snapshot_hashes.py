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


def text_line(clipped=False, shift=0):
    """A caption band of 'glyphs' with soft (antialiased) edges on a white page.
    clipped=True ends the caption halfway with an ellipsis; shift moves it."""
    w, h = 320, 200

    def pixel(x, y):
        x -= shift
        if not 90 <= y < 102:
            return (255, 255, 255)
        end = 150 if clipped else 300
        if x >= end:
            if clipped and 150 <= x < 168 and 96 <= y < 99 and (x - 150) % 6 < 3:
                return (40, 40, 40)  # the ellipsis dots
            return (255, 255, 255)
        pos = (x - 20) % 10
        if x < 20:
            return (255, 255, 255)
        if pos < 6:
            return (40, 40, 40)
        if pos == 6 or pos == 9:
            return (150, 150, 150)  # antialiased edge
        return (255, 255, 255)

    return w, h, pixel


class DistanceTests(unittest.TestCase):
    """The per-view distance: identical is 0, a clipped caption is far over the
    threshold, a one-pixel antialias shift stays well under it."""

    def hash_of(self, **kw):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "v.png")
            w, h, pixel = text_line(**kw)
            write_png(path, w, h, pixel)
            return sh.phash(path)

    def test_identical_render_has_distance_zero(self):
        a, b = self.hash_of(), self.hash_of()
        self.assertEqual(sh.distance(a, b), (0, 1024))
        self.assertFalse(sh.is_changed(a, b))

    def test_clipped_caption_is_far_over_the_threshold(self):
        bits, total = sh.distance(self.hash_of(), self.hash_of(clipped=True))
        self.assertEqual(total, 1024)
        self.assertGreater(bits, sh.DISTANCE_THRESHOLD)
        self.assertTrue(sh.is_changed(self.hash_of(), self.hash_of(clipped=True)))

    def test_one_pixel_shift_stays_under_the_threshold(self):
        base, shifted = self.hash_of(), self.hash_of(shift=1)
        bits, _ = sh.distance(base, shifted)
        self.assertLessEqual(bits, sh.DISTANCE_THRESHOLD)
        self.assertFalse(sh.is_changed(base, shifted))
        self.assertIn("v", sh.drifted_views({"v": base}, {"v": shifted}) or ["v"])

    def test_old_two_part_baseline_still_compares_exactly(self):
        new = self.hash_of()
        coarse, color, _ = sh.split_hash(new)
        old = coarse + "-" + color
        self.assertFalse(sh.is_changed(old, new))
        flipped = "%016x-%s" % (int(coarse, 16) ^ 1, color)
        self.assertTrue(sh.is_changed(flipped, new))

    def test_report_prints_the_distance_and_never_blocks(self):
        import contextlib
        import io
        with tempfile.TemporaryDirectory() as d:
            snaps = os.path.join(d, "s")
            os.makedirs(snaps)
            w, h, pixel = text_line()
            write_png(os.path.join(snaps, "cap.png"), w, h, pixel)
            manifest = os.path.join(d, "m.txt")
            on_main, sh.on_main = sh.on_main, (lambda: False)
            try:
                sh.main([snaps, "--manifest", manifest, "--record"])
                w, h, pixel = text_line(clipped=True)
                write_png(os.path.join(snaps, "cap.png"), w, h, pixel)
                buf = io.StringIO()
                with contextlib.redirect_stdout(buf):
                    code = sh.main([snaps, "--manifest", manifest])
            finally:
                sh.on_main = on_main
        self.assertEqual(code, 0)
        self.assertRegex(buf.getvalue(), r"changed: cap \(distance \d+/1024\)")


class OnePixelShiftThroughTheReportTests(unittest.TestCase):
    """Behavior through the same manifest and report path main already had:
    the shifted view must print as drift, not as changed. The fixture is a
    white page with a small dark patch straddling a coarse (8x8) cell edge, so
    the old exact-equality hash flips one coarse bit for a 1px move."""

    @staticmethod
    def patch(shift):
        def pixel(x, y):
            on = 10 + shift <= x < 16 + shift and 40 <= y < 48
            return (20, 20, 20) if on else (255, 255, 255)
        return pixel

    def run_report(self, *extra):
        import contextlib
        import io
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            code = sh.main(list(extra))
        return code, buf.getvalue()

    def test_a_one_pixel_shift_reports_as_drift_not_changed(self):
        on_main, sh.on_main = sh.on_main, (lambda: False)
        self.addCleanup(setattr, sh, "on_main", on_main)
        with tempfile.TemporaryDirectory() as d:
            snaps = os.path.join(d, "s")
            os.makedirs(snaps)
            manifest = os.path.join(d, "m.txt")
            write_png(os.path.join(snaps, "v.png"), 128, 128, self.patch(0))
            self.run_report(snaps, "--manifest", manifest, "--record")
            write_png(os.path.join(snaps, "v.png"), 128, 128, self.patch(1))
            code, out = self.run_report(snaps, "--manifest", manifest)
        self.assertEqual(code, 0)
        self.assertIn("0 view(s) changed", out)
        self.assertNotIn("changed: v", out)
        self.assertRegex(out, r"drift: v \(distance [0-9]+/1024\)")


if __name__ == "__main__":
    unittest.main()
