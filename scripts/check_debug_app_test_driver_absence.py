#!/usr/bin/env python3
"""Read-only Debug-positive / Release-absence Mach-O artifact gate.

This checks a reserved namespace and defined Mach-O symbols, not arbitrary code
semantics or a running application. A separately admitted private Debug scenario
must still demonstrate the mounted controller. No binary is executed or built.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import stat
import struct
import sys
import time

MARKER = b"COMMANDEM_DEBUG_APP_TEST_DRIVER_V1"
ENV_PREFIX = b"COMMANDEM_DEBUG_APP_TEST_DRIVER_"
SYMBOL_FAMILIES = (b"AppTestDriver", b"SnippetTestDriverScenario")
# Closed raw driver values are reserved even if Release strips its symbols.
RAW_RESERVED_STRINGS = (b"raw-settings-done-v1", b"raw.open", b"raw.done", b"commandem.debug.raw-driver.")
MAX_ARTIFACT_BYTES = 256 << 20
MAX_ARCHITECTURES = 8
MAX_COMMANDS = 8192
# The real pre-driver Debug app has 1,231,891 symbols and an 11,023-byte
# defined name. These bounded caps admit that measured artifact; overall file
# and monotonic inspection limits still apply independently.
MAX_SYMBOLS = 1 << 21
MAX_SYMBOL_BYTES = 1 << 14
INSPECTION_SECONDS = 10.0
ARCHITECTURES = {0x0100000C: "arm64", 0x01000007: "x86_64"}


class EvidenceError(Exception):
    def __init__(self, reason: str):
        self.reason = reason
        super().__init__(reason)


def require(condition: bool, reason: str) -> None:
    if not condition:
        raise EvidenceError(reason)


def budget(deadline: float) -> None:
    require(time.monotonic() < deadline, "inspection_budget_exceeded")


def contains_bytes(view: memoryview, needle: bytes, deadline: float) -> bool:
    # memoryview membership compares single bytes, not a byte substring. Scan
    # overlapping bounded chunks rather than copying a complete fat slice.
    for offset in range(0, len(view), 65536):
        budget(deadline)
        if needle in bytes(view[offset:offset + 65536 + len(needle) - 1]):
            return True
    return False


def nonzero_bytes(view: memoryview, deadline: float) -> bool:
    for offset in range(0, len(view), 65536):
        budget(deadline)
        if any(view[offset:offset + 65536]):
            return True
    return False


def thin(view: memoryview, deadline: float) -> dict:
    budget(deadline)
    require(len(view) >= 32, "macho_header_truncated")
    endian = {b"\xcf\xfa\xed\xfe": "<", b"\xfe\xed\xfa\xcf": ">"}.get(bytes(view[:4]))
    require(endian is not None, "macho_64_required")
    _, cpu, subtype, filetype, count, command_bytes, _, _ = struct.unpack_from(endian + "IIIIIIII", view)
    require(cpu in ARCHITECTURES, "unsupported_architecture")
    require(filetype == 2, "macho_executable_required")
    require(0 < count <= MAX_COMMANDS and 0 < command_bytes <= len(view) - 32, "macho_commands_invalid")
    cursor, end = 32, 32 + command_bytes
    code_ranges, entry_offsets, tables, section_ranges = [], [], [], []
    text_file_offsets = []
    for _ in range(count):
        budget(deadline)
        require(cursor + 8 <= end, "macho_command_truncated")
        command, size = struct.unpack_from(endian + "II", view, cursor)
        require(size >= 8 and size % 8 == 0 and cursor + size <= end, "macho_command_size_invalid")
        if command == 0x19:  # LC_SEGMENT_64
            require(size >= 72, "macho_segment_truncated")
            sections = struct.unpack_from(endian + "I", view, cursor + 64)[0]
            require(len(section_ranges) + sections <= MAX_COMMANDS and 72 + 80 * sections == size, "macho_sections_invalid")
            segment_name = bytes(view[cursor + 8:cursor + 24]).rstrip(b"\0")
            vmaddr, vmsize, fileoff, filesize = struct.unpack_from(endian + "QQQQ", view, cursor + 24)
            initprot = struct.unpack_from(endian + "I", view, cursor + 60)[0]
            require(fileoff + filesize <= len(view), "macho_segment_file_range_invalid")
            if segment_name == b"__TEXT":
                require(initprot & 4 != 0, "macho_text_not_executable")
                text_file_offsets.append(fileoff)
            for index in range(sections):
                section = cursor + 72 + 80 * index
                name, segment = bytes(view[section:section + 16]).rstrip(b"\0"), bytes(view[section + 16:section + 32]).rstrip(b"\0")
                length = struct.unpack_from(endian + "Q", view, section + 40)[0]
                address = struct.unpack_from(endian + "Q", view, section + 32)[0]
                offset = struct.unpack_from(endian + "I", view, section + 48)[0]
                section_ranges.append((address, address + length))
                if name == b"__text" and segment == b"__TEXT":
                    require(segment_name == b"__TEXT" and length > 0 and offset >= end and fileoff <= offset and offset + length <= fileoff + filesize and vmaddr <= address and address + length <= vmaddr + vmsize, "macho_text_invalid")
                    require(nonzero_bytes(view[offset:offset + length], deadline), "macho_text_empty")
                    code_ranges.append((offset, offset + length))
        elif command == 0x80000028:  # LC_MAIN
            require(size >= 24, "macho_entry_truncated")
            entry_offsets.append(struct.unpack_from(endian + "Q", view, cursor + 8)[0])
        elif command == 0x2:  # LC_SYMTAB, nlist_64 defined symbols
            require(size >= 24, "macho_symtab_truncated")
            tables.append(struct.unpack_from(endian + "IIII", view, cursor + 8))
        cursor += size
    require(cursor == end, "macho_command_count_mismatch")
    require(bool(code_ranges), "macho_code_required")
    # Modern application executables use LC_MAIN; a bare LC_UNIXTHREAD command
    # is not evidence of a valid architecture-specific thread entry state.
    require(len(text_file_offsets) == 1 and len(entry_offsets) == 1 and any(start <= text_file_offsets[0] + entry_offsets[0] < finish for start, finish in code_ranges), "macho_code_entry_required")
    require(len(tables) <= 1, "macho_symtab_duplicate")
    defined_driver_symbols = 0
    for offset, count, string_offset, string_size in tables:
        require(count <= MAX_SYMBOLS and offset + count * 16 <= len(view), "macho_symbols_invalid")
        require(string_offset + string_size <= len(view), "macho_strings_invalid")
        strings = bytes(view[string_offset:string_offset + string_size])
        for index in range(count):
            if index % 1024 == 0:
                budget(deadline)
            symbol = offset + index * 16
            name_offset, kind, section = struct.unpack_from(endian + "IBB", view, symbol)
            if kind & 0xE0 or kind & 0x0E != 0x0E or section == 0 or name_offset == 0:
                continue  # Debug metadata / undefined / absolute, not defined code/data.
            require(name_offset < len(strings), "macho_symbol_name_invalid")
            terminator = strings.find(b"\0", name_offset, min(len(strings), name_offset + MAX_SYMBOL_BYTES + 1))
            require(terminator >= 0, "macho_symbol_name_unterminated")
            name = strings[name_offset:terminator]
            if any(family in name for family in SYMBOL_FAMILIES):
                require(section <= len(section_ranges), "macho_symbol_section_invalid")
                address = struct.unpack_from(endian + "Q", view, symbol + 8)[0]
                start, finish = section_ranges[section - 1]
                require(start <= address < finish, "macho_symbol_address_invalid")
                defined_driver_symbols += 1
    budget(deadline)
    return {
        "architecture": ARCHITECTURES[cpu], "cpu_subtype": subtype,
        "code_bytes": sum(finish - start for start, finish in code_ranges),
        "canonical_marker_present": contains_bytes(view, MARKER, deadline),
        "reserved_environment_present": contains_bytes(view, ENV_PREFIX, deadline),
        "reserved_raw_string_present": any(contains_bytes(view, value, deadline) for value in RAW_RESERVED_STRINGS),
        "defined_driver_symbols": defined_driver_symbols,
    }


def slices(data: bytes, deadline: float) -> list[dict]:
    magic = data[:4]
    fat = {b"\xca\xfe\xba\xbe": (">", False), b"\xbe\xba\xfe\xca": ("<", False),
           b"\xca\xfe\xba\xbf": (">", True), b"\xbf\xba\xfe\xca": ("<", True)}.get(magic)
    if fat is None:
        return [thin(memoryview(data), deadline)]
    require(len(data) >= 8, "fat_header_truncated")
    endian, wide = fat
    count = struct.unpack_from(endian + "I", data, 4)[0]
    item_bytes = 32 if wide else 20
    header_end = 8 + count * item_bytes
    require(0 < count <= MAX_ARCHITECTURES and header_end <= len(data), "fat_architectures_invalid")
    result, ranges, seen = [], [], set()
    for index in range(count):
        budget(deadline)
        pos = 8 + index * item_bytes
        if wide:
            cpu, subtype, offset, size, _, _ = struct.unpack_from(endian + "IIQQII", data, pos)
        else:
            cpu, subtype, offset, size, _ = struct.unpack_from(endian + "IIIII", data, pos)
        require(offset >= header_end and size >= 32 and offset + size <= len(data), "fat_slice_invalid")
        require(all(offset + size <= start or offset >= end for start, end in ranges), "fat_slices_overlap")
        require((cpu, subtype) not in seen, "fat_architecture_duplicate")
        seen.add((cpu, subtype)); ranges.append((offset, offset + size))
        value = thin(memoryview(data)[offset:offset + size], deadline)
        require(cpu in ARCHITECTURES and value["architecture"] == ARCHITECTURES[cpu] and value["cpu_subtype"] == subtype, "fat_architecture_mismatch")
        result.append(value)
    return result


def inspect_artifact(path: str) -> tuple[dict, tuple[int, int]]:
    deadline = time.monotonic() + INSPECTION_SECONDS
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except OSError as error:
        raise EvidenceError("artifact_open_refused") from error
    try:
        before = os.fstat(fd)
        require(stat.S_ISREG(before.st_mode), "artifact_regular_file_required")
        require(0 < before.st_size <= MAX_ARTIFACT_BYTES, "artifact_size_invalid")
        with os.fdopen(fd, "rb", closefd=False) as stream:
            data = stream.read(MAX_ARTIFACT_BYTES + 1)
            after = os.fstat(fd)
    finally:
        os.close(fd)
    require(len(data) == before.st_size and (before.st_size, before.st_mtime_ns, before.st_ctime_ns) == (after.st_size, after.st_mtime_ns, after.st_ctime_ns), "artifact_changed_during_read")
    values = slices(data, deadline)
    view = memoryview(data)
    return {
        "sha256": hashlib.sha256(data).hexdigest(), "bytes": len(data),
        "slices": values, "canonical_marker_present": contains_bytes(view, MARKER, deadline),
        "reserved_environment_present": contains_bytes(view, ENV_PREFIX, deadline),
        "reserved_raw_string_present": any(contains_bytes(view, value, deadline) for value in RAW_RESERVED_STRINGS),
    }, (before.st_dev, before.st_ino)


def inspect_pair(debug_path: str, release_path: str) -> dict:
    debug, debug_identity = inspect_artifact(debug_path)
    release, release_identity = inspect_artifact(release_path)
    require(debug_identity != release_identity and debug["sha256"] != release["sha256"], "distinct_debug_release_artifacts_required")
    require(all(row["canonical_marker_present"] and row["defined_driver_symbols"] > 0 for row in debug["slices"]), "debug_positive_marker_and_defined_symbol_required")
    # A compiled-out source can retain its filename in debug/source metadata.
    # Family substrings alone are therefore not a Release leak witness.
    leaks = (release["reserved_environment_present"] or release["reserved_raw_string_present"]
             or any(row["defined_driver_symbols"] > 0 for row in release["slices"]))
    return {
        "schema_version": 1, "state": "failed" if leaks else "passed",
        "reason": "release_driver_namespace_or_defined_symbol_present" if leaks else "debug_positive_release_absence",
        "claim": "bounded_artifact_namespace_and_defined_symbol_gate_only",
        "private_debug_scenario_execution_required_separately": True,
        "debug": debug, "release": release,
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--debug-binary", required=True)
    parser.add_argument("--release-binary", required=True)
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        result = inspect_pair(args.debug_binary, args.release_binary)
    except EvidenceError as error:
        result = {"schema_version": 1, "state": "invalid", "reason": error.reason,
                  "claim": "bounded_artifact_namespace_and_defined_symbol_gate_only",
                  "private_debug_scenario_execution_required_separately": True}
    except (OSError, struct.error, OverflowError):
        result = {"schema_version": 1, "state": "invalid", "reason": "artifact_structure_unreadable",
                  "claim": "bounded_artifact_namespace_and_defined_symbol_gate_only",
                  "private_debug_scenario_execution_required_separately": True}
    if args.json:
        print(json.dumps(result, sort_keys=True))
    else:
        print("test-driver artifact gate: " + result["state"] + " (" + result["reason"] + ")")
        print("Private Debug scenario execution is a separate required acceptance.")
    return {"passed": 0, "failed": 1, "invalid": 2}[result["state"]]


if __name__ == "__main__":
    sys.exit(main())
