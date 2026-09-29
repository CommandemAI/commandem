import importlib.util
from pathlib import Path
import struct
import tempfile
import unittest


SPEC = importlib.util.spec_from_file_location("ios_duo", Path(__file__).with_name("ios_duo.py"))
ios_duo = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(ios_duo)


class RuntimeSelectionTests(unittest.TestCase):
    @staticmethod
    def supports_duo(**values):
        return {
            "supportedDeviceTypes": [{"identifier": ios_duo.DEVICE_TYPE}],
            **values,
        }

    def test_rejects_runtime_below_device_minimum(self):
        runtimes = [
            self.supports_duo(platform="iOS", version="26.5", identifier="old"),
            self.supports_duo(platform="watchOS", version="27.1", identifier="watch"),
        ]
        self.assertEqual(ios_duo.compatible_runtimes(runtimes, "27.1"), [])

    def test_selects_lowest_compatible_available_ios_runtime(self):
        runtimes = [
            self.supports_duo(platform="iOS", version="28.0", identifier="future"),
            self.supports_duo(platform="iOS", version="27.1", identifier="duo"),
            self.supports_duo(platform="iOS", version="27.2", identifier="offline", isAvailable=False),
        ]
        selected = ios_duo.compatible_runtimes(runtimes, "27.1")
        self.assertEqual([item["identifier"] for item in selected], ["duo", "future"])

    def test_rejects_new_enough_runtime_that_omits_duo_support(self):
        runtimes = [{
            "platform": "iOS", "version": "27.2", "identifier": "ordinary-only",
            "supportedDeviceTypes": [{"identifier": "ordinary-phone"}],
        }]
        self.assertEqual(ios_duo.compatible_runtimes(runtimes, "27.1"), [])

    def test_matches_only_a_duo_device_in_the_selected_runtime(self):
        devices = {
            "runtime": [
                {"udid": "phone", "deviceTypeIdentifier": "ordinary"},
                {"udid": "duo", "deviceTypeIdentifier": ios_duo.DEVICE_TYPE},
            ],
            "other": [{"udid": "wrong", "deviceTypeIdentifier": ios_duo.DEVICE_TYPE}],
        }
        self.assertEqual(ios_duo.matching_device(devices, "runtime")["udid"], "duo")


class EvidenceTests(unittest.TestCase):
    def test_png_dimensions_require_a_real_png_header(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "shot.png"
            path.write_bytes(
                b"\x89PNG\r\n\x1a\n" + struct.pack(">I", 13) + b"IHDR"
                + struct.pack(">II", 1170, 2532) + b"\x08\x06\x00\x00\x00"
            )
            self.assertEqual(ios_duo.png_dimensions(path), (1170, 2532))

    def test_pose_matrix_covers_every_required_configuration(self):
        self.assertEqual(set(ios_duo.POSES), {
            "closed-portrait", "closed-landscape", "open-portrait", "open-landscape",
            "book", "tabletop", "split-left", "split-right",
        })


if __name__ == "__main__":
    unittest.main()
