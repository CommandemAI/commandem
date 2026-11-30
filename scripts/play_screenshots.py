#!/usr/bin/env python3
"""Repeatable Google Play screenshot capture (make play-screenshots).

Builds the Android debug app from the current tree, boots a HEADLESS emulator
per set (no window, no audio; one at a time), drives the built-in "Try demo"
mode to Chat, Status, Approvals and Roadmap in dark then light, and hands the
raw frames to `commandem store screenshots --apply`, which strips alpha,
checks Play's per-set rules and writes manifest.json.

Screens are found by visible text and content descriptions through
uiautomator, never by raw coordinates (the app does not expose test tags as
resource ids). Nothing is uploaded; see `commandem store play-upload`.

Rules: https://support.google.com/googleplay/android-developer/answer/9866151
"""
import argparse
import datetime
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SDK = os.environ.get("ANDROID_SDK_ROOT", "/opt/homebrew/share/android-commandlinetools")
PACKAGE = "ai.commandem"
ACTIVITY = PACKAGE + "/app.commandem.android.MainActivity"
IMAGE = "system-images;android-35;google_apis;arm64-v8a"
SCREENS = ["chat", "status", "approvals", "roadmap"]
THEMES = ["dark", "light"]
LOAD_LIMIT = 40.0

# set -> (avd, width, height, density). Exact-ratio resolutions per Play's rules.
SETS = {
    "phone": ("cmdshot-phone", 1080, 1920, 420),
    "tablet-7": ("cmdshot-t7", 1080, 1920, 320),
    "tablet-10": ("cmdshot-t10", 2560, 1440, 280),
    "foldable-unfolded-1x1": ("cmdshot-sq", 2208, 2208, 420),
    "foldable-unfolded-4x3": ("cmdshot-f43", 2208, 1656, 420),
    "foldable-folded-10x16": ("cmdshot-f1016", 1080, 1728, 420),
}
AVD_HOME = os.path.expanduser("~/.android/avd")


def default_out():
    base = os.path.expanduser("~/Library/Application Support/commandem/store-assets/play")
    return os.path.join(base, datetime.date.today().isoformat())


def avd_config_wants(set_name):
    avd, w, h, dpi = SETS[set_name]
    return {"hw.lcd.width": str(w), "hw.lcd.height": str(h), "hw.lcd.density": str(dpi),
            "hw.ramSize": "2G", "PlayStore.enabled": "no"}


def plan(args):
    """Every step as text, without touching an emulator."""
    steps = []
    if not args.skip_build:
        steps.append("build: (cd android && ./gradlew assembleDebug --no-daemon --max-workers=2)")
    for s in args.sets:
        avd, w, h, dpi = SETS[s]
        steps.append("set %s: AVD %s %dx%d density %d (create or fix %s/%s.avd/config.ini)" % (s, avd, w, h, dpi, AVD_HOME, avd))
        steps.append("  boot headless on emulator-%d: -no-window -no-audio -no-boot-anim -no-snapshot -wipe-data (load must be under %d)" % (args.port, LOAD_LIMIT))
        steps.append("  install %s, pin 9:41 / full battery / wifi demo status bar" % rel_apk())
        n = 0
        for theme in args.themes:
            steps.append("  theme %s: cmd uimode night %s, force-stop, launch, tap 'Try demo'" % (theme, "yes" if theme == "dark" else "no"))
            for sc in args.screens:
                n += 1
                steps.append("    %02d-%s-%s.png via %s" % (n, sc, theme, NAV_HELP[sc]))
        steps.append("  kill only the emulator pid started for this set")
    steps.append("finalize: commandem store screenshots %s --apply --app-version <build.gradle.kts> --git-commit <HEAD>" % args.out)
    return steps


NAV_HELP = {
    "chat": "Status > first project row > 'Chat' button > first session row",
    "status": "bottom bar or rail item 'Status'",
    "approvals": "bottom bar or rail item 'Approvals'",
    "roadmap": "bottom bar or rail item 'Roadmap'",
}


def rel_apk():
    return "android/app/build/outputs/apk/debug/app-debug.apk"


# ---- uiautomator helpers -------------------------------------------------

def parse_bounds(b):
    m = re.match(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]", b or "")
    return tuple(int(x) for x in m.groups()) if m else None


def parse_nodes(xml_text):
    """Flatten a uiautomator dump into dicts (text, desc, bounds, clickable)."""
    out = []
    for n in ET.fromstring(xml_text).iter("node"):
        b = parse_bounds(n.get("bounds"))
        if b:
            out.append({"text": n.get("text", ""), "desc": n.get("content-desc", ""),
                        "bounds": b, "clickable": n.get("clickable") == "true",
                        "cls": n.get("class", "")})
    return out


def center(bounds):
    l, t, r, b = bounds
    return (l + r) // 2, (t + b) // 2


def find_node(nodes, text=None, desc=None, clickable=None):
    """First node whose text or content description matches (full match, case-insensitive)."""
    for n in nodes:
        if text is not None and re.fullmatch(text, n["text"], re.I) is None:
            continue
        if desc is not None and re.fullmatch(desc, n["desc"], re.I) is None:
            continue
        if clickable is not None and n["clickable"] != clickable:
            continue
        return n
    return None


def first_list_row(nodes, screen_h):
    """First clickable node below the top app bar (about 12% of the screen)."""
    rows = [n for n in nodes if n["clickable"] and n["bounds"][1] > screen_h * 0.12
            and n["bounds"][3] < screen_h * 0.92 and (n["bounds"][2] - n["bounds"][0]) > 200]
    rows.sort(key=lambda n: (n["bounds"][1], n["bounds"][0]))
    return rows[0] if rows else None


# ---- device ---------------------------------------------------------------

class Device:
    def __init__(self, serial, size):
        self.serial, self.size = serial, size

    def adb(self, *a, check=True, capture=True, binary=False, timeout=120):
        r = subprocess.run([os.path.join(SDK, "platform-tools/adb"), "-s", self.serial, *a],
                           capture_output=capture, timeout=timeout)
        if check and r.returncode != 0:
            raise RuntimeError("adb %s failed: %s" % (" ".join(a), r.stderr.decode(errors="replace")[:300]))
        return r.stdout if binary else r.stdout.decode(errors="replace")

    def nodes(self):
        """Current screen as nodes; [] while uiautomator cannot dump yet (app still starting)."""
        out = self.adb("exec-out", "uiautomator", "dump", "/dev/stdout", check=False)
        end = out.find("</hierarchy>")
        if end < 0:
            return []
        try:
            return parse_nodes(out[out.find("<?xml"):end + len("</hierarchy>")])
        except ET.ParseError:
            return []

    def wait_node(self, timeout=25, **sel):
        end = time.time() + timeout
        while time.time() < end:
            try:
                n = find_node(self.nodes(), **sel)
            except ET.ParseError:
                n = None
            if n:
                return n
            time.sleep(1)
        raise RuntimeError("timed out waiting for %r" % (sel,))

    def tap(self, node):
        x, y = center(node["bounds"])
        self.adb("shell", "input", "tap", str(x), str(y))
        time.sleep(1.2)

    def tap_label(self, label, timeout=25):
        """Tap a control by visible text or content description."""
        end = time.time() + timeout
        pat = re.escape(label)
        while time.time() < end:
            ns = self.nodes()
            n = find_node(ns, text=pat, clickable=True) or find_node(ns, desc=pat, clickable=True) \
                or find_node(ns, text=pat) or find_node(ns, desc=pat)
            if n:
                self.tap(n)
                return
            time.sleep(1)
        raise RuntimeError("no control labelled %r" % label)

    def screencap(self, dest):
        data = self.adb("exec-out", "screencap", "-p", binary=True)
        if data[:4] != b"\x89PNG":
            raise RuntimeError("screencap did not return a PNG")
        with open(dest, "wb") as f:
            f.write(data)


def load1():
    try:
        return float(subprocess.check_output(["/usr/sbin/sysctl", "-n", "vm.loadavg"]).decode().split()[1])
    except Exception:
        return 0.0


def ensure_avd(set_name):
    avd = SETS[set_name][0]
    cfg = os.path.join(AVD_HOME, avd + ".avd", "config.ini")
    if not os.path.exists(cfg):
        subprocess.run([os.path.join(SDK, "cmdline-tools/latest/bin/avdmanager"), "create", "avd", "-n", avd,
                        "-k", IMAGE, "-d", "pixel_6", "--force"], input=b"no\n", check=True)
    lines = open(cfg).read().splitlines()
    wants, seen = avd_config_wants(set_name), set()
    for i, ln in enumerate(lines):
        k = ln.split("=", 1)[0]
        if k in wants:
            lines[i] = "%s=%s" % (k, wants[k])
            seen.add(k)
    lines += ["%s=%s" % (k, v) for k, v in wants.items() if k not in seen]
    open(cfg, "w").write("\n".join(lines) + "\n")


def boot(set_name, port, scratch):
    if load1() >= LOAD_LIMIT:
        raise RuntimeError("load average %.1f is not under %d; try again when the machine is quieter" % (load1(), LOAD_LIMIT))
    ensure_avd(set_name)
    log = open(os.path.join(scratch, "emulator-%s.log" % set_name), "w")
    proc = subprocess.Popen([os.path.join(SDK, "emulator/emulator"), "-avd", SETS[set_name][0], "-no-window",
                             "-no-audio", "-no-boot-anim", "-no-snapshot", "-wipe-data", "-gpu", "swiftshader_indirect",
                             "-port", str(port), "-no-metrics"], stdout=log, stderr=log)
    dev = Device("emulator-%d" % port, SETS[set_name][1:3])
    end = time.time() + 300
    while time.time() < end:
        if proc.poll() is not None:
            raise RuntimeError("emulator exited early; see %s" % log.name)
        r = subprocess.run([os.path.join(SDK, "platform-tools/adb"), "-s", dev.serial, "shell", "getprop", "sys.boot_completed"],
                           capture_output=True)
        if r.stdout.strip() == b"1":
            return proc, dev
        time.sleep(3)
    proc.terminate()
    raise RuntimeError("emulator did not finish booting in 300 s")


def pin_status_bar(dev):
    dev.adb("shell", "settings", "put", "global", "sysui_demo_allowed", "1")
    for extra in (["-e", "command", "enter"], ["-e", "command", "clock", "-e", "hhmm", "0941"],
                  ["-e", "command", "battery", "-e", "level", "100", "-e", "plugged", "false"],
                  ["-e", "command", "network", "-e", "wifi", "show", "-e", "level", "4"],
                  ["-e", "command", "notifications", "-e", "visible", "false"]):
        dev.adb("shell", "am", "broadcast", "-a", "com.android.systemui.demo", *extra, check=False)


def project_rows(nodes, screen_w, screen_h):
    """Status rows carry a content description ("name. summary...") on a node as wide as the list."""
    rows = [n for n in nodes if n["desc"] and (n["bounds"][2] - n["bounds"][0]) > screen_w * 0.5
            and n["bounds"][1] > screen_h * 0.12 and n["bounds"][3] < screen_h * 0.92]
    rows.sort(key=lambda n: (n["bounds"][1], n["bounds"][0]))
    return rows


def to_top_level(dev):
    """Press Back until the navigation bar or rail is showing (Chat and project screens hide it)."""
    for _ in range(5):
        ns = dev.nodes()
        if find_node(ns, text="Inbox") and find_node(ns, text="Roadmap"):
            return
        dev.adb("shell", "input", "keyevent", "4")
        time.sleep(1.5)
    raise RuntimeError("could not get back to the top-level navigation")


def go_screen(dev, screen):
    to_top_level(dev)
    if screen == "chat":
        dev.tap_label("Status")
        end = time.time() + 25
        rows = []
        while not rows and time.time() < end:
            rows = project_rows(dev.nodes(), dev.size[0], dev.size[1])
            time.sleep(1)
        if not rows:
            raise RuntimeError("no project rows on Status in demo mode")
        dev.tap(rows[0])
        dev.tap_label("Chat")
        end = time.time() + 25
        row = None
        while row is None and time.time() < end:
            row = first_list_row(dev.nodes(), dev.size[1])
            time.sleep(1)
        if not row:
            raise RuntimeError("no chat session row found in demo mode")
        dev.tap(row)
        time.sleep(2)
    else:
        dev.tap_label(screen.capitalize())
        time.sleep(2)


def capture_set(set_name, args, scratch):
    proc, dev = boot(set_name, args.port, scratch)
    try:
        dev.adb("install", "-r", os.path.join(REPO, rel_apk()))
        pin_status_bar(dev)
        outdir = os.path.join(args.out, set_name)
        os.makedirs(outdir, exist_ok=True)
        i = 0
        for theme in args.themes:
            dev.adb("shell", "cmd", "uimode", "night", "yes" if theme == "dark" else "no")
            dev.adb("shell", "am", "force-stop", PACKAGE)
            dev.adb("shell", "am", "start", "-n", ACTIVITY)
            time.sleep(2)
            pin_status_bar(dev)  # a night-mode switch restarts System UI and drops demo mode
            try:
                dev.tap_label("Try demo", timeout=8)
            except RuntimeError:
                pass  # demo mode is already active after a relaunch
            time.sleep(2)
            for sc in args.screens:
                i += 1
                go_screen(dev, sc)
                dev.screencap(os.path.join(outdir, "%02d-%s-%s.png" % (i, sc, theme)))
                print("captured %s/%02d-%s-%s.png" % (set_name, i, sc, theme), flush=True)
    finally:
        proc.terminate()  # only the pid started here
        try:
            proc.wait(timeout=30)
        except subprocess.TimeoutExpired:
            proc.kill()


def app_version():
    m = re.search(r'versionName\s*=\s*"([^"]+)"', open(os.path.join(REPO, "android/app/build.gradle.kts")).read())
    return m.group(1) if m else "unknown"


def git_head():
    return subprocess.check_output(["git", "-C", REPO, "rev-parse", "HEAD"]).decode().strip()


def build():
    env = dict(os.environ, ANDROID_SDK_ROOT=SDK, ANDROID_HOME=SDK)
    if "JAVA_HOME" not in env:
        p = subprocess.run(["brew", "--prefix", "openjdk@21"], capture_output=True, text=True).stdout.strip()
        env["JAVA_HOME"] = p + "/libexec/openjdk.jdk/Contents/Home"
    subprocess.run(["nice", "-n", "10", "./gradlew", "assembleDebug", "--no-daemon", "--max-workers=2",
                    "-Pkotlin.compiler.execution.strategy=in-process"], cwd=os.path.join(REPO, "android"), env=env, check=True)


def parse_args(argv):
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    p.add_argument("--out", default=default_out(), help="output dir (default: dated folder under the support store-assets/play)")
    p.add_argument("--sets", default="phone,tablet-7,tablet-10,foldable-unfolded-1x1,foldable-unfolded-4x3,foldable-folded-10x16",
                   help="comma list of sets (default: all)")
    p.add_argument("--themes", default="dark,light")
    p.add_argument("--screens", default=",".join(SCREENS))
    p.add_argument("--port", type=int, default=5590, help="emulator console port (even number)")
    p.add_argument("--skip-build", action="store_true", help="reuse the existing debug APK")
    p.add_argument("--dry-run", action="store_true", help="print the plan; start nothing")
    p.add_argument("--commandem", default=os.environ.get("COMMANDEM_BIN", "commandem"))
    a = p.parse_args(argv)
    a.sets, a.themes, a.screens = a.sets.split(","), a.themes.split(","), a.screens.split(",")
    for s in a.sets:
        if s not in SETS:
            p.error("unknown set %s (known: %s)" % (s, ", ".join(SETS)))
    for t in a.themes:
        if t not in THEMES:
            p.error("unknown theme " + t)
    for s in a.screens:
        if s not in SCREENS:
            p.error("unknown screen " + s)
    return a


def main(argv=None):
    args = parse_args(argv if argv is not None else sys.argv[1:])
    args.out = os.path.abspath(os.path.expanduser(args.out))
    if args.dry_run:
        print("play-screenshots plan (nothing started), output %s" % args.out)
        print("\n".join(plan(args)))
        return 0
    if not args.skip_build:
        build()
    if not os.path.exists(os.path.join(REPO, rel_apk())):
        print("no debug APK; run without --skip-build", file=sys.stderr)
        return 1
    scratch = tempfile.mkdtemp(prefix="play-shots.")
    try:
        for s in args.sets:
            capture_set(s, args, scratch)
    finally:
        shutil.rmtree(scratch, ignore_errors=True)
    r = subprocess.run([args.commandem, "store", "screenshots", args.out, "--apply",
                        "--app-version", app_version(), "--git-commit", git_head()])
    print("output: " + args.out)
    return r.returncode


if __name__ == "__main__":
    sys.exit(main())
