#!/usr/bin/env python3
"""One bounded local native-URL fixture; never builds, signs, or installs."""
import argparse
import ctypes
import hashlib
import json
import os
from pathlib import Path
import plistlib
import signal
import stat
import subprocess
import tempfile
import time
import uuid


def require(condition, reason):
    if not condition:
        raise RuntimeError(reason)


def digest(path):
    result = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            result.update(block)
    return result.hexdigest()


def inventory(root):
    result = {}
    for path in sorted(root.rglob("*")):
        info = path.lstat()
        row = {"mode": stat.S_IMODE(info.st_mode), "size": info.st_size,
               "mtime_ns": info.st_mtime_ns, "inode": info.st_ino}
        if stat.S_ISREG(info.st_mode):
            row["sha256"] = digest(path)
        elif stat.S_ISLNK(info.st_mode):
            row["symlink"] = os.readlink(path)
        elif not stat.S_ISDIR(info.st_mode):
            raise RuntimeError("unexpected installed bundle entry")
        result[str(path.relative_to(root))] = row
    return result


def processes():
    # Content-free comm/birth census, not command arguments or chat pipes.
    output = subprocess.run(["/bin/ps", "-ww", "-axo", "pid=,lstart=,comm="],
                            capture_output=True, text=True, timeout=10, check=True).stdout
    rows = {}
    for line in output.splitlines():
        fields = line.split(None, 6)
        if len(fields) == 7:
            rows[int(fields[0])] = {"birth": " ".join(fields[1:6]), "comm": fields[6]}
    return rows


def default_handler():
    # Public NSWorkspace metadata only; no URL opening or scheme registration.
    ctypes.CDLL("/System/Library/Frameworks/AppKit.framework/AppKit")
    objc = ctypes.CDLL("/usr/lib/libobjc.A.dylib")
    objc.objc_getClass.restype = ctypes.c_void_p
    objc.objc_getClass.argtypes = [ctypes.c_char_p]
    objc.sel_registerName.restype = ctypes.c_void_p
    objc.sel_registerName.argtypes = [ctypes.c_char_p]
    address = ctypes.cast(objc.objc_msgSend, ctypes.c_void_p).value

    def send(obj, selector, *arguments):
        signature = ctypes.CFUNCTYPE(ctypes.c_void_p, ctypes.c_void_p,
                                     ctypes.c_void_p, *([ctypes.c_void_p] * len(arguments)))
        return signature(address)(obj, objc.sel_registerName(selector.encode()), *arguments)

    pool = send(send(objc.objc_getClass(b"NSAutoreleasePool"), "alloc"), "init")
    try:
        value = ctypes.c_char_p(b"commandem://open/window-reuse-handler-census")
        text = send(objc.objc_getClass(b"NSString"), "stringWithUTF8String:", ctypes.cast(value, ctypes.c_void_p))
        url = send(objc.objc_getClass(b"NSURL"), "URLWithString:", text)
        workspace = send(objc.objc_getClass(b"NSWorkspace"), "sharedWorkspace")
        application = send(workspace, "URLForApplicationToOpenURL:", url)
        require(application, "default commandem handler was unavailable")
        path = send(application, "path")
        pointer = send(path, "UTF8String")
        return ctypes.string_at(pointer).decode("utf-8")
    finally:
        send(pool, "drain")


def write_private(path, data):
    with path.open("xb") as output:
        output.write(data)
    path.chmod(0o600)


def rows(path, nonce, pid, closed=False):
    if not path.exists():
        return []
    require(path.stat().st_size < 262144, "fixture receipt exceeded bound")
    raw = path.read_bytes()
    if not raw.endswith(b"\n"):
        require(not closed, "closed fixture receipt ended in a partial line")
        raw = raw[:raw.rfind(b"\n") + 1]  # unfinished live line is pending
    items = [json.loads(line) for line in raw.splitlines()]
    for index, row in enumerate(items, 1):
        require(row["schema"] == 1 and row["sequence"] == index,
                "unexpected fixture schema or sequence")
        require(row["nonce"] == nonce and row["pid"] == pid,
                "receipt came from another fixture or process")
    return items


def command_file(root, value):
    temporary = root / ("command-" + uuid.uuid4().hex + ".tmp")
    write_private(temporary, value.encode())
    os.replace(temporary, root / "command.txt")


def wait_phase(path, nonce, pid, phase, callback=None):
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        found = [item for item in rows(path, nonce, pid)
                 if item["phase"] == phase and
                 (callback is None or item.get("callback") == callback)]
        require(len(found) <= 1, "duplicate fixture phase")
        if found:
            return found[0]
        time.sleep(0.05)
    raise RuntimeError("actual fixture phase was not delivered: " + phase)


def census(row, count):
    windows = row["windows"]
    numbers = [window["number"] for window in windows]
    require(len(windows) == count and len(set(numbers)) == count,
            "unexpected native main-window count")
    require(all(type(number) is int and number > 0 for number in numbers),
            "native window number was not assigned")
    require(row["registry"] == sorted(numbers), "native marker and production registry disagree")
    require(all(window["visible"] and window["marker"].startswith("window-reuse-")
                and window["content"] != "none" for window in windows),
            "native content or fixture marker missing")
    return windows


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--expect", choices=["refuse", "reuse", "duplicate"], required=True)
    options = parser.parse_args()
    binary = options.binary.resolve(strict=True)
    require(binary.is_file() and os.access(binary, os.X_OK), "missing reviewed debug binary")
    root = Path(tempfile.mkdtemp(prefix="commandem-window-reuse-", dir="/private/tmp"))
    root.chmod(0o700)
    nonce = uuid.uuid4().hex
    bundle = root / "WindowReuseFixture.app"
    executable = bundle / "Contents/MacOS/WindowReuseFixture"
    executable.parent.mkdir(parents=True, mode=0o700)
    support = root / "support"
    support.mkdir(mode=0o700)
    # A faithful copy of only the executable; resource accessors continue to
    # point at its existing build cache. No codesign or shared app packaging.
    with binary.open("rb") as source, executable.open("xb") as target:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            target.write(block)
    executable.chmod(0o700)
    require(digest(executable) == digest(binary), "fixture executable copy mismatch")
    info = {"CFBundleExecutable": "WindowReuseFixture", "CFBundleIdentifier":
            "org.commandem.fixture.windowreuse." + nonce, "CFBundleName": "WindowReuseFixture",
            "CFBundlePackageType": "APPL", "CFBundleVersion": "1",
            "WindowReuseFixtureNonce": nonce, "LSUIElement": True}
    write_private(bundle / "Contents/Info.plist", plistlib.dumps(info, sort_keys=True))
    owner_bundle = Path("/Applications/Commandem.app")
    owner_executable = str(owner_bundle / "Contents/MacOS/Commandem")
    before_bundle = inventory(owner_bundle)
    before_processes = processes()
    owner_before = {pid: row for pid, row in before_processes.items() if row["comm"] == owner_executable}
    before_handler = default_handler()
    write_private(root / "before.json", json.dumps({"owner": owner_before,
                  "bundle": before_bundle, "handler": before_handler,
                  "binary_sha256": digest(binary)}, sort_keys=True, indent=2).encode())
    environment = os.environ.copy()
    for key in list(environment):
        if key.startswith(("COMMANDEM_", "POLARIS_")):
            del environment[key]
    environment.update({"COMMANDEM_WINDOW_REUSE_PROBE": str(root),
                        "COMMANDEM_WINDOW_REUSE_NONCE": nonce,
                        "COMMANDEM_HOME": str(support), "COMMANDEM_SUPPORT_DIR": str(support),
                        "COMMANDEM_SOAK": "1"})
    if options.expect == "refuse":
        for key in list(environment):
            if key.startswith(("COMMANDEM_", "POLARIS_")):
                del environment[key]
    result = {"expect": options.expect, "root": str(root), "eligible": False}
    process = None
    birth = None
    command = root / "command.txt"
    try:
        with (root / "native.stdout").open("xb") as stdout, (root / "native.stderr").open("xb") as stderr:
            stdout_path, stderr_path = root / "native.stdout", root / "native.stderr"
            stdout_path.chmod(0o600)
            stderr_path.chmod(0o600)
            process = subprocess.Popen(["/usr/bin/nice", "-n", "15", str(executable)],
                                       env=environment, stdout=stdout, stderr=stderr)
            result["pid"] = process.pid
            receipt = root / "events.jsonl"
            if options.expect == "refuse":
                result["native_exit"] = process.wait(timeout=10)
                require(result["native_exit"] == 78, "absent-env reserved bundle did not refuse naturally78")
                require(not receipt.exists(), "refused fixture entered validated probe lifecycle")
                require("window-reuse-probe: invalid private fixture identity or isolation environment"
                        in stderr_path.read_text(), "explicit isolation refusal was not delivered")
            else:
                deadline = time.monotonic() + 3
                while time.monotonic() < deadline:
                    birth = processes().get(process.pid)
                    if birth is not None and birth["comm"] == str(executable):
                        break
                    time.sleep(0.05)
                require(birth is not None and birth["comm"] == str(executable),
                        "owned fixture executable missing from census")
            ready = None if options.expect == "refuse" else wait_phase(receipt, nonce, process.pid, "ready")
            original = None if ready is None else census(ready, 1)[0]
            result["ready"] = ready
            requests = [] if options.expect == "refuse" else ["first", "second"]
            for ordinal, label in enumerate(requests, 1):
                token = label + "-" + nonce
                url = "commandem://open/" + token
                argv = ["/usr/bin/open", "-g", "-a", str(bundle)]
                for key in ["COMMANDEM_WINDOW_REUSE_PROBE", "COMMANDEM_WINDOW_REUSE_NONCE",
                            "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_SOAK"]:
                    argv.extend(["--env", key + "=" + environment[key]])
                argv.append(url)
                operation = subprocess.run(argv, env=environment, capture_output=True, timeout=10)
                write_private(root / (label + "-open.json"), json.dumps({"argv":
                    argv, "returncode": operation.returncode,
                    "stdout": operation.stdout.decode(errors="replace"),
                    "stderr": operation.stderr.decode(errors="replace")}, sort_keys=True).encode())
                require(operation.returncode == 0, "native URL sender refused")
                after = wait_phase(receipt, nonce, process.pid, "url-after", ordinal)
                require(after["token"] == "/" + token and after["navigation"] == token,
                        "actual production URL/navigation treatment missing")
                count = 1 if options.expect == "reuse" else 2
                windows = census(after, count)
                result[label] = after
                require(original in windows, "original native frame/content/fixture state changed")
                if options.expect == "duplicate":
                    break
            if options.expect == "reuse":
                command_file(root, "new-window " + nonce + "\n")
                opposite = wait_phase(receipt, nonce, process.pid, "new-window-after")
                windows = census(opposite, 2)
                require(original in windows, "explicit New Window replaced the original")
                result["opposite"] = opposite
            if options.expect != "refuse":
                command_file(root, "quit " + nonce + "\n")
                result["native_exit"] = process.wait(timeout=10)
                require(result["native_exit"] == 0, "fixture did not terminate naturally")
                rows(receipt, nonce, process.pid, closed=True)
            result["eligible"] = True
    except BaseException as error:
        result["error"] = str(error)
    finally:
        try:
            if process is not None:
                process.poll()  # reap a naturally exited direct child before census
            own = {pid: row for pid, row in processes().items() if row["comm"] == str(executable)}
            result["cleanup"] = []
            if own:
                result["eligible"] = False
            for pid, identity in own.items():
                require(processes().get(pid) == identity, "refused changed fixture process identity")
                os.kill(pid, signal.SIGTERM)
                result["cleanup"].append({"pid": pid, "birth": identity["birth"], "signal": "SIGTERM"})
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline:
                if process is not None:
                    process.poll()
                remaining = {pid: row for pid, row in processes().items() if row["comm"] == str(executable)}
                if not remaining:
                    break
                time.sleep(0.1)
            for pid, identity in remaining.items():
                require(pid in own and identity == own[pid], "refused unknown fixture process")
                require(processes().get(pid) == identity, "refused changed fixture process identity")
                os.kill(pid, signal.SIGKILL)
                result["cleanup"].append({"pid": pid, "birth": identity["birth"], "signal": "SIGKILL"})
            if process is not None:
                process.wait(timeout=5)
                result.setdefault("native_exit", process.returncode)
            after_processes = processes()
            owner_after = {pid: row for pid, row in after_processes.items() if row["comm"] == owner_executable}
            result["owned_absent"] = not any(row["comm"] == str(executable) for row in after_processes.values())
            result["owner_preserved"] = owner_before == owner_after
            result["installed_bundle_preserved"] = before_bundle == inventory(owner_bundle)
            result["handler_preserved"] = before_handler == default_handler()
            result["eligible"] = result["eligible"] and all(result[key] for key in
                ["owned_absent", "owner_preserved", "installed_bundle_preserved", "handler_preserved"])
        except BaseException as error:
            result["eligible"] = False
            result["release_error"] = str(error)
        write_private(root / "result.json", json.dumps(result, sort_keys=True, indent=2).encode())
        print(json.dumps({"root": str(root), "eligible": result["eligible"], "error": result.get("error")}))
    return 0 if result["eligible"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
