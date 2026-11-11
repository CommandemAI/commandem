"""Pure summary acceptance controls. No app, build, permission or provider."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("capture_family_media", Path(__file__).with_name("capture_family_media.py"))
capture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(capture)


class SummaryTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.output = Path(self.temp.name)
        self.summary = {"schema_version": 1, "images": [
            {"name": name, "source": "external-window-composited", "opaque_fraction": 0.99}
            for name in capture.EXPECTED]}
        # Structural test sentinels only, never screenshot evidence.
        for name in capture.EXPECTED:
            (self.output / (name + ".png")).write_bytes(b"\x89PNG\r\n\x1a\nstructural-test-only")
        self.write()

    def write(self):
        (self.output / "CAPTURE_SUMMARY.json").write_text(json.dumps(self.summary))

    def test_complete_composited_summary_is_accepted(self):
        self.assertEqual(capture.validate_summary(self.output), self.summary)

    def test_incomplete_or_fallback_never_passes(self):
        for source, fraction in [("cacheDisplay", 0.99), ("external-window-composited", 0.26),
                                 ("external-window-composited", float("nan")), ("external-window-composited", True)]:
            with self.subTest(source=source, fraction=fraction):
                self.summary["images"][0].update(source=source, opaque_fraction=fraction)
                self.write()
                with self.assertRaises(ValueError):
                    capture.validate_summary(self.output)

    def test_missing_duplicate_or_wrong_order_refused(self):
        original = self.summary["images"][:]
        for rows in [original[:-1], [original[0], *original[:-1]], list(reversed(original))]:
            with self.subTest(rows=len(rows)):
                self.summary["images"] = rows
                self.write()
                with self.assertRaises(ValueError):
                    capture.validate_summary(self.output)

    def test_missing_or_extra_png_refused(self):
        png = self.output / (capture.EXPECTED[0] + ".png")
        png.rename(self.output / "unexpected.png")
        with self.assertRaises(ValueError):
            capture.validate_summary(self.output)

    def test_request_binds_actual_child_order_and_expected_name(self):
        request = {"schema_version": 1, "name": capture.EXPECTED[0],
                   "window_id": 123, "process_id": 456, "ordinal": 1}
        self.assertEqual(capture.validate_request(request, 456, 1), request)
        for key, bad in [("process_id", 999), ("window_id", 0), ("window_id", True),
                         ("ordinal", 2), ("name", "other"), ("schema_version", True)]:
            with self.subTest(key=key, bad=bad):
                with self.assertRaises(ValueError):
                    capture.validate_request({**request, key: bad}, 456, 1)

    def test_reused_output_is_never_overwritten(self):
        before = (self.output / "CAPTURE_SUMMARY.json").read_bytes()
        with self.assertRaises(FileExistsError):
            self.output.mkdir(mode=0o700)
        self.assertEqual((self.output / "CAPTURE_SUMMARY.json").read_bytes(), before)


if __name__ == "__main__":
    unittest.main()
