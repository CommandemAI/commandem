#!/usr/bin/env python3
"""Structural parser controls only: fabricated bytes are never compiled/run."""
import contextlib
import hashlib
import io
import json
import os
from pathlib import Path
import stat
import struct
import tempfile
import unittest
from unittest import mock

import check_debug_app_test_driver_absence as gate


def fixture(*, debug=False, payload=b"", cpu=0x0100000C, endian="<",
            symbol=None, kind=0x0F, section=1):
    """Make shape-only MH_EXECUTE bytes with code, LC_MAIN and LC_SYMTAB."""
    if symbol is None:
        symbol = b"_$sAppTestDriverRegistry" if debug else b"_main"
    if debug:
        payload += gate.MARKER + b"\0"
    command_bytes = 152 + 24 + 24
    code_offset = 32 + command_bytes
    code = b"\xc0\x03\x5f\xd6"  # opaque nonzero bytes; never an executable file
    symbol_offset = code_offset + len(code)
    string_offset = symbol_offset + 16
    strings = b"\0" + symbol + b"\0"
    total_size = string_offset + len(strings) + len(payload)
    header = struct.pack(endian + "8I", 0xFEEDFACF, cpu, 0, 2, 3,
                         command_bytes, 0, 0)
    segment = struct.pack(endian + "II16sQQQQIIII", 0x19, 152, b"__TEXT",
                          0x1000, total_size, 0, total_size, 7, 5, 1, 0)
    text = struct.pack(endian + "16s16sQQIIIIIIII", b"__text", b"__TEXT",
                       0x1000 + code_offset, len(code), code_offset,
                       2, 0, 0, 0x80000400, 0, 0, 0)
    entry = struct.pack(endian + "IIQQ", 0x80000028, 24, code_offset, 0)
    table = struct.pack(endian + "6I", 2, 24, symbol_offset, 1,
                        string_offset, len(strings))
    symbol_row = struct.pack(endian + "IBBHQ", 1, kind, section, 0,
                             0x1000 + code_offset)
    return header + segment + text + entry + table + code + symbol_row + strings + payload


def mutate(data, offset, fmt, *values):
    data = bytearray(data)
    struct.pack_into(fmt, data, offset, *values)
    return bytes(data)


def symbol_capacity_fixture(count):
    """Physically valid nlist range; extra entries are undefined zero rows."""
    data = fixture()
    symbols = data[236:252] + bytes((count - 1) * 16)
    value = data[:236] + symbols + data[252:]
    value = mutate(value, 208 + 12, "<I", count)
    value = mutate(value, 208 + 16, "<I", 236 + 16 * count)
    value = mutate(value, 32 + 32, "<Q", len(value))
    return mutate(value, 32 + 48, "<Q", len(value))


def fat_fixture(parts, *, wide=False, endian=">", padding=b""):
    item_size = 32 if wide else 20
    cursor = 8 + item_size * len(parts) + len(padding)
    records = []
    for cpu, part in parts:
        records.append(struct.pack(endian + ("IIQQII" if wide else "IIIII"),
                                   cpu, 0, cursor, len(part), 0, *([0] if wide else [])))
        cursor += len(part)
    magic = 0xCAFEBABF if wide else 0xCAFEBABE
    return struct.pack(endian + "II", magic, len(parts)) + b"".join(records) + padding + b"".join(part for _, part in parts)


class ArtifactGateTests(unittest.TestCase):
    def setUp(self):
        # Tests use private temporary files; no file receives executable bits.
        self.temp = tempfile.TemporaryDirectory(prefix="test-driver-parser-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.debug = self.write("debug-shape", fixture(debug=True))
        self.release = self.write("release-shape", fixture())

    def write(self, name, data):
        path = self.root / name
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
        try:
            info = os.fstat(fd)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1:
                raise ValueError("fixture_regular_owned_single_link_file_required")
            os.fchmod(fd, 0o600)
            os.ftruncate(fd, 0)
            with os.fdopen(fd, "wb", closefd=False) as stream:
                stream.write(data)
        finally:
            os.close(fd)
        return str(path)

    def pair(self, debug=None, release=None):
        return gate.inspect_pair(debug or self.debug, release or self.release)

    def invalid(self, data, reason=None, *, debug=False):
        path = self.write("invalid-shape", data)
        with self.assertRaises(gate.EvidenceError) as raised:
            self.pair(debug=path) if debug else self.pair(release=path)
        if reason:
            self.assertEqual(raised.exception.reason, reason)

    def test_healthy_pair_hashes_and_typed_witnesses(self):
        value = self.pair()
        self.assertEqual(value["state"], "passed")
        self.assertEqual(value["debug"]["sha256"], hashlib.sha256(Path(self.debug).read_bytes()).hexdigest())
        self.assertEqual(value["release"]["bytes"], Path(self.release).stat().st_size)
        self.assertEqual(value["debug"]["slices"][0]["defined_driver_symbols"], 1)
        self.assertTrue(value["private_debug_scenario_execution_required_separately"])

    def test_supported_thin_architectures_and_byte_orders(self):
        for cpu in gate.ARCHITECTURES:
            for endian in ("<", ">"):
                with self.subTest(cpu=cpu, endian=endian):
                    debug = self.write("other-debug", fixture(debug=True, cpu=cpu, endian=endian))
                    release = self.write("other-release", fixture(cpu=cpu, endian=endian))
                    self.assertEqual(self.pair(debug, release)["state"], "passed")

    def test_supported_fat_headers_and_every_slice(self):
        for wide in (False, True):
            for endian in ("<", ">"):
                with self.subTest(wide=wide, endian=endian):
                    debug = self.write("fat-debug", fat_fixture([(cpu, fixture(debug=True, cpu=cpu)) for cpu in gate.ARCHITECTURES], wide=wide, endian=endian))
                    release = self.write("fat-release", fat_fixture([(cpu, fixture(cpu=cpu)) for cpu in gate.ARCHITECTURES], wide=wide, endian=endian))
                    self.assertEqual(len(self.pair(debug, release)["release"]["slices"]), 2)

    def test_exact_canonical_guard_leak_same_checker_fails(self):
        # Shape-only model of an intentionally unguarded referenced marker and
        # callable symbol. Actual compiled/runtime-reference control is separate.
        leaked = fixture(payload=gate.MARKER + b"\0", symbol=b"_AppTestDriverGuardLeakEntry")
        value = self.pair(release=self.write("guard-leak-shape", leaked))
        self.assertEqual(value["state"], "failed")
        self.assertTrue(value["release"]["canonical_marker_present"])
        self.assertEqual(value["release"]["slices"][0]["defined_driver_symbols"], 1)

    def test_marker_and_environment_only_leaks_fail(self):
        for payload in (gate.MARKER, gate.ENV_PREFIX + b"REQUEST"):
            with self.subTest(payload=payload):
                self.assertEqual(self.pair(release=self.write("leak", fixture(payload=payload)))["state"], "failed")

    def test_defined_family_symbols_without_marker_fail(self):
        for family in gate.SYMBOL_FAMILIES:
            with self.subTest(family=family):
                value = self.pair(release=self.write("symbol-leak", fixture(symbol=b"_$s" + family + b"launch")))
                self.assertFalse(value["release"]["reserved_environment_present"])
                self.assertEqual(value["state"], "failed")

    def test_new_raw_defined_symbols_without_old_marker_fail(self):
        for symbol in (b"_RawSettingsAppTestDriverScenarioEntry", b"_AppTestDriverRawAttachmentEntry"):
            with self.subTest(symbol=symbol):
                value = self.pair(release=self.write("raw-symbol-leak", fixture(symbol=symbol)))
                self.assertFalse(value["release"]["canonical_marker_present"])
                self.assertFalse(value["release"]["reserved_environment_present"])
                self.assertFalse(value["release"]["reserved_raw_string_present"])
                self.assertEqual(value["release"]["slices"][0]["defined_driver_symbols"], 1)
                self.assertEqual(value["state"], "failed")

    def test_raw_scenario_and_action_only_leaks_fail(self):
        for payload in gate.RAW_RESERVED_STRINGS:
            with self.subTest(payload=payload):
                value = self.pair(release=self.write("raw-string-leak", fixture(payload=payload)))
                self.assertFalse(value["release"]["canonical_marker_present"])
                self.assertFalse(value["release"]["reserved_environment_present"])
                self.assertEqual(value["release"]["slices"][0]["defined_driver_symbols"], 0)
                self.assertTrue(value["release"]["reserved_raw_string_present"])
                self.assertEqual(value["state"], "failed")
        cpu_a, cpu_b = gate.ARCHITECTURES
        parts = [(cpu_a, fixture(cpu=cpu_a)), (cpu_b, fixture(cpu=cpu_b))]
        value = self.pair(release=self.write("raw-padding-leak", fat_fixture(parts, padding=gate.RAW_RESERVED_STRINGS[0])))
        self.assertTrue(value["release"]["reserved_raw_string_present"])
        self.assertEqual(value["state"], "failed")

    def test_owned_suite_string_only_leak_discriminates_old_and_new_gate(self):
        prefix = b"commandem.debug.raw-driver."
        leaked = self.write("owned-suite-string-leak", fixture(payload=prefix + b"0" * 64))
        healthy = self.pair()
        prior_strings = tuple(value for value in gate.RAW_RESERVED_STRINGS if value != prefix)
        with mock.patch.object(gate, "RAW_RESERVED_STRINGS", prior_strings):
            old = self.pair(release=leaked)
            self.assertEqual(old["state"], "passed")
            self.assertFalse(old["release"]["reserved_raw_string_present"])
            self.assertEqual(self.pair(), healthy)
        current = self.pair(release=leaked)
        self.assertFalse(current["release"]["canonical_marker_present"])
        self.assertFalse(current["release"]["reserved_environment_present"])
        self.assertEqual(current["release"]["slices"][0]["defined_driver_symbols"], 0)
        self.assertTrue(current["release"]["reserved_raw_string_present"])
        self.assertEqual(current["state"], "failed")
        self.assertEqual(self.pair(), healthy)

    def test_source_filename_family_bytes_alone_do_not_claim_leak(self):
        payload = (b"Sources/AppTestDriver.swift\0Sources/SnippetTestDriverScenario.swift\0"
                   b"Sources/RawSettingsAppTestDriverScenario.swift\0Sources/AppTestDriverRawAttachment.swift\0")
        self.assertEqual(self.pair(release=self.write("metadata-only", fixture(payload=payload)))["state"], "passed")

    def test_mixed_fat_release_slice_or_outer_padding_leaks_fail(self):
        cpu_a, cpu_b = gate.ARCHITECTURES
        parts = [(cpu_a, fixture(cpu=cpu_a)), (cpu_b, fixture(cpu=cpu_b, payload=gate.MARKER))]
        self.assertEqual(self.pair(release=self.write("fat-leak", fat_fixture(parts)))["state"], "failed")
        parts[1] = (cpu_b, fixture(cpu=cpu_b))
        self.assertEqual(self.pair(release=self.write("padding-leak", fat_fixture(parts, padding=gate.MARKER)))["state"], "failed")

    def test_missing_either_debug_witness_refuses(self):
        for data in (fixture(symbol=b"_AppTestDriverEntry"), fixture(payload=gate.MARKER), fixture(payload=b"distinct-no-witness")):
            self.invalid(data, "debug_positive_marker_and_defined_symbol_required", debug=True)

    def test_each_debug_fat_slice_requires_both_witnesses(self):
        cpu_a, cpu_b = gate.ARCHITECTURES
        data = fat_fixture([(cpu_a, fixture(debug=True, cpu=cpu_a)), (cpu_b, fixture(cpu=cpu_b))])
        self.invalid(data, "debug_positive_marker_and_defined_symbol_required", debug=True)

    def test_undefined_absolute_stab_symbols_do_not_supply_debug_witness(self):
        for kind, section in ((1, 0), (3, 0), (0xEF, 1)):
            self.invalid(fixture(debug=True, kind=kind, section=section), "debug_positive_marker_and_defined_symbol_required", debug=True)

    def test_defined_witness_section_and_address_must_exist(self):
        self.invalid(fixture(debug=True, section=2), "macho_symbol_section_invalid", debug=True)
        self.invalid(mutate(fixture(debug=True), 236 + 8, "<Q", 0), "macho_symbol_address_invalid", debug=True)

    def test_same_path_hardlink_and_equal_copy_refuse(self):
        for name in (self.debug, self.write("equal-copy", Path(self.debug).read_bytes())):
            with self.assertRaisesRegex(gate.EvidenceError, "distinct_debug_release_artifacts_required"):
                self.pair(release=name)
        link = str(self.root / "hardlink")
        os.link(self.debug, link)
        with self.assertRaisesRegex(gate.EvidenceError, "distinct_debug_release_artifacts_required"):
            self.pair(release=link)

    def test_missing_symlink_directory_fifo_refuse_without_blocking(self):
        link = self.root / "symlink"
        link.symlink_to(self.release)
        fifo = self.root / "fifo"
        os.mkfifo(fifo, 0o600)
        for path in (self.root / "missing", link, self.root, fifo):
            with self.subTest(kind=path.name), self.assertRaises(gate.EvidenceError):
                self.pair(release=str(path))

    def test_empty_nonmacho_and_truncated_refuse(self):
        for data in (b"", b"not a Mach-O executable", b"\xcf\xfa\xed\xfe", fixture()[:31], fixture()[:100], fixture()[:-1]):
            self.invalid(data)

    def test_executable_code_entry_requirements(self):
        data = fixture()
        cases = [
            (mutate(data, 12, "<I", 6), "macho_executable_required"),
            (mutate(data, 32 + 60, "<I", 1), "macho_text_not_executable"),
            (data[:104] + b"__data".ljust(16, b"\0") + data[120:], "macho_code_required"),
            (data[:232] + b"\0" * 4 + data[236:], "macho_text_empty"),
            (mutate(data, 184, "<I", 5), "macho_code_entry_required"),
            (mutate(data, 184 + 8, "<Q", 0), "macho_code_entry_required"),
            (mutate(data, 104 + 48, "<I", 0), "macho_text_invalid"),
        ]
        for malformed, reason in cases:
            with self.subTest(reason=reason):
                self.invalid(malformed, reason)

    def test_header_command_and_section_caps(self):
        data = fixture()
        for malformed in (
            mutate(data, 16, "<I", 0),
            mutate(data, 16, "<I", gate.MAX_COMMANDS + 1),
            mutate(data, 20, "<I", len(data)),
            mutate(data, 36, "<I", 4),
            mutate(data, 36, "<I", 12),
            mutate(data, 32 + 64, "<I", gate.MAX_COMMANDS + 1),
            mutate(data, 16, "<I", 2),
            mutate(data, 32 + 48, "<Q", len(data) + 1),
        ):
            self.invalid(malformed)

    def test_symbol_caps_bounds_and_termination(self):
        data = fixture(debug=True)
        for malformed in (
            mutate(data, 208 + 12, "<I", gate.MAX_SYMBOLS + 1),
            mutate(data, 208 + 8, "<I", len(data)),
            mutate(data, 208 + 16, "<I", len(data)),
            mutate(data, 236, "<I", 999999),
            fixture(debug=True, symbol=b"AppTestDriver" + b"x" * gate.MAX_SYMBOL_BYTES),
        ):
            self.invalid(malformed, debug=True)

    def test_measured_real_symbol_count_fits_new_bounded_capacity(self):
        data = symbol_capacity_fixture(1231891)
        release = self.write("measured-count-shape", data)
        self.assertEqual(self.pair(release=release)["state"], "passed")

    def test_new_symbol_cap_refuses_even_when_table_range_is_valid(self):
        count = gate.MAX_SYMBOLS + 1
        data = symbol_capacity_fixture(count)
        self.assertLessEqual(236 + count * 16, len(data))
        self.assertLess(len(data), gate.MAX_ARTIFACT_BYTES)
        self.invalid(data, "macho_symbols_invalid")

    def test_measured_and_exact_name_capacity_fit_but_one_over_refuses(self):
        prefix = b"_AppTestDriver"
        for size in (11023, gate.MAX_SYMBOL_BYTES):
            with self.subTest(name_bytes=size):
                debug = self.write("long-name-shape", fixture(debug=True, symbol=prefix + b"x" * (size - len(prefix))))
                self.assertEqual(self.pair(debug=debug)["state"], "passed")
        self.invalid(fixture(debug=True, symbol=prefix + b"x" * (gate.MAX_SYMBOL_BYTES + 1 - len(prefix))),
                     "macho_symbol_name_unterminated", debug=True)

    def test_fat_caps_overlap_duplicate_and_mismatch_refuse(self):
        cpu_a, cpu_b = gate.ARCHITECTURES
        data = fat_fixture([(cpu_a, fixture(cpu=cpu_a)), (cpu_b, fixture(cpu=cpu_b))])
        for malformed in (
            mutate(data, 4, ">I", 0),
            mutate(data, 4, ">I", gate.MAX_ARCHITECTURES + 1),
            mutate(data, 8 + 20 + 8, ">I", 48),
            mutate(data, 8 + 20, ">I", cpu_a),
            mutate(data, 8, ">I", cpu_b),
            mutate(data, 8 + 12, ">I", len(data)),
        ):
            self.invalid(malformed)

    def test_artifact_size_and_deadline_caps(self):
        large = self.root / "oversized-sparse"
        self.write(large.name, b"")
        fd = os.open(large, os.O_WRONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
        try:
            info = os.fstat(fd)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1:
                raise ValueError("fixture_regular_owned_single_link_file_required")
            os.ftruncate(fd, gate.MAX_ARTIFACT_BYTES + 1)
        finally:
            os.close(fd)
        with self.assertRaisesRegex(gate.EvidenceError, "artifact_size_invalid"):
            self.pair(release=str(large))
        with self.assertRaisesRegex(gate.EvidenceError, "inspection_budget_exceeded"):
            gate.slices(fixture(), 0)

    def test_json_cli_three_verdicts_and_content_free_output(self):
        cases = [(self.release, 0, "passed"),
                 (self.write("cli-leak", fixture(payload=gate.MARKER)), 1, "failed"),
                 (str(self.root / "missing"), 2, "invalid")]
        for release, code, state in cases:
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                actual = gate.main(["--debug-binary", self.debug, "--release-binary", release, "--json"])
            self.assertEqual(actual, code)
            value = json.loads(output.getvalue())
            self.assertEqual(value["state"], state)
            self.assertNotIn(str(self.root), output.getvalue())
            self.assertNotIn("_$sAppTestDriverRegistry", output.getvalue())


if __name__ == "__main__":
    unittest.main(verbosity=2)
