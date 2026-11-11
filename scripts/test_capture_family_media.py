"""Pure summary acceptance controls. No app, build, permission or provider."""
import importlib.util
import json
import struct
import zlib
from pathlib import Path
import tempfile
import time
from types import SimpleNamespace
from unittest import mock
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
            {"name": name, "source": "external-window-composited", "opaque_fraction": 0.99,
             "opaque": 0.99, "width": 1500, "height": 900, "complete": True}
            for name in capture.EXPECTED]}
        # Structural test sentinels only, never screenshot evidence.
        ihdr = b"IHDR" + struct.pack(">IIBBBBB", 1500, 900, 8, 6, 0, 0, 0)
        self.header = b"\x89PNG\r\n\x1a\n" + struct.pack(">I", 13) + ihdr + struct.pack(">I", zlib.crc32(ihdr))
        for name in capture.EXPECTED:
            (self.output / (name + ".png")).write_bytes(self.header)
        self.write()

    def write(self):
        (self.output / "CAPTURE_SUMMARY.json").write_text(json.dumps(self.summary))

    def test_content_crop_refuses_unreviewed_geometry_before_image_processing(self):
        run = self.output / "crop-run"
        run.mkdir()
        with mock.patch.object(capture.subprocess, "run") as processor:
            with self.assertRaisesRegex(ValueError, "reviewed 1500x929"):
                capture.content_crops(run, self.output)
            processor.assert_not_called()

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
        self.assertEqual(capture.validate_request(request, 456, 1, "light"), request)
        for key, bad in [("process_id", 999), ("window_id", 0), ("window_id", True),
                         ("ordinal", 2), ("name", "other"), ("schema_version", True)]:
            with self.subTest(key=key, bad=bad):
                with self.assertRaises(ValueError):
                    capture.validate_request({**request, key: bad}, 456, 1, "light")

    def test_measurement_and_real_ihdr_dimensions_must_match(self):
        original = self.summary["images"][0].copy()
        for field, bad in [("width", 1499), ("height", True), ("opaque", True),
                           ("opaque", 0.98), ("complete", False)]:
            with self.subTest(field=field):
                self.summary["images"][0] = {**original, field: bad}
                self.write()
                with self.assertRaises(ValueError):
                    capture.validate_summary(self.output)

    def test_fixed_theme_has_five_screens_and_refuses_other_theme(self):
        self.assertEqual(len(capture.expected_for_theme("light")), 5)
        self.assertEqual(len(capture.expected_for_theme("dark")), 5)
        request = {"schema_version": 1, "name": capture.expected_for_theme("dark")[0],
                   "window_id": 123, "process_id": 456, "ordinal": 1}
        self.assertEqual(capture.validate_request(request, 456, 1, "dark"), request)
        with self.assertRaises(ValueError):
            capture.validate_request(request, 456, 1, "light")
        with self.assertRaises(ValueError):
            capture.expected_for_theme("system")
        for theme in ("light", "dark"):
            output = self.output / theme
            output.mkdir()
            by_name = {row["name"]: row for row in self.summary["images"]}
            images = [by_name[name] for name in capture.expected_for_theme(theme)]
            (output / "CAPTURE_SUMMARY.json").write_text(json.dumps({"schema_version": 1, "images": images}))
            for row in images:
                (output / (row["name"] + ".png")).write_bytes(self.header)
            self.assertEqual(capture.validate_summary(output, theme)["images"], images)

    def test_history_is_last_and_partial_requires_named_failure(self):
        expected = capture.expected_for_theme("light")
        self.assertEqual([name.split("-")[1] for name in expected], ["01", "02", "03", "05", "04"])
        by_name = {row["name"]: row for row in self.summary["images"]}
        output = self.output / "partial"
        output.mkdir()
        rows = [by_name[name] for name in expected[:-1]]
        for row in rows:
            (output / (row["name"] + ".png")).write_bytes(self.header)
        summary = {"schema_version": 1, "images": rows,
                   "state_failures": [{"state": "saved-history", "error": "registration absent"}]}
        path = output / "CAPTURE_SUMMARY.json"
        path.write_text(json.dumps(summary))
        self.assertEqual(capture.validate_summary(output, "light", allow_history_failure=True), summary)
        with self.assertRaises(ValueError):
            capture.validate_summary(output, "light")
        summary["state_failures"][0]["state"] = "settings"
        path.write_text(json.dumps(summary))
        with self.assertRaises(ValueError):
            capture.validate_summary(output, "light", allow_history_failure=True)

    def test_readiness_has_no_pixels_and_never_satisfies_image_acceptance(self):
        output = self.output / "readiness"
        output.mkdir()
        rows = [{"name": name, "source": "readiness-only", "opaque_fraction": 0,
                 "opaque": 0, "width": 0, "height": 0, "complete": False}
                for name in capture.expected_for_theme("light")]
        summary = {"schema_version": 1, "readiness_only": True, "images": rows, "state_failures": []}
        path = output / "CAPTURE_SUMMARY.json"
        path.write_text(json.dumps(summary))
        self.assertEqual(capture.validate_readiness_summary(output, "light"), summary)
        with self.assertRaises(ValueError):
            capture.validate_summary(output, "light")
        rows[0]["complete"] = True
        path.write_text(json.dumps(summary))
        with self.assertRaises(ValueError):
            capture.validate_readiness_summary(output, "light")

    def test_readiness_ack_does_not_call_capture_or_create_png(self):
        output = self.output / "probe-ack"
        output.mkdir(mode=0o700)
        request = {"schema_version": 1, "name": capture.expected_for_theme("light")[0],
                   "window_id": 123, "process_id": 456, "ordinal": 1}
        path = output / "CAPTURE_REQUEST.json"
        path.write_text(json.dumps(request))
        path.chmod(0o600)
        with mock.patch.object(capture.subprocess, "run", side_effect=AssertionError("probe must not capture")):
            result = capture.request_image(output, SimpleNamespace(pid=456), None, 1,
                time.monotonic() + 1, None, "light", readiness_only=True)
        self.assertEqual(result, request)
        self.assertEqual(json.loads((output / "CAPTURE_ACK.json").read_text()),
                         {"schema_version": 1, "name": request["name"], "ordinal": 1, "readiness_only": True})
        self.assertEqual(list(output.glob("*.png")), [])

    def test_reused_output_is_never_overwritten(self):
        before = (self.output / "CAPTURE_SUMMARY.json").read_bytes()
        with self.assertRaises(FileExistsError):
            self.output.mkdir(mode=0o700)
        self.assertEqual((self.output / "CAPTURE_SUMMARY.json").read_bytes(), before)


if __name__ == "__main__":
    unittest.main()
