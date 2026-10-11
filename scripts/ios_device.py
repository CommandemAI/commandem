#!/usr/bin/env python3
"""Wireless-first physical iOS build, test, and device control.

CoreDevice owns transport selection. Once Xcode has paired a phone, the same
UDID works over a local-network developer tunnel or USB. This wrapper discovers
that UDID at runtime so no personal device identifier enters the repository.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import ssl
import subprocess
import sys
import tempfile
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
IOS_DIR = ROOT / "ios"
PROJECT = IOS_DIR / "Commandem.xcodeproj"
DERIVED = IOS_DIR / "build-device"
BUNDLE_ID = "com.scarcrux.commandem"
DEVELOPMENT_IDENTITY = re.compile(
    r'\s*\d+\)\s+([A-Fa-f0-9]{40})\s+"Apple Development: [^"\r\n]+"\s*'
)
PEM_CERTIFICATE = re.compile(
    r"-----BEGIN CERTIFICATE-----\r?\n[A-Za-z0-9+/=\r\n]+-----END CERTIFICATE-----"
)
PROJECT_TEAM_ID = re.compile(r"DEVELOPMENT_TEAM\s*=\s*([A-Z0-9]{10})\s*;")
EMPTY_PROJECT_TEAM = re.compile(r"DEVELOPMENT_TEAM\s*=\s*\"\"\s*;")
SIGNING_IDENTITY = re.compile(r"Apple Development:[^\n\"]+")
EMAIL_ADDRESS = re.compile(r"\b[^\s@]+@[^\s@]+\.[^\s@]+\b")


class DeviceError(RuntimeError):
    pass


def _section(record: dict[str, Any], current: str, legacy: str) -> dict[str, Any]:
    value = record.get("properties", {}).get(current)
    if isinstance(value, dict):
        return value
    value = record.get(legacy)
    return value if isinstance(value, dict) else {}


def physical_ios_devices(payload: dict[str, Any]) -> list[dict[str, Any]]:
    """Return normalized, connected physical iOS records from devicectl JSON."""
    found: list[dict[str, Any]] = []
    for raw in payload.get("result", {}).get("devices", []):
        hardware = _section(raw, "hardware", "hardwareProperties")
        connection = _section(raw, "connection", "connectionProperties")
        state = _section(raw, "state", "deviceProperties")
        platform = str(hardware.get("platform", ""))
        reality = str(hardware.get("reality", ""))
        device_type = str(hardware.get("deviceType", ""))
        paired = str(connection.get("pairingState", "")).lower()
        connected = str(connection.get("state", "")).lower()
        transport = str(connection.get("transportType", "unknown"))
        is_ios = platform.lower() == "ios" or device_type.lower() in {"iphone", "ipad"}
        is_physical = reality.lower() == "physical" or (
            reality == "" and transport not in {"sameMachine", "simulator"}
        )
        if not (is_ios and is_physical and paired == "paired" and connected == "connected"):
            continue
        udid = str(hardware.get("udid") or raw.get("identifier") or "")
        if not udid:
            continue
        developer = state.get("developerModeStatus")
        if isinstance(developer, dict):
            developer_enabled = bool(developer.get("enabled"))
        else:
            developer_enabled = str(developer).lower() == "enabled"
        tunnel = str(
            connection.get("tunnelState")
            or ("connected" if connection.get("tunnelIPAddressString") else "unknown")
        )
        software = _section(raw, "software", "deviceProperties")
        version = software.get("osVersionNumber", "")
        if isinstance(version, dict):
            version = version.get("stringValue", "")
        found.append(
            {
                "udid": udid,
                "core_id": str(raw.get("identifier", "")),
                "name": str(state.get("name") or raw.get("name") or "physical iOS device"),
                "model": str(hardware.get("marketingName") or device_type or "iOS device"),
                "os": str(version),
                "transport": transport,
                "tunnel": tunnel,
                "developer_mode": developer_enabled,
            }
        )
    return found


def choose_device(payload: dict[str, Any], selector: str = "") -> dict[str, Any]:
    devices = physical_ios_devices(payload)
    if selector:
        exact = [
            d
            for d in devices
            if selector.casefold() in {
                d["udid"].casefold(), d["core_id"].casefold(), d["name"].casefold()
            }
        ]
        matches = exact or [d for d in devices if selector.casefold() in d["name"].casefold()]
        if len(matches) == 1:
            return matches[0]
        if not matches:
            raise DeviceError("IOS_DEVICE did not match a connected, paired physical iOS device")
        raise DeviceError("IOS_DEVICE matched more than one connected physical iOS device")
    if len(devices) == 1:
        return devices[0]
    if not devices:
        raise DeviceError(
            "no connected, paired physical iOS device; wake the phone and verify Xcode Device Hub pairing"
        )
    raise DeviceError("multiple physical iOS devices are connected; set IOS_DEVICE to a name or UDID")


def discover(selector: str = "") -> dict[str, Any]:
    with tempfile.NamedTemporaryFile(prefix="commandem-devices-", suffix=".json") as output:
        subprocess.run(
            [
                "xcrun", "devicectl", "list", "devices",
                "--omit-deprecated-fields-in-json", "--json-output", output.name,
            ],
            check=True,
            stdout=subprocess.DEVNULL,
        )
        output.seek(0)
        return choose_device(json.load(output), selector)


def run(command: list[str]) -> None:
    subprocess.run(command, check=True)


def sanitize_xcode_output(text: str, device: dict[str, Any], team: str) -> str:
    """Remove local account and device identifiers from failed build output."""
    redacted = SIGNING_IDENTITY.sub("Apple Development: [redacted]", text)
    redacted = EMAIL_ADDRESS.sub("[redacted email]", redacted)
    for value in (team, device.get("udid"), device.get("core_id"), device.get("name")):
        if value:
            redacted = redacted.replace(str(value), "[redacted]")
    return redacted


def run_xcodebuild(command: list[str], device: dict[str, Any], team: str, action: str) -> None:
    """Keep successful signing logs private; redact concise diagnostics on failure."""
    result = subprocess.run(command, check=False, capture_output=True, text=True)
    if result.returncode == 0:
        print(f"Physical iOS {action} succeeded.")
        return
    output = sanitize_xcode_output(result.stdout + result.stderr, device, team)
    lines = [line for line in output.splitlines() if line.strip()]
    if lines:
        print("\n".join(lines[-120:]), file=sys.stderr)
    raise DeviceError(f"xcodebuild {action} failed (exit {result.returncode}); redacted diagnostics above")


def development_identity_hashes(identity_output: str) -> set[str]:
    """Admit exact valid-identity locators, never Common Name suffixes."""
    if len(identity_output) > 64 * 1024:
        raise DeviceError("signing identity output exceeds discovery bounds; set IOS_DEVELOPMENT_TEAM")
    identities = set()
    for line in identity_output.splitlines():
        if "Apple Development:" not in line:
            continue
        match = DEVELOPMENT_IDENTITY.fullmatch(line)
        if not match:
            raise DeviceError("unsupported development identity record; set IOS_DEVELOPMENT_TEAM")
        identities.add(match[1].upper())
    if len(identities) > 32:
        raise DeviceError("too many development identities to inspect; set IOS_DEVELOPMENT_TEAM")
    return identities


def signing_metadata(command: list[str], *, pem: str | None = None) -> str:
    """Read public metadata with a timeout and no raw failure diagnostics."""
    try:
        result = subprocess.run(
            command, input=pem, check=False, capture_output=True, text=True,
            encoding="utf-8", errors="replace", timeout=10,
        )
    except (OSError, subprocess.TimeoutExpired):
        raise DeviceError("signing metadata could not be read; set IOS_DEVELOPMENT_TEAM") from None
    if result.returncode != 0:
        raise DeviceError("signing metadata command failed; set IOS_DEVELOPMENT_TEAM")
    return result.stdout


def certificate_team(subject: str) -> str:
    """Read the single subject OU from OpenSSL's multiline numeric-OID form."""
    lines = subject.split("\n")
    if len(subject) > 16 * 1024 or not lines or lines[0].strip() != "subject=":
        raise DeviceError("unsupported certificate subject; set IOS_DEVELOPMENT_TEAM")
    units = [line.lstrip(" ").partition("=")[2] for line in lines[1:]
             if line.lstrip(" ").partition("=")[0] == "2.5.4.11"]
    if len(units) != 1 or not re.fullmatch(r"[A-Z0-9]{10}", units[0]):
        raise DeviceError("certificate has no unambiguous Team OU; set IOS_DEVELOPMENT_TEAM")
    return units[0]


def signing_teams(identity_output: str, certificate_output: str = "") -> list[str]:
    """Match public DER hashes to valid development identities before reading OU."""
    identities = development_identity_hashes(identity_output)
    if not identities:
        return []
    if len(certificate_output) > 4 * 1024 * 1024:
        raise DeviceError("certificate output exceeds discovery bounds; set IOS_DEVELOPMENT_TEAM")
    certificates = PEM_CERTIFICATE.findall(certificate_output)
    if len(certificates) > 256:
        raise DeviceError("too many public certificates to inspect; set IOS_DEVELOPMENT_TEAM")
    matched = set()
    teams = set()
    for pem in certificates:
        try:
            der = ssl.PEM_cert_to_DER_cert(pem)
        except ValueError:
            raise DeviceError("malformed public certificate; set IOS_DEVELOPMENT_TEAM") from None
        # SHA-1 is security find-identity's certificate locator, not a trust check.
        fingerprint = hashlib.sha1(der, usedforsecurity=False).hexdigest().upper()
        if fingerprint not in identities or fingerprint in matched:
            continue
        subject = signing_metadata(
            ["/usr/bin/openssl", "x509", "-noout", "-subject", "-nameopt",
             "sep_multiline,oid,esc_ctrl,esc_msb,esc_2253"], pem=pem,
        )
        teams.add(certificate_team(subject))
        matched.add(fingerprint)
    if matched != identities:
        raise DeviceError("development identity certificate is missing; set IOS_DEVELOPMENT_TEAM")
    return sorted(teams)


def project_signing_teams(project: Path = PROJECT) -> list[str]:
    """Return Team selections from the generated project without exposing names."""
    settings = project / "project.pbxproj"
    if not settings.exists():
        return []
    return sorted(set(PROJECT_TEAM_ID.findall(settings.read_text(errors="replace"))))


def apply_project_signing_team(team: str, project: Path = PROJECT) -> None:
    """Restore a local Team after XcodeGen rewrites the generated project."""
    if not re.fullmatch(r"[A-Z0-9]{10}", team):
        raise DeviceError("invalid iOS development Team identifier")
    settings = project / "project.pbxproj"
    if not settings.exists():
        raise DeviceError("generated Xcode project has no project.pbxproj")
    original = settings.read_text(errors="replace")
    updated, count = EMPTY_PROJECT_TEAM.subn(f"DEVELOPMENT_TEAM = {team};", original)
    if count == 0:
        raise DeviceError("generated Xcode project has no Team settings to restore")
    settings.write_text(updated)


def generate_project(team: str = "") -> None:
    """Regenerate while retaining an uncommitted, locally selected Team."""
    if not team:
        selected = project_signing_teams()
        if len(selected) > 1:
            raise DeviceError("multiple Teams are selected in Xcode; set IOS_DEVELOPMENT_TEAM")
        team = selected[0] if selected else ""
    run(["xcodegen", "generate", "--spec", str(IOS_DIR / "project.yml")])
    require_project()
    if team:
        apply_project_signing_team(team)


def signing_team() -> str:
    explicit = os.environ.get("IOS_DEVELOPMENT_TEAM", "").strip()
    if explicit:
        return explicit
    selected = project_signing_teams()
    if len(selected) == 1:
        return selected[0]
    if len(selected) > 1:
        raise DeviceError("multiple Teams are selected in Xcode; set IOS_DEVELOPMENT_TEAM")
    identity_output = signing_metadata(
        ["/usr/bin/security", "find-identity", "-v", "-p", "codesigning"],
    )
    if not development_identity_hashes(identity_output):
        raise DeviceError(
            "no Apple Development signing identity found; sign in to Xcode or set IOS_DEVELOPMENT_TEAM"
        )
    certificate_output = signing_metadata(["/usr/bin/security", "find-certificate", "-a", "-p"])
    teams = signing_teams(identity_output, certificate_output)
    if len(teams) == 1:
        return teams[0]
    raise DeviceError("multiple Apple Development teams found; set IOS_DEVELOPMENT_TEAM")


def destination(device: dict[str, Any]) -> str:
    return f"platform=iOS,id={device['udid']}"


def require_project() -> None:
    if not PROJECT.exists():
        raise DeviceError(
            "generated Xcode project is missing; run 'cd ios && xcodegen generate', "
            "then select your Team once in Xcode"
        )


def xcode(action: str, device: dict[str, Any]) -> None:
    # Capture a Team selected in Xcode before xcodegen replaces the generated
    # project. This lets the first physical build register a new device even
    # when Keychain still contains an older account's development certificate.
    team = signing_team()
    generate_project(team)
    run_xcodebuild(
        [
            "xcodebuild", action,
            "-project", str(PROJECT),
            "-scheme", "Commandem",
            "-destination", destination(device),
            "-derivedDataPath", str(DERIVED),
            "-allowProvisioningUpdates",
            f"DEVELOPMENT_TEAM={team}",
        ],
        device,
        team,
        action,
    )


def install(device: dict[str, Any]) -> None:
    xcode("build", device)
    app = DERIVED / "Build/Products/Debug-iphoneos/Commandem.app"
    if not app.exists():
        raise DeviceError(f"device build did not produce {app}")
    run(["xcrun", "devicectl", "device", "install", "app", "--device", device["udid"], str(app)])


def launch(device: dict[str, Any], *, tab: str = "") -> None:
    command = [
        "xcrun", "devicectl", "device", "process", "launch",
        "--device", device["udid"], "--terminate-existing",
    ]
    if tab:
        command += ["--environment-variables", json.dumps({"COMMANDEM_IOS_TAB": tab})]
    command.append(BUNDLE_ID)
    run(command)


def report(device: dict[str, Any]) -> None:
    wireless = device["transport"] == "localNetwork"
    link = "wireless" if wireless else f"cable/fallback ({device['transport']})"
    version = f" · iOS {device['os']}" if device["os"] else ""
    print(f"Device: {device['model']}{version}")
    print(f"Connection: {link}")
    print(f"Developer tunnel: {device['tunnel']}")
    print(f"Developer Mode: {'enabled' if device['developer_mode'] else 'not reported enabled'}")
    print(f"Wireless ready: {'yes' if wireless and device['tunnel'] == 'connected' else 'no'}")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "action",
        choices=("generate", "status", "id", "build", "test", "install", "launch", "approval-check", "screenshot"),
        nargs="?",
        default="status",
    )
    parser.add_argument("output", nargs="?", help="PNG path for screenshot")
    args = parser.parse_args(argv)
    try:
        if args.action == "generate":
            generate_project(os.environ.get("IOS_DEVELOPMENT_TEAM", "").strip())
            return 0
        device = discover(os.environ.get("IOS_DEVICE", "").strip())
        if args.action == "status":
            report(device)
        elif args.action == "id":
            print(device["udid"])
        elif args.action in {"build", "test"}:
            xcode(args.action, device)
        elif args.action == "install":
            install(device)
        elif args.action == "launch":
            launch(device)
        elif args.action == "approval-check":
            install(device)
            launch(device, tab="approvals")
            print("Approval check ready: the installed app is open on Review; one live Allow/Deny remains the owner check.")
        elif args.action == "screenshot":
            output = Path(args.output or "/tmp/commandem-iphone.png").expanduser().resolve()
            output.parent.mkdir(parents=True, exist_ok=True)
            run(
                [
                    "xcrun", "devicectl", "device", "capture", "screenshot",
                    "--device", device["udid"], "--destination", str(output),
                ]
            )
            print(output)
        return 0
    except (DeviceError, subprocess.CalledProcessError, json.JSONDecodeError) as error:
        print(f"commandem iOS device: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
