#!/usr/bin/env python3
"""Prepare and verify Commandem on Apple's iPhone Duo simulator.

The Duo device profile is not sufficient evidence: CoreSimulator also needs a
compatible runtime. This helper fails closed when only the profile is present,
runs the real iOS UI suite on the exact Duo destination when it is available,
and records content-free screenshots/metadata for human-selected poses.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import struct
import subprocess
import sys
from datetime import datetime, timezone
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
IOS_DIR = ROOT / "ios"
PROJECT = IOS_DIR / "Commandem.xcodeproj"
EVIDENCE_DIR = IOS_DIR / ".duo-evidence"
DEVICE_TYPE = "com.apple.CoreSimulator.SimDeviceType.iPhone-Duo"
DEVICE_NAME = "Commandem iPhone Duo"
POSES = (
    "closed-portrait", "closed-landscape", "open-portrait", "open-landscape",
    "book", "tabletop", "split-left", "split-right",
)


class DuoError(RuntimeError):
    pass


def version_tuple(value: str) -> tuple[int, ...]:
    parts = re.findall(r"\d+", value)
    return tuple(int(part) for part in parts) if parts else (0,)


def compatible_runtimes(runtimes: list[dict[str, Any]], minimum: str) -> list[dict[str, Any]]:
    floor = version_tuple(minimum)
    return sorted(
        [runtime for runtime in runtimes
         if runtime.get("platform") == "iOS"
         and runtime.get("isAvailable", True)
         and version_tuple(str(runtime.get("version", "0"))) >= floor
         # A new-enough runtime is not necessarily built for every device
         # profile exposed by CoreSimulator. Treat the runtime's declared
         # support list as authoritative so status cannot claim Ready and then
         # fail with SimError 403 during create.
         and any(device.get("identifier") == DEVICE_TYPE
                 for device in runtime.get("supportedDeviceTypes", []))],
        key=lambda runtime: version_tuple(str(runtime.get("version", "0"))),
    )


def matching_device(devices: dict[str, list[dict[str, Any]]], runtime_id: str) -> dict[str, Any] | None:
    for device in devices.get(runtime_id, []):
        if device.get("deviceTypeIdentifier") == DEVICE_TYPE and device.get("isAvailable", True):
            return device
    return None


def png_dimensions(path: Path) -> tuple[int, int]:
    raw = path.read_bytes()
    if len(raw) < 24 or raw[:8] != b"\x89PNG\r\n\x1a\n" or raw[12:16] != b"IHDR":
        raise DuoError(f"{path.name} is not a valid PNG screenshot")
    return struct.unpack(">II", raw[16:24])


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def run(command: list[str], developer_dir: Path, *, capture: bool = False) -> str:
    env = os.environ.copy()
    env["DEVELOPER_DIR"] = str(developer_dir)
    result = subprocess.run(command, check=False, env=env, capture_output=capture, text=capture)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip() if capture else ""
        raise DuoError(detail or f"{' '.join(command)} failed with exit {result.returncode}")
    return result.stdout if capture else ""


def xcode_candidates() -> list[Path]:
    candidates: list[Path] = []
    explicit = os.environ.get("XCODE_DUO", "").strip()
    developer = os.environ.get("DEVELOPER_DIR", "").strip()
    if explicit:
        path = Path(explicit).expanduser()
        candidates.append(path / "Contents/Developer" if path.suffix == ".app" else path)
    if developer:
        candidates.append(Path(developer).expanduser())
    candidates.extend(app / "Contents/Developer" for app in sorted(Path("/Applications").glob("Xcode*.app")))
    unique: list[Path] = []
    for candidate in candidates:
        if candidate.exists() and candidate not in unique:
            unique.append(candidate)
    return unique


def device_minimum(device_type: dict[str, Any]) -> str:
    profile = Path(str(device_type.get("bundlePath", ""))) / "Contents/Resources/profile.plist"
    try:
        with profile.open("rb") as handle:
            value = plistlib.load(handle).get("minRuntimeVersion")
    except (OSError, plistlib.InvalidFileException):
        value = None
    if not value:
        raise DuoError("iPhone Duo profile has no readable minRuntimeVersion")
    return str(value)


def inspect_toolchain(developer_dir: Path) -> dict[str, Any] | None:
    payload = json.loads(run(
        ["xcrun", "simctl", "list", "-j", "devicetypes", "runtimes", "devices"],
        developer_dir, capture=True,
    ))
    device_type = next(
        (item for item in payload.get("devicetypes", []) if item.get("identifier") == DEVICE_TYPE), None
    )
    if device_type is None:
        return None
    minimum = device_minimum(device_type)
    runtimes = compatible_runtimes(payload.get("runtimes", []), minimum)
    version_lines = run(["xcodebuild", "-version"], developer_dir, capture=True).splitlines()
    return {
        "developer_dir": str(developer_dir),
        "xcode": version_lines[0] if version_lines else "Xcode unknown",
        "build": version_lines[1] if len(version_lines) > 1 else "Build unknown",
        "minimum_runtime": minimum,
        "installed_ios_runtimes": [
            str(runtime.get("version", runtime.get("name", "unknown")))
            for runtime in payload.get("runtimes", [])
            if runtime.get("platform") == "iOS" and runtime.get("isAvailable", True)
        ],
        "runtime": runtimes[0] if runtimes else None,
        "device": matching_device(payload.get("devices", {}), runtimes[0]["identifier"])
        if runtimes else None,
    }


def inspect() -> dict[str, Any]:
    catalogs = [catalog for candidate in xcode_candidates()
                if (catalog := inspect_toolchain(candidate)) is not None]
    if not catalogs:
        raise DuoError("no installed Xcode exposes the iPhone Duo device profile")
    ready = next((catalog for catalog in catalogs if catalog["runtime"] is not None), None)
    return {"ready": ready is not None, "selected": ready or catalogs[0], "catalogs": catalogs}


def require_ready() -> dict[str, Any]:
    status = inspect()
    if status["ready"]:
        return status["selected"]
    selected = status["selected"]
    installed = ", ".join(selected["installed_ios_runtimes"]) or "none"
    raise DuoError(
        f"iPhone Duo requires iOS {selected['minimum_runtime']} or newer and a runtime "
        f"that explicitly supports the Duo device type; installed simulator runtimes: "
        f"{installed}. The device profile and version number alone cannot boot."
    )


def ensure_device(catalog: dict[str, Any]) -> str:
    if catalog["device"]:
        return str(catalog["device"]["udid"])
    developer_dir = Path(catalog["developer_dir"])
    udid = run([
        "xcrun", "simctl", "create", DEVICE_NAME, DEVICE_TYPE,
        str(catalog["runtime"]["identifier"]),
    ], developer_dir, capture=True).strip()
    if not udid:
        raise DuoError("simctl created no iPhone Duo device identifier")
    return udid


def prepare() -> tuple[dict[str, Any], str]:
    catalog = require_ready()
    udid = ensure_device(catalog)
    developer_dir = Path(catalog["developer_dir"])
    try:
        run(["xcrun", "simctl", "boot", udid], developer_dir, capture=True)
    except DuoError as error:
        if "current state: Booted" not in str(error):
            raise
    run(["xcrun", "simctl", "bootstatus", udid, "-b"], developer_dir)
    return catalog, udid


def generate_project() -> None:
    subprocess.run(["xcodegen", "generate", "--spec", str(IOS_DIR / "project.yml")],
                   check=True, cwd=ROOT)


def test_duo() -> None:
    catalog, udid = prepare()
    generate_project()
    EVIDENCE_DIR.mkdir(parents=True, exist_ok=True)
    result = EVIDENCE_DIR / "Commandem-Duo.xcresult"
    if result.exists():
        subprocess.run(["rm", "-rf", str(result)], check=True)
    run([
        "xcodebuild", "test", "-project", str(PROJECT), "-scheme", "Commandem",
        "-destination", f"platform=iOS Simulator,id={udid}",
        "-derivedDataPath", str(IOS_DIR / "build-duo"),
        "-resultBundlePath", str(result), "CODE_SIGNING_ALLOWED=NO", "-quiet",
    ], Path(catalog["developer_dir"]))
    print(f"Duo UI suite passed; result bundle: {result}")


def capture_pose(pose: str) -> None:
    if pose not in POSES:
        raise DuoError(f"unknown pose {pose!r}; expected one of: {', '.join(POSES)}")
    catalog, udid = prepare()
    developer_dir = Path(catalog["developer_dir"])
    EVIDENCE_DIR.mkdir(parents=True, exist_ok=True)
    screenshot = EVIDENCE_DIR / f"{pose}.png"
    run(["xcrun", "simctl", "io", udid, "screenshot", str(screenshot)], developer_dir)
    width, height = png_dimensions(screenshot)
    displays = run(["xcrun", "simctl", "io", udid, "enumerate"], developer_dir, capture=True)
    metadata = {
        "pose": pose,
        "captured_at": datetime.now(timezone.utc).isoformat(),
        "xcode": catalog["xcode"], "xcode_build": catalog["build"],
        "runtime": catalog["runtime"].get("name", catalog["runtime"].get("version")),
        "device_type": DEVICE_TYPE, "image": screenshot.name,
        "width": width, "height": height, "sha256": sha256(screenshot),
        "display_enumeration": displays,
    }
    (EVIDENCE_DIR / f"{pose}.json").write_text(json.dumps(metadata, indent=2) + "\n")
    print(f"Captured {pose}: {width}x{height} -> {screenshot}")


def verify_evidence() -> None:
    require_ready()
    failures: list[str] = []
    for pose in POSES:
        image = EVIDENCE_DIR / f"{pose}.png"
        metadata_path = EVIDENCE_DIR / f"{pose}.json"
        if not image.exists() or not metadata_path.exists():
            failures.append(f"{pose}: missing image or metadata")
            continue
        try:
            metadata = json.loads(metadata_path.read_text())
            width, height = png_dimensions(image)
        except (OSError, json.JSONDecodeError, DuoError) as error:
            failures.append(f"{pose}: {error}")
            continue
        if metadata.get("device_type") != DEVICE_TYPE or metadata.get("pose") != pose:
            failures.append(f"{pose}: wrong device type or pose label")
        if metadata.get("sha256") != sha256(image):
            failures.append(f"{pose}: screenshot digest changed")
        if [metadata.get("width"), metadata.get("height")] != [width, height]:
            failures.append(f"{pose}: screenshot geometry changed")
    if failures:
        raise DuoError("Duo evidence is incomplete:\n  " + "\n  ".join(failures))
    print(f"Duo evidence complete: {len(POSES)} poses in {EVIDENCE_DIR}")


def human_status(status: dict[str, Any]) -> None:
    selected = status["selected"]
    print(f"{selected['xcode']} ({selected['build']})")
    print(f"Duo profile minimum runtime: iOS {selected['minimum_runtime']}")
    installed = ", ".join(selected["installed_ios_runtimes"]) or "none"
    print(f"Installed iOS runtimes: {installed}")
    print(f"Ready: {selected['runtime']['name']}" if status["ready"]
          else "Blocked: no installed runtime advertises iPhone Duo support")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true", help="emit status as JSON")
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("status")
    sub.add_parser("prepare")
    sub.add_parser("test")
    capture = sub.add_parser("capture")
    capture.add_argument("pose", choices=POSES)
    sub.add_parser("verify")
    args = parser.parse_args()
    try:
        if args.command == "status":
            status = inspect()
            if args.json:
                print(json.dumps(status, indent=2))
            else:
                human_status(status)
            return 0 if status["ready"] else 2
        if args.command == "prepare":
            catalog, _ = prepare()
            print(f"iPhone Duo booted with {catalog['runtime']['name']}")
        elif args.command == "test":
            test_duo()
        elif args.command == "capture":
            capture_pose(args.pose)
        elif args.command == "verify":
            verify_evidence()
        return 0
    except (DuoError, json.JSONDecodeError, subprocess.CalledProcessError) as error:
        print(f"commandem: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
