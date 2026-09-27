#!/usr/bin/env python3
import importlib.util
from pathlib import Path
import tempfile
import unittest


SPEC = importlib.util.spec_from_file_location(
    "ios_device", Path(__file__).with_name("ios_device.py")
)
ios_device = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(ios_device)


def record(*, name="Test Phone", udid="PHONE-1", transport="localNetwork", reality="physical"):
    return {
        "identifier": "CORE-" + udid,
        "properties": {
            "hardware": {
                "platform": "iOS", "reality": reality, "deviceType": "iPhone",
                "marketingName": "Test iPhone", "udid": udid,
            },
            "connection": {
                "pairingState": "paired", "state": "connected",
                "transportType": transport, "tunnelIPAddressString": "fd00::1",
            },
            "state": {
                "name": name, "developerModeStatus": {"enabled": {"mode": 1}},
            },
            "software": {"osVersionNumber": {"stringValue": "27.2"}},
        },
    }


class DeviceSelectionTests(unittest.TestCase):
    def payload(self, *items):
        return {"result": {"devices": list(items)}}

    def test_selects_only_connected_physical_ios_device(self):
        phone = record()
        simulator = record(udid="SIM-1", transport="sameMachine", reality="simulated")
        selected = ios_device.choose_device(self.payload(simulator, phone))
        self.assertEqual(selected["udid"], "PHONE-1")
        self.assertEqual(selected["transport"], "localNetwork")
        self.assertEqual(selected["tunnel"], "connected")

    def test_multiple_devices_require_explicit_selector(self):
        payload = self.payload(record(), record(name="Spare", udid="PHONE-2"))
        with self.assertRaisesRegex(ios_device.DeviceError, "multiple"):
            ios_device.choose_device(payload)
        self.assertEqual(ios_device.choose_device(payload, "PHONE-2")["name"], "Spare")

    def test_legacy_devicectl_shape_remains_supported(self):
        legacy = {
            "identifier": "LEGACY-1",
            "hardwareProperties": {"platform": "iOS", "deviceType": "iPhone", "udid": "PHONE-L"},
            "connectionProperties": {
                "pairingState": "paired", "state": "connected",
                "transportType": "wired", "tunnelState": "connected",
            },
            "deviceProperties": {"name": "Legacy", "developerModeStatus": "enabled"},
        }
        selected = ios_device.choose_device(self.payload(legacy))
        self.assertEqual(selected["udid"], "PHONE-L")
        self.assertTrue(selected["developer_mode"])

    def test_unavailable_device_is_explained(self):
        with self.assertRaisesRegex(ios_device.DeviceError, "wake the phone"):
            ios_device.choose_device(self.payload())

    def test_signing_team_parser_discards_identity_names(self):
        output = """
          1) ABCDEF \"Apple Development: Example Person (A1B2C3D4E5)\"
          2) FEDCBA \"Apple Development: Another Identity (A1B2C3D4E5)\"
        """
        self.assertEqual(ios_device.signing_teams(output), ["A1B2C3D4E5"])

    def test_multiple_signing_teams_remain_an_explicit_choice(self):
        output = """
        Apple Development: First (A1B2C3D4E5)
        Apple Development: Second (F6G7H8I9J0)
        """
        self.assertEqual(
            ios_device.signing_teams(output),
            ["A1B2C3D4E5", "F6G7H8I9J0"],
        )

    def test_reads_team_selected_in_generated_xcode_project(self):
        with tempfile.TemporaryDirectory() as root:
            project = Path(root) / "Commandem.xcodeproj"
            project.mkdir()
            (project / "project.pbxproj").write_text(
                "DEVELOPMENT_TEAM = A1B2C3D4E5;\n"
                "DEVELOPMENT_TEAM = A1B2C3D4E5;\n"
            )
            self.assertEqual(
                ios_device.project_signing_teams(project),
                ["A1B2C3D4E5"],
            )

    def test_generated_project_without_team_is_ignored(self):
        with tempfile.TemporaryDirectory() as root:
            project = Path(root) / "Commandem.xcodeproj"
            project.mkdir()
            (project / "project.pbxproj").write_text("DEVELOPMENT_TEAM = \"\";\n")
            self.assertEqual(ios_device.project_signing_teams(project), [])

    def test_restores_local_team_to_every_generated_target(self):
        with tempfile.TemporaryDirectory() as root:
            project = Path(root) / "Commandem.xcodeproj"
            project.mkdir()
            settings = project / "project.pbxproj"
            settings.write_text(
                "DEVELOPMENT_TEAM = \"\";\n"
                "DEVELOPMENT_TEAM = \"\";\n"
                "DEVELOPMENT_TEAM = \"\";\n"
            )
            ios_device.apply_project_signing_team("A1B2C3D4E5", project)
            self.assertEqual(
                settings.read_text().count("DEVELOPMENT_TEAM = A1B2C3D4E5;"),
                3,
            )
            self.assertEqual(ios_device.project_signing_teams(project), ["A1B2C3D4E5"])

    def test_failed_xcode_output_redacts_local_signing_and_device_identity(self):
        device = {
            "udid": "00001234-DEVICE-ID",
            "core_id": "CORE-PRIVATE-ID",
            "name": "Owner Phone",
        }
        output = """
        Signing Identity: Apple Development: Example Person (A1B2C3D4E5)
        Account owner@example.com cannot sign Owner Phone
        destination id=00001234-DEVICE-ID core=CORE-PRIVATE-ID
        error: provisioning profile is unavailable
        """
        sanitized = ios_device.sanitize_xcode_output(output, device, "A1B2C3D4E5")
        for private_value in (
            "Example Person", "A1B2C3D4E5", "owner@example.com",
            "Owner Phone", "00001234-DEVICE-ID", "CORE-PRIVATE-ID",
        ):
            self.assertNotIn(private_value, sanitized)
        self.assertIn("error: provisioning profile is unavailable", sanitized)


if __name__ == "__main__":
    unittest.main()
