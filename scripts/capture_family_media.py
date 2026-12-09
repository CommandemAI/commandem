#!/opt/homebrew/bin/python3.13
"""One Terminal-launched Harbor media capture. No arguments, installs or providers.

The external capture subprocess uses Terminal's existing Screen Recording
authorization; the fresh demo app is not granted a new permission. This script
does not request or change permissions. Each invocation
creates a new retained private seed, logs and output; no destination is reset.
"""
import ctypes
import datetime as dt
import importlib.util
import json
import math
import os
from pathlib import Path
import shutil
import signal
import stat
import struct
import subprocess
import sys
import tempfile
import time
import zlib

BASE = "2d92e1d5685e158cbee0e8847f8e26b2277acf83"
EXPECTED = tuple(f"harbor-{screen}-{theme}" for screen in (
    "01-chat-overview", "02-settings-agents", "03-plan-active-now",
    "04-saved-history", "05-overview") for theme in ("light", "dark"))
ROOT = Path(__file__).resolve().parent.parent
APPROVED_CAPTURE_SOURCES = {"menubar/Sources/CommandemMenuBar/LiveSnapshot.swift",
                  "menubar/Sources/CommandemMenuBar/SeededDemoWorkspace.swift",
                  "menubar/Sources/CommandemMenuBar/CommandemWindow.swift",
                  "menubar/Sources/CommandemMenuBar/ChatHistoryPaneBinding.swift",
                  "menubar/Sources/CommandemMenuBar/CommandemChatPane.swift",
                  "menubar/Sources/CommandemMenuBar/ProjectOverviewView.swift",
                  "menubar/Sources/CommandemMenuBar/ProjectOverviewModel.swift",
                  "menubar/Sources/CommandemMenuBar/ChatTranscriptViews.swift",
                  "menubar/Sources/CommandemMenuBar/RoadmapBoardView.swift",
                  "menubar/Sources/CommandemMenuBar/SettingsWindow.swift",
                  "menubar/Sources/CommandemMenuBar/PrivateDemoLaunch.swift",
                  "menubar/Sources/CommandemMenuBar/ProjectOverviewTab.swift",
                  "cmd/commandem/plan_demo_test.go",
                  "cmd/commandem/plan.go"}


def read_module(name):
    spec = importlib.util.spec_from_file_location(name, ROOT / "scripts" / (name + ".py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def expected_for_theme(theme):
    if theme not in ("light", "dark"):
        raise ValueError("fixed light or dark capture theme required")
    # Saved history is last: a failure there preserves the four other screens.
    return tuple(f"harbor-{screen}-{theme}" for screen in (
        "01-chat-overview", "02-settings-agents", "03-plan-active-now",
        "05-overview", "04-saved-history"))


def png_dimensions(path):
    with path.open("rb") as source:
        header = source.read(33)
    if len(header) != 33 or header[:16] != b"\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR" \
            or zlib.crc32(header[12:29]) != struct.unpack(">I", header[29:33])[0]:
        raise ValueError("valid PNG IHDR required")
    width, height = struct.unpack(">II", header[16:24])
    if not 1 <= width <= 16384 or not 1 <= height <= 16384:
        raise ValueError("bounded positive PNG dimensions required")
    return width, height


def validate_summary(output, theme=None, allow_history_failure=False):
    """Opaque pixels are necessary, not visual acceptance or a provider result."""
    expected = EXPECTED if theme is None else expected_for_theme(theme)
    path = output / "CAPTURE_SUMMARY.json"
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 65536:
        raise ValueError("bounded regular capture summary required")
    summary = json.loads(path.read_text())
    if summary.get("schema_version") != 1 or not isinstance(summary.get("images"), list):
        raise ValueError("capture summary schema refused")
    if summary.get("readiness_only", False) is not False:
        raise ValueError("readiness is not image evidence")
    failures = summary.get("state_failures", [])
    if not isinstance(failures, list):
        raise ValueError("capture failures must be a list")
    if failures:
        if not allow_history_failure or theme is None or not isinstance(failures, list) \
                or len(failures) != 1 or not isinstance(failures[0], dict) \
                or set(failures[0]) != {"state", "error"} or failures[0]["state"] != "saved-history" \
                or not isinstance(failures[0]["error"], str) or not 1 <= len(failures[0]["error"]) <= 4096:
            raise ValueError("unaccepted capture state failure")
        expected = expected[:-1]
    images = summary["images"]
    if any(not isinstance(row, dict) for row in images):
        raise ValueError("capture image rows must be objects")
    if len(images) != len(expected) or [row.get("name") for row in images] != list(expected):
        raise ValueError("exact ordered capture summary required")
    if {p.name for p in output.glob("*.png")} != {name + ".png" for name in expected}:
        raise ValueError("exact expected PNG files required")
    for row in images:
        fraction = row.get("opaque_fraction")
        png = output / (row["name"] + ".png")
        if row.get("source") != "external-window-composited" or type(fraction) not in (float, int) \
                or not math.isfinite(fraction) or not 0.80 <= fraction <= 1.0 \
                or type(row.get("opaque")) not in (float, int) or row["opaque"] != fraction \
                or row.get("complete") is not True:
            raise ValueError("incomplete or noncomposited image: " + row["name"])
        if png.is_symlink() or not png.is_file() or not 8 < png.stat().st_size <= 32 * 1024 * 1024:
            raise ValueError("bounded regular PNG required")
        if type(row.get("width")) is not int or type(row.get("height")) is not int \
                or (row["width"], row["height"]) != png_dimensions(png):
            raise ValueError("capture dimensions differ from PNG IHDR")
    return summary


def validate_readiness_summary(output, theme):
    path = output / "CAPTURE_SUMMARY.json"
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 65536:
        raise ValueError("bounded regular readiness summary required")
    summary = json.loads(path.read_text())
    if summary.get("schema_version") != 1 or summary.get("readiness_only") is not True \
            or summary.get("state_failures", []) != [] or list(output.glob("*.png")):
        raise ValueError("readiness summary failed or contains image evidence")
    rows = summary.get("images")
    if not isinstance(rows, list) or len(rows) != 5 or any(not isinstance(row, dict) for row in rows) \
            or [row.get("name") for row in rows] != list(expected_for_theme(theme)):
        raise ValueError("exact five readiness states required")
    for row in rows:
        if row.get("source") != "readiness-only" or row.get("complete") is not False \
                or any(type(row.get(key)) not in (int, float) or row[key] != 0
                       for key in ("opaque_fraction", "opaque")) \
                or any(type(row.get(key)) is not int or row[key] != 0 for key in ("width", "height")):
            raise ValueError("readiness must not claim rendered pixels")
    return summary


def validate_request(value, process_id, ordinal, theme):
    expected = expected_for_theme(theme)
    if not isinstance(value, dict) or set(value) != {"schema_version", "name", "window_id", "process_id", "ordinal"}:
        raise ValueError("capture request schema refused")
    if type(value["schema_version"]) is not int or value["schema_version"] != 1 \
            or type(value["process_id"]) is not int or value["process_id"] != process_id \
            or type(value["ordinal"]) is not int or value["ordinal"] != ordinal \
            or not 1 <= ordinal <= len(expected) or value["name"] != expected[ordinal - 1] \
            or type(value["window_id"]) is not int or not 1 <= value["window_id"] <= 0xffffffff:
        raise ValueError("capture request identity, order or window refused")
    return value


def request_image(output, child, last_request, ordinal, deadline, diagnostics, theme, readiness_only=False):
    path = output / "CAPTURE_REQUEST.json"
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        return None
    with os.fdopen(fd, "rb") as source:
        info = os.fstat(source.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_nlink != 1 \
                or stat.S_IMODE(info.st_mode) != 0o600 or not 1 <= info.st_size <= 2048:
            raise ValueError("bounded owned regular capture request required")
        raw = source.read(2049)
        if len(raw) != info.st_size:
            raise ValueError("capture request changed or exceeded bound")
    value = json.loads(raw)
    if last_request is not None and value == last_request:
        return None  # The app has not advanced after the last acknowledgement.
    value = validate_request(value, child.pid, ordinal, theme)
    name = value["name"]
    pending, final = output / (name + ".pending.png"), output / (name + ".png")
    if pending.exists() or pending.is_symlink() or final.exists() or final.is_symlink():
        raise ValueError("capture destination already exists")
    if not readiness_only:
        log_path = output / (name + ".capture.log")
        try:
            with log_path.open("xb") as log:
                subprocess.run([sys.executable, "-IB", str(ROOT / "scripts/capture_owned_window.py"),
                                str(child.pid), str(value["window_id"]), str(pending)], check=True,
                               timeout=max(0.001, min(15, deadline - time.monotonic())),
                               stdout=log, stderr=subprocess.STDOUT)
        except subprocess.SubprocessError as error:
            detail = log_path.read_bytes()[:4096].decode("utf-8", errors="replace")
            message = f"external window capture failed for {name}: {error}; stderr: {detail}"
            diagnostics.write((message + "\n").encode())
            diagnostics.flush()
            raise ValueError(message) from error
        if pending.is_symlink() or not pending.is_file() or not 8 < pending.stat().st_size <= 32 * 1024 * 1024:
            raise ValueError("bounded captured PNG required")
        with pending.open("rb") as source:
            if source.read(8) != b"\x89PNG\r\n\x1a\n":
                raise ValueError("external capture is not PNG")
        # Atomic no-replace publication; unlike rename(), link refuses a preexisting
        # destination. Both names are in this run's owned private output directory.
        os.link(pending, final)
        pending.unlink()
    ack = output / "CAPTURE_ACK.pending.json"
    with ack.open("x") as stream:
        response = {"schema_version": 1, "name": name, "ordinal": ordinal}
        if readiness_only:
            response["readiness_only"] = True
        json.dump(response, stream)
    ack.replace(output / "CAPTURE_ACK.json")
    return value


def content_crops(run, aggregate):
    """Approved continuous detail crops; originals remain unchanged evidence."""
    destination = run / "content-crops"
    destination.mkdir(mode=0o700)
    rows = []
    for name in EXPECTED:
        source = aggregate / (name + ".png")
        if png_dimensions(source) != (1500, 929):
            raise ValueError("content crop requires reviewed 1500x929 source geometry")
        target = destination / (source.stem + "-content-crop.png")
        subprocess.run(["/usr/bin/sips", "--cropToHeightWidth", "788", "1500",
                        "--cropOffset", "112", "0", str(source), "--out", str(target)],
                       check=True, capture_output=True, timeout=15)
        if png_dimensions(target) != (1500, 788):
            raise ValueError("continuous crop dimensions refused")
        rows.append({"source": str(source), "path": str(target),
                     "source_dimensions": [1500, 929], "dimensions": [1500, 788],
                     "capture_source": "continuous crop of retained external-window-composited image",
                     "crop_rectangle_top_left": [0, 112, 1500, 788],
                     "original_retained": True,
                     "label": "Cropped fictional Harbor demo; same top112/bottom29 crop for every screen; window chrome omitted; no stitching. Full originals retained; hero ghost cause unresolved."})
    (destination / "CROP_MANIFEST.json").write_text(json.dumps(rows, indent=2) + "\n")
    return rows


def main():
    if len(sys.argv) != 1:
        raise ValueError("this capture script accepts no arguments")
    if sys.flags.optimize or sys.platform != "darwin":
        raise ValueError("unoptimized macOS Python required")
    mode = os.environ.get("COMMANDEM_CAPTURE_READINESS_ONLY")
    if mode not in (None, "1"):
        raise ValueError("readiness-only opt-in must be exactly 1 or absent")
    readiness_only = mode == "1"
    os.umask(0o077)
    home = Path.home().resolve(strict=True)
    # Heavy builds go through the machine's build slots (`commandem slot
    # run`); the old orchestration/swiftlock.sh queue is retired (m-d881024a
    # task 13).
    queue = home / "go/bin/commandem"
    if not queue.is_file():
        raise ValueError("commandem CLI required for `slot run` (make install-native)")
    git = lambda *args: subprocess.check_output(["/usr/bin/git", *args], cwd=ROOT,
                                                env={"PATH": "/usr/bin:/bin"}, text=True).strip()
    subprocess.run(["/usr/bin/git", "merge-base", "--is-ancestor", BASE, "HEAD"],
                   cwd=ROOT, env={"PATH": "/usr/bin:/bin"}, check=True)
    # The Terminal run must use the committed capture implementation.
    subprocess.run(["/usr/bin/git", "diff", "--quiet", "HEAD", "--", "menubar/Sources", "cmd", "internal", "go.mod", "go.sum", "scripts/demo_workspace.py", "scripts/demo_workspace_launch.py", "scripts/demo_workspace_cli.py", "scripts/capture_family_media.py"],
                   cwd=ROOT, env={"PATH": "/usr/bin:/bin"}, check=True)
    untracked = git("ls-files", "--others", "--exclude-standard", "--", "menubar/Sources", "cmd", "internal")
    if untracked:
        raise ValueError("untracked production source refused")
    # Prevent a later branch adoption from silently capturing a different UI/CLI.
    changed = set(git("diff", "--name-only", BASE, "--", "menubar/Sources", "cmd", "internal", "go.mod", "go.sum").splitlines())
    if changed - APPROVED_CAPTURE_SOURCES:
        raise ValueError("production source differs from the approved capture base")
    evidence = home / "Library/Application Support/commandem/orchestration/evidence/codex-family-media-20261111-r1"
    evidence.mkdir(parents=True, exist_ok=True)
    run = Path(tempfile.mkdtemp(prefix="terminal-", dir=evidence)).resolve(strict=True)
    print("Retained capture run:", run, flush=True)
    cg = ctypes.CDLL("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
    cg.CGMainDisplayID.restype = ctypes.c_uint32
    cg.CGDisplayIsAsleep.argtypes = [ctypes.c_uint32]
    cg.CGDisplayIsAsleep.restype = ctypes.c_uint32
    (run / "DISPLAY_STATE.json").write_text(json.dumps({"display_asleep_at_start":
        bool(cg.CGDisplayIsAsleep(cg.CGMainDisplayID())), "awake_wrapper": "caffeinate -d -i"}) + "\n")
    build_home = run / "build-home"
    for relative in ("", "tmp", "support"):
        (build_home / relative).mkdir(mode=0o700, exist_ok=not relative)
    developer = "/Applications/Xcode.app/Contents/Developer"
    env = {"PATH": "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
           "HOME": str(build_home), "CFFIXED_USER_HOME": str(build_home),
           "TMPDIR": str(build_home / "tmp"), "LANG": "en_US.UTF-8",
           "COMMANDEM_HOME": str(build_home / "support"),
           "COMMANDEM_SUPPORT_DIR": str(build_home / "support"),
           "COMMANDEM_NO_DOTENV": "1", "COMMANDEM_NO_WEEK_BG": "1",
           "GOMAXPROCS": "2", "GOFLAGS": "-p=2", "GOENV": "off", "GOWORK": "off",
           "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local",
           "GOPATH": str(home / "go"), "GOCACHE": str(home / "Library/Caches/go-build"),
           "GIT_TERMINAL_PROMPT": "0", "GCM_INTERACTIVE": "never", "GIT_ALLOW_PROTOCOL": "file:https",
           "GIT_SSH_COMMAND": "/usr/bin/false", "DEVELOPER_DIR": developer}
    env["SDKROOT"] = subprocess.check_output(["/usr/bin/xcrun", "--sdk", "macosx", "--show-sdk-path"],
                                            env=env, text=True, timeout=15).strip()
    def command(name, argv, cwd, timeout, command_env=env):
        with (run / (name + ".log")).open("xb") as log:
            child = subprocess.Popen(argv, cwd=cwd, env=command_env, stdout=log,
                                     stderr=subprocess.STDOUT, start_new_session=True)
            try:
                code = child.wait(timeout=timeout)
            except subprocess.TimeoutExpired:
                # The queue/build wrappers must not outlive a timed-out caller.
                # Signal only the process group created by this invocation.
                try:
                    os.killpg(child.pid, signal.SIGTERM)
                    child.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    os.killpg(child.pid, signal.SIGKILL)
                    child.wait(timeout=15)
                except ProcessLookupError:
                    child.wait(timeout=15)
                raise ValueError(name + " timed out; retained logs may be incomplete")
        if code:
            raise ValueError(name + " failed; see its retained log")
    # Queue gets the real HOME; only the inner build receives the private HOME.
    build = ["/usr/bin/env", "-i", *[key + "=" + value for key, value in env.items()],
             "/usr/bin/nice", "-n", "15", "./swiftpm.sh", "build", "--skip-update", "--jobs", "2"]
    command("swift-build", ["/usr/bin/caffeinate", "-d", "-i", str(queue), "slot", "run",
                            "--label", "capture-swift-build", "--", *build],
            ROOT / "menubar", 3600, {"HOME": str(home), "PATH": env["PATH"]})
    cli = run / "commandem"
    command("cli-build", ["/usr/bin/nice", "-n", "15", "go", "build", "-buildvcs=false",
                          "-o", str(cli), "./cmd/commandem"], ROOT, 900)
    seed, launcher = read_module("demo_workspace"), read_module("demo_workspace_launch")
    aggregate = run / "captures"
    aggregate.mkdir(mode=0o700)
    result = {"schema_version": 1, "app_exit": None, "production_base": BASE,
              "harness_source": git("rev-parse", "HEAD"), "provider_turns": 0,
              "visual_acceptance": "not measured by readiness probe" if readiness_only else "pending manual inspection",
              "readiness_only": readiness_only, "readiness_passed": False,
              "themes": {}, "images": [], "state_failures": []}
    for theme in ("light", "dark"):
        theme_run = run / theme
        theme_run.mkdir(mode=0o700)
        harbor = theme_run / "harbor"
        marker = seed.seed_workspace(harbor, dt.date(2026, 11, 11), environment={})
        binding = launcher.prepare(harbor, ROOT / "menubar/.build/debug/CommandemMenuBar", cli)
        # NSArgumentDomain is process-local and available before SwiftUI mounts.
        # A manually written bundle-domain plist was not observed by this app.
        desk = next(project for project in marker["projects"] if project["name"] == "Harbor Desk")
        queued = {"agent": "codex", "run_id": "harbor-fixture-queued", "project": "Harbor Desk",
                  "task": "Synthetic fixture: plan reservation expiry checks", "mode": "plan", "phase": "queued",
                  "enqueued_at": dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z"),
                  "started_at": "0001-01-01T00:00:00Z", "ended_at": "0001-01-01T00:00:00Z",
                  "mission_ref": "Harbor Desk@" + desk["mission_ids"][1]}
        (harbor / "state/agents.json").write_text(json.dumps({"schema_version": 2, "agents": {}, "runs": [queued]}))
        (harbor / "CAPTURE_FIXTURE.json").write_text(json.dumps({"purpose": "Synthetic capture fixture; no provider or passed gate",
                                                                "queued_run": queued, "verified_outcomes": []}, indent=2))
        output = harbor / "captures"
        output.mkdir(mode=0o700)  # Never reuses an output directory.
        capture_env = launcher.environment(harbor, binding)
        capture_env.update(COMMANDEM_SEEDED_DEMO_CAPTURE="1", COMMANDEM_LIVE_SNAPSHOT=str(output),
                           COMMANDEM_SEEDED_DEMO_CAPTURE_THEME=theme)
        if readiness_only:
            capture_env["COMMANDEM_SEEDED_DEMO_CAPTURE_PROBE"] = "1"
        app = harbor / "application/Commandem Demo.app/Contents/MacOS/CommandemDemo"
        if launcher.digest(app, launcher.APP_MAX_BYTES) != binding["app_sha256"]:
            raise ValueError("prepared app fingerprint changed")
        protocol_error = None
        with (theme_run / "capture.log").open("xb") as log:
            # nice execs the app, so this PID remains the request's exact process.
            child = subprocess.Popen(["/usr/bin/nice", "-n", "15", str(app),
                                      "-commandem.appearanceMode", theme,
                                      "-commandem.toolbarStyle", "underline"], cwd=harbor, env=capture_env,
                                     stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
            awake = subprocess.Popen(["/usr/bin/caffeinate", "-d", "-i", "-w", str(child.pid)],
                                     stdout=log, stderr=subprocess.STDOUT)
            deadline, ordinal, last_request = time.monotonic() + 300, 1, None
            try:
                while child.poll() is None:
                    if time.monotonic() >= deadline:
                        raise TimeoutError("capture protocol exceeded 300 seconds")
                    request = request_image(output, child, last_request, ordinal, deadline, log, theme, readiness_only)
                    if request is not None:
                        last_request, ordinal = request, ordinal + 1
                    time.sleep(0.05)
                code = child.wait(timeout=1)
            except (ValueError, OSError, subprocess.SubprocessError, TimeoutError) as error:
                protocol_error = str(error)
                if child.poll() is None:
                    os.killpg(child.pid, signal.SIGTERM)
                    try:
                        child.wait(timeout=15)
                    except subprocess.TimeoutExpired:
                        os.killpg(child.pid, signal.SIGKILL)
                        child.wait(timeout=15)
                code = child.returncode if child.returncode else 1
            finally:
                if awake.poll() is None:
                    awake.terminate()
                try:
                    awake.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    awake.kill()
                    awake.wait(timeout=15)
        result["themes"][theme] = {"app_exit": code, "output": str(output), "requests": ordinal - 1}
        try:
            if protocol_error:
                raise ValueError(protocol_error)
            if readiness_only:
                summary = validate_readiness_summary(output, theme)
                if code or ordinal != 6:
                    raise ValueError("all five readiness requests and natural success required")
            else:
                summary = validate_summary(output, theme, allow_history_failure=True)
                failures = summary.get("state_failures", [])
                if failures:
                    if code == 0 or ordinal != 5:
                        raise ValueError("history failure must retain failed exit and four completed captures")
                    result["state_failures"].append({"theme": theme, **failures[0]})
                elif code or ordinal != 6:
                    raise ValueError("capture application did not complete all five images")
                for row in summary["images"]:
                    with (output / (row["name"] + ".png")).open("rb") as source, \
                            (aggregate / (row["name"] + ".png")).open("xb") as destination:
                        shutil.copyfileobj(source, destination)
            result["images"].extend(summary["images"])
            (theme_run / "RESULT.json").write_text(json.dumps(result["themes"][theme], indent=2) + "\n")
        except (ValueError, OSError, json.JSONDecodeError) as error:
            result["error"] = str(error)
            result["themes"][theme]["error"] = str(error)
            (run / "RESULT.json").write_text(json.dumps(result, indent=2) + "\n")
            if readiness_only:
                continue # Diagnose both isolated themes; neither is accepted early.
            raise
    result["images"].sort(key=lambda row: EXPECTED.index(row["name"]))
    with (aggregate / "CAPTURE_SUMMARY.json").open("x") as stream:
        json.dump({"schema_version": 1, "images": result["images"],
                   "readiness_only": readiness_only, "state_failures": result["state_failures"]}, stream, indent=2)
    if readiness_only:
        result["readiness_passed"] = all(row["app_exit"] == 0 and row["requests"] == 5
                                         for row in result["themes"].values()) and len(result["images"]) == 10
        result["app_exit"] = 0 if result["readiness_passed"] else 1
    else:
        result["app_exit"] = 1 if result["state_failures"] else 0
        if not result["state_failures"]:
            validate_summary(aggregate)
            result["content_crops"] = content_crops(run, aggregate)
    (run / "RESULT.json").write_text(json.dumps(result, indent=2) + "\n")
    if result["app_exit"]:
        raise ValueError("saved-history state failed; other accepted images remain retained: " + str(aggregate))
    if readiness_only:
        print("Ten states ready; no screenshot was taken:", run, flush=True)
    else:
        print("Ten complete composited images from fresh fixed-theme apps; visual review required:", aggregate, flush=True)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        print("Capture failed:", error, file=sys.stderr)
        raise SystemExit(1)
