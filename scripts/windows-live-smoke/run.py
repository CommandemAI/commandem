#!/usr/bin/env python3
"""Use a disposable Mac backend and a Windows guest running Commandem.LiveSmoke."""

import argparse
import base64
from contextlib import contextmanager
import ipaddress
import json
import os
from pathlib import Path
import re
import select
import signal
import socket
import subprocess
import tempfile
import time


def output(argv):
    return subprocess.check_output(argv, text=True, timeout=10)


def verify_network(interface, bind, guest):
    if not re.fullmatch(r"(?:bridge|vmnet)\d+", interface):
        raise ValueError("select a dedicated VM bridge interface")
    if any(not address.is_private or address.is_loopback or address.is_unspecified
           for address in (bind, guest)) or bind == guest:
        raise ValueError("select distinct private IPv4 addresses on the VM link")
    addresses = re.findall(r"^\s*inet (\S+)", output(["/sbin/ifconfig", interface]), re.M)
    route = output(["/sbin/route", "-n", "get", str(guest)])
    if str(bind) not in addresses or not re.search(rf"^\s*interface: {interface}$", route, re.M):
        raise ValueError("host address and guest route must use the selected VM bridge")


@contextmanager
def fixture(fake, parent="/private/tmp"):
    with tempfile.TemporaryDirectory(prefix="cmw-", dir=parent) as temporary:
        root = Path(temporary).resolve()
        for directory in ("home", "state", "tmp", "windows-smoke"):
            (root / directory).mkdir(mode=0o700)
        # Build from an allowlist so provider credentials and owner paths are absent.
        env = {
            "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            "HOME": str(root / "home"),
            "COMMANDEM_HOME": str(root / "state"),
            "COMMANDEM_SUPPORT_DIR": str(root / "state"),
            "TMPDIR": str(root / "tmp"),
            "COMMANDEM_CLAUDE_BIN": str(fake),
            "COMMANDEM_FAKE_CLAUDE_MODE_FILE": str(root / "mode"),
            "COMMANDEM_FAKE_CLAUDE_PROOF": str(root / "proof.jsonl"),
            "COMMANDEM_POWER_MODE": "0",
            "COMMANDEM_CHAT_ALLOW_OVERRIDE": "0",
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_CONFIG_GLOBAL": "/dev/null",
        }
        yield root, env


def run_local(root, env, argv):
    result = subprocess.run(argv, cwd=root, env=env, capture_output=True, text=True, timeout=20)
    if result.returncode:
        raise RuntimeError(f"fixture setup failed: {Path(argv[0]).name} {argv[1]}")
    return result.stdout


@contextmanager
def server(binary, root, env, bind, dispatch):
    with socket.socket() as reserve:
        reserve.bind((str(bind), 0))
        port = reserve.getsockname()[1]
    address = f"{bind}:{port}"
    token = root / "token"
    if not token.exists():
        token.write_text(os.urandom(32).hex() + "\n")
        token.chmod(0o600)
    args = [binary, "web", "--listen", address, "--token-file", token]
    if dispatch:
        args.append("--allow-dispatch")
    with (root / "server.log").open("wb") as log:
        child = subprocess.Popen(args, cwd=root, env=env, stdout=log, stderr=log,
                                 start_new_session=True)
        try:
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline and child.poll() is None:
                try:
                    with socket.create_connection((str(bind), port), timeout=1):
                        break
                except OSError:
                    time.sleep(0.05)
            else:
                raise RuntimeError("isolated HTTPS server did not start")
            yield "https://" + address
        finally:
            # Own the entire server process group, even when setup fails.
            try:
                os.killpg(child.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                child.wait(timeout=3)
            except subprocess.TimeoutExpired:
                pass
            try:
                os.killpg(child.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            child.wait(timeout=3)


def guest_command(host, dll, phase):
    quote = "'" + dll.replace("'", "''") + "'"
    powershell = f"""
$env:Path = [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')
$settings = Join-Path $env:TEMP ('commandem-live-smoke-' + [guid]::NewGuid())
$null = New-Item -ItemType Directory -Path $settings -ErrorAction Stop
try {{ & dotnet {quote} '{phase}' $settings; $result = $LASTEXITCODE }}
finally {{ Remove-Item -LiteralPath $settings -Force -Recurse }}
exit $result
"""
    encoded = base64.b64encode(powershell.encode("utf-16le")).decode("ascii")
    return ["ssh", "-T", "-oBatchMode=yes", "-oConnectTimeout=8", "-oForwardAgent=no", host,
            "powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded]


def proof(root):
    path = root / "proof.jsonl"
    return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []


def start_time(pid):
    result = subprocess.run(["/bin/ps", "-p", str(pid), "-o", "lstart="],
                            capture_output=True, text=True, timeout=1)
    return result.stdout.strip()


def stop_guest(argv, payload, root):
    with subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, text=True) as proc:
        try:
            proc.stdin.write(payload + "\n")
            proc.stdin.flush()
            ready, _, _ = select.select([proc.stdout], [], [], 45)
            if not ready or proc.stdout.readline().strip() != "ready-to-stop":
                raise RuntimeError("Windows did not reach the heartbeat")
            row = proof(root)[-1]
            if row["event"] != "start" or row["mode"] != "long":
                raise RuntimeError("missing long fake process proof")
            pid = row["pid"]
            identity = start_time(pid)
            if not identity:
                raise RuntimeError("long fake was not alive before Stop")
            start = time.monotonic()
            proc.stdin.write("stop\n")
            proc.stdin.flush()
            while start_time(pid) == identity:
                if time.monotonic() - start >= 5:
                    raise RuntimeError("long fake remained alive five seconds after Stop")
                time.sleep(0.05)
            elapsed = time.monotonic() - start
            if elapsed > 5:
                raise RuntimeError("could not verify Stop within five seconds")
            stdout, _ = proc.communicate(timeout=10)
            return proc.returncode, stdout, {"pid": pid, "start": identity, "seconds": round(elapsed, 3)}
        finally:
            if proc.poll() is None:
                proc.kill()


def run_phase(args, root, env, url, phase, mode):
    (root / "mode").write_text(mode + "\n")
    scope = "read" if phase == "read" else "dispatch"
    pair = run_local(root, env, [args.commandem, "pair", "--url", url, "--scope", scope, "--json"])
    payload = json.loads(pair)["payload"]
    argv = guest_command(args.ssh_host, args.guest_dll, phase)
    before = len(proof(root))
    stop = None
    if phase == "stop":
        code, stdout, stop = stop_guest(argv, payload, root)
    else:
        result = subprocess.run(argv, input=payload + "\n", stderr=subprocess.DEVNULL,
                                stdout=subprocess.PIPE, text=True, timeout=50)
        code, stdout = result.returncode, result.stdout
    lines = stdout.splitlines()
    try:
        receipt = json.loads(lines[-1])
    except (IndexError, ValueError):
        raise RuntimeError(f"{phase}: guest produced no JSON receipt (exit {code})") from None
    receipt["guestExit"] = code
    events = proof(root)[before:]
    receipt["fakeEvents"] = events
    if stop is not None:
        receipt["macReap"] = stop
    return receipt


def smoke(args, evidence):
    with fixture(args.fake) as (root, env):
        run_local(root, env, ["/usr/bin/git", "init", "-q", root / "windows-smoke"])
        (root / "windows-smoke" / "commandem.toml").write_text('manifest_schema = 1\nname = "windows-smoke"\n')
        run_local(root, env, [args.commandem, "add", root / "windows-smoke"])
        with server(args.commandem, root, env, args.bind, dispatch=True) as url:
            evidence["bind"] = url
            for name, phase, mode in (
                ("red", "allow", "hello"),
                ("hello", "hello", "hello"),
                ("allow", "allow", "approve"),
                ("deny", "deny", "approve"),
                ("stop", "stop", "long"),
                ("read", "read", "hello"),
            ):
                row = run_phase(args, root, env, url, phase, mode)
                evidence["checks"][name] = row
                if name == "red":
                    passed = row["guestExit"] == 1 and row.get("failureStep") == "no-confirm"
                else:
                    passed = row["guestExit"] == 0 and row["passed"]
                passed = passed and row["architecture"] == "Arm64"
                if name == "red":
                    passed = passed and [(event["mode"], event["event"]) for event in row["fakeEvents"]] == [
                        ("hello", "start"),
                    ]
                if name in ("allow", "deny"):
                    decisions = [event["decision"] for event in row["fakeEvents"]
                                 if event["event"] == "hook-decision"]
                    passed = passed and decisions == [name] and row["mutatingRequests"] == 2
                if name == "read":
                    passed = passed and row["mutatingRequests"] == 0 and not row["fakeEvents"]
                if not passed:
                    raise RuntimeError(f"{name}: receipt did not meet the expected criterion")
        with server(args.commandem, root, env, args.bind, dispatch=False) as url:
            row = run_phase(args, root, env, url, "disabled", "hello")
            evidence["checks"]["disabled"] = row
            if (row["guestExit"] or not row["passed"] or row["architecture"] != "Arm64" or
                    row["fakeEvents"] or row["status"] != 403):
                raise RuntimeError("disabled: expected HTTP 403 and no fake launch")
    evidence["fixtureRemoved"] = not root.exists()
    return evidence["fixtureRemoved"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--interface", required=True)
    parser.add_argument("--bind", type=ipaddress.IPv4Address, required=True)
    parser.add_argument("--guest", type=ipaddress.IPv4Address, required=True)
    parser.add_argument("--ssh-host", required=True)
    parser.add_argument("--guest-dll", required=True)
    parser.add_argument("--commandem", type=Path, required=True)
    parser.add_argument("--fake", type=Path, required=True)
    parser.add_argument("--receipt", type=Path, required=True)
    args = parser.parse_args()
    args.commandem = args.commandem.resolve(strict=True)
    args.fake = args.fake.resolve(strict=True)
    evidence = {"interface": args.interface, "checks": {}, "passed": False}
    with open(args.receipt, "x", opener=private_create) as receipt:
        try:
            verify_network(args.interface, args.bind, args.guest)
            evidence["passed"] = smoke(args, evidence)
        except (ValueError, OSError, RuntimeError, subprocess.SubprocessError) as error:
            # Exception text can contain child commands. Never persist argv or stderr.
            evidence["failure"] = str(error) if type(error) is RuntimeError else type(error).__name__
        json.dump(evidence, receipt, indent=2)
        receipt.write("\n")
    return 0 if evidence["passed"] else 1


def private_create(path, flags):
    return os.open(path, flags, 0o600)


if __name__ == "__main__":
    raise SystemExit(main())
