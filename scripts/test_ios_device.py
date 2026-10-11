#!/usr/bin/env python3
import importlib.util
import hashlib
import os
from pathlib import Path
import ssl
import subprocess
import tempfile
import unittest
from unittest.mock import patch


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

    def test_identity_name_alone_cannot_supply_a_team(self):
        output = f'1) {"A" * 40} "Apple Development: Fixture (A1B2C3D4E5)"\n'
        with self.assertRaisesRegex(ios_device.DeviceError, "certificate is missing"):
            ios_device.signing_teams(output)

    def test_malformed_identity_locator_is_an_explicit_refusal(self):
        with self.assertRaisesRegex(ios_device.DeviceError, "unsupported development identity"):
            ios_device.signing_teams('1) ABCDEF "Apple Development: Fixture (A1B2C3D4E5)"')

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


class SigningDiscoveryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.real_run = staticmethod(subprocess.run)
        cls.team = "A1B2C3D4E5"
        cls.suffix = "Z9Y8X7W6V5"
        cls.pem = cls.make_certificate(cls.team)
        cls.other_pem = cls.make_certificate("F6G7H8I9J0")
        cls.no_ou_pem = cls.make_certificate("")
        cls.duplicate_ou_pem = cls.make_certificate(cls.team + "/OU=" + cls.team)
        cls.malformed_ou_pem = cls.make_certificate(cls.team + " ")
        cls.fingerprint = cls.hash(cls.pem)
        cls.identity = cls.identity_for(cls.pem)

    @classmethod
    def make_certificate(cls, unit):
        return cls.real_run(
            ["/usr/bin/openssl", "req", "-new", "-x509", "-newkey", "ec",
             "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "/dev/null",
             "-days", "1", "-subj",
             f"/CN=Apple Development: Fixture ({cls.suffix})"
             + (f"/OU={unit}" if unit else "") + "/O=Fixture/C=US"],
            check=True, capture_output=True, text=True, timeout=10,
        ).stdout

    @staticmethod
    def hash(pem):
        return hashlib.sha1(ssl.PEM_cert_to_DER_cert(pem), usedforsecurity=False).hexdigest().upper()

    @classmethod
    def identity_for(cls, pem):
        return f'  1) {cls.hash(pem)} "Apple Development: Fixture ({cls.suffix})"\n'

    def select(self, identities=None, certificates=None, effect=None):
        self.calls = []

        def metadata(command, **kwargs):
            self.calls.append(command)
            if effect:
                outcome = effect(command, kwargs)
                if outcome is not None:
                    return outcome
            self.assertEqual(kwargs["timeout"], 10)
            if command == ["/usr/bin/security", "find-identity", "-v", "-p", "codesigning"]:
                return subprocess.CompletedProcess(
                    command, 0, self.identity if identities is None else identities, "",
                )
            if command == ["/usr/bin/security", "find-certificate", "-a", "-p"]:
                return subprocess.CompletedProcess(
                    command, 0, self.pem if certificates is None else certificates, "",
                )
            if command == ["/usr/bin/openssl", "x509", "-noout", "-subject", "-nameopt",
                           "sep_multiline,oid,esc_ctrl,esc_msb,esc_2253"]:
                allowed = {self.hash(p) for p in (self.pem, self.other_pem,
                                                 self.no_ou_pem, self.duplicate_ou_pem,
                                                 self.malformed_ou_pem)}
                self.assertTrue(self.hash(kwargs["input"]) in allowed,
                                "only an exact synthetic certificate may reach x509")
                return self.real_run(command, **kwargs)
            self.fail("unexpected metadata command")

        with patch.dict(os.environ, {"IOS_DEVELOPMENT_TEAM": ""}), \
                patch.object(ios_device, "project_signing_teams", return_value=[]), \
                patch.object(ios_device.subprocess, "run", side_effect=metadata):
            return ios_device.signing_team()

    def test_valid_certificate_ou_wins_over_different_common_name_suffix(self):
        self.assertEqual(self.select(), self.team)
        self.assertEqual(sum(c[:2] == ["/usr/bin/openssl", "x509"] for c in self.calls), 1)

    def test_unrelated_certificate_cannot_supply_a_team(self):
        with self.assertRaisesRegex(ios_device.DeviceError, "certificate is missing"):
            self.select(certificates=self.other_pem)
        self.assertFalse(any(c[0] == "/usr/bin/openssl" for c in self.calls))

    def test_unresolved_candidate_refuses_even_with_another_valid_team(self):
        with self.assertRaisesRegex(ios_device.DeviceError, "certificate is missing"):
            self.select(identities=self.identity + self.identity_for(self.other_pem))

    def test_same_team_and_duplicate_certificates_deduplicate(self):
        self.assertEqual(self.select(identities=self.identity * 2, certificates=self.pem * 2), self.team)
        self.assertEqual(sum(c[0] == "/usr/bin/openssl" for c in self.calls), 1)

    def test_identity_hash_case_does_not_change_the_certificate_match(self):
        self.assertEqual(self.select(identities=self.identity.replace(
            self.fingerprint, self.fingerprint.lower(),
        )), self.team)

    def test_multiple_certificate_teams_require_explicit_choice(self):
        with self.assertRaisesRegex(ios_device.DeviceError, "multiple Apple Development teams"):
            self.select(identities=self.identity + self.identity_for(self.other_pem),
                        certificates=self.pem + self.other_pem)

    def test_non_development_identity_and_certificate_do_not_add_a_team(self):
        other = self.identity_for(self.other_pem).replace("Apple Development:", "Developer ID Application:")
        self.assertEqual(self.select(identities=self.identity + other,
                                     certificates=self.pem + self.other_pem), self.team)
        self.assertEqual(sum(c[0] == "/usr/bin/openssl" for c in self.calls), 1)

    def test_real_certificate_missing_duplicate_or_malformed_ou_refuses(self):
        for kind, pem in (("missing", self.no_ou_pem), ("duplicate", self.duplicate_ou_pem),
                          ("trailing-space", self.malformed_ou_pem)):
            with self.subTest(kind=kind), \
                    self.assertRaisesRegex(ios_device.DeviceError, "unambiguous Team OU"):
                self.select(identities=self.identity_for(pem), certificates=pem)

    def test_subject_guard_refuses_missing_malformed_ambiguous_or_wrong_format(self):
        for subject in (
            "subject=\n    2.5.4.3=Fixture (A1B2C3D4E5)\n",
            "subject=\n    2.5.4.11=lowercase0\n",
            "subject=\n    2.5.4.11=A1B2C3D4E5 \n",
            "subject=\n    2.5.4.11= A1B2C3D4E5\n",
            "subject=\n    2.5.4.11=A1B2C3D4E5\n    2.5.4.11=F6G7H8I9J0\n",
            "subject=\n    2.5.4.11=A1B2C3D4E5 + 2.5.4.3=Fixture\n",
            "issuer=\n    2.5.4.11=A1B2C3D4E5\n",
            "subject=OU=A1B2C3D4E5,CN=Fixture\n",
            "subject=\n    2.5.4.3=Fixture\\n2.5.4.11=A1B2C3D4E5\n",
        ):
            with self.subTest(subject=subject), self.assertRaises(ios_device.DeviceError):
                ios_device.certificate_team(subject)

    def test_explicit_team_avoids_project_and_keychain_reads(self):
        with patch.dict(os.environ, {"IOS_DEVELOPMENT_TEAM": self.team}), \
                patch.object(ios_device, "project_signing_teams") as project, \
                patch.object(ios_device.subprocess, "run") as commands:
            self.assertEqual(ios_device.signing_team(), self.team)
            project.assert_not_called()
            commands.assert_not_called()

    def test_unique_or_ambiguous_project_selection_avoids_keychain(self):
        with patch.dict(os.environ, {"IOS_DEVELOPMENT_TEAM": ""}), \
                patch.object(ios_device.subprocess, "run") as commands:
            with patch.object(ios_device, "project_signing_teams", return_value=[self.team]):
                self.assertEqual(ios_device.signing_team(), self.team)
            with patch.object(ios_device, "project_signing_teams", return_value=[self.team, "F6G7H8I9J0"]):
                with self.assertRaisesRegex(ios_device.DeviceError, "multiple Teams"):
                    ios_device.signing_team()
            commands.assert_not_called()

    def test_empty_identity_inventory_refuses_without_certificate_read(self):
        with self.assertRaisesRegex(ios_device.DeviceError, "no Apple Development signing identity"):
            self.select(identities="0 valid identities found\n")
        self.assertEqual(len(self.calls), 1)

    def test_metadata_failure_timeout_and_missing_tool_do_not_leak_payloads(self):
        for failure in ("nonzero", "timeout", "missing"):
            def fail(command, kwargs):
                if failure == "nonzero":
                    return subprocess.CompletedProcess(command, 1, "private-certificate", "private-account")
                if failure == "timeout":
                    raise subprocess.TimeoutExpired(command, 10, output="private-certificate", stderr="private-account")
                raise FileNotFoundError("private-account")

            with self.subTest(failure=failure), self.assertRaises(ios_device.DeviceError) as caught:
                self.select(effect=fail)
            self.assertNotIn("private", str(caught.exception))
            self.assertIn("IOS_DEVELOPMENT_TEAM", str(caught.exception))

    def test_x509_failure_stops_before_team_selection_without_raw_output(self):
        def fail(command, kwargs):
            if command[0] == "/usr/bin/openssl":
                return subprocess.CompletedProcess(command, 1, "private-certificate", "private-account")
            return None

        with self.assertRaisesRegex(ios_device.DeviceError, "metadata command failed") as caught:
            self.select(effect=fail)
        self.assertNotIn("private", str(caught.exception))

    def test_metadata_bounds_refuse_without_a_certificate_parser(self):
        with patch.object(ios_device.subprocess, "run") as commands:
            for identities, certificates in (
                ("x" * (64 * 1024 + 1), ""),
                (self.identity, "x" * (4 * 1024 * 1024 + 1)),
                (self.identity, self.pem * 257),
                ("".join(f'{i}) {i:040X} "Apple Development: Fixture"\n'
                         for i in range(33)), ""),
            ):
                with self.subTest(bytes=len(identities) + len(certificates)), \
                        self.assertRaises(ios_device.DeviceError):
                    ios_device.signing_teams(identities, certificates)
            commands.assert_not_called()


if __name__ == "__main__":
    unittest.main()
