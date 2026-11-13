#!/usr/bin/env python3
"""Record pre-state, acquire assertions, then require actual awake native work.

The pre-state precedes caffeinate -u so asleep-to-awake delivery is visible.
After assertions are held, a bounded native observation must actually become
awake before any compiler/test runs. Persistent asleep and unknown fail closed.
No persistent power settings or application activation is changed.
"""
import ctypes
from dataclasses import dataclass
import json
import os
import sys
import time


@dataclass(frozen=True)
class DisplayState:
    state: str
    reason: str
    display: int = 0
    count: int = 0


def graphics_framework():
    if sys.platform != "darwin":
        raise OSError("CoreGraphics display state requires macOS")
    cg = ctypes.CDLL("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
    cg.CGGetActiveDisplayList.argtypes = [ctypes.c_uint32, ctypes.c_void_p, ctypes.POINTER(ctypes.c_uint32)]
    cg.CGGetActiveDisplayList.restype = ctypes.c_int32
    cg.CGMainDisplayID.argtypes = []
    cg.CGMainDisplayID.restype = ctypes.c_uint32
    for name in ["CGDisplayIsOnline", "CGDisplayIsActive", "CGDisplayIsAsleep"]:
        function = getattr(cg, name)
        function.argtypes = [ctypes.c_uint32]
        function.restype = ctypes.c_uint32
    return cg


def inspect_display(cg=None):
    try:
        cg = graphics_framework() if cg is None else cg
        count = ctypes.c_uint32()
        status = cg.CGGetActiveDisplayList(0, None, ctypes.byref(count))
        display = cg.CGMainDisplayID()
        if status != 0 or count.value == 0 or display == 0:
            return DisplayState("unknown", "no readable active main display", display, count.value)
        if not cg.CGDisplayIsOnline(display) or not cg.CGDisplayIsActive(display):
            return DisplayState("unknown", "main display is offline or inactive", display, count.value)
        asleep = cg.CGDisplayIsAsleep(display)
        if asleep not in (0, 1):
            return DisplayState("unknown", "invalid native sleep-state result", display, count.value)
        return DisplayState("asleep" if asleep else "awake", "CoreGraphics main display observation", display, count.value)
    except (OSError, AttributeError, ValueError) as error:
        return DisplayState("unknown", type(error).__name__)


def default_exec(executable, argv, search_path):
    (os.execvp if search_path else os.execv)(executable, argv)


def run(command, *, held=False, read_display=inspect_display, execute=default_exec,
        now=time.monotonic, sleep=time.sleep, awake_seconds=5):
    if not command:
        print("INSTRUMENT_INVALID: missing native command", file=sys.stderr)
        return 78
    if held:
        started = now()
        states = []
        while True:
            state = read_display()
            states.append(state.__dict__)
            if state.state == "awake":
                break
            left = awake_seconds - (now() - started)
            if left <= 0:
                print("native-display-awake-check: " + json.dumps({"observations": states, "awake": False}, sort_keys=True), flush=True)
                print("INSTRUMENT_INVALID: display " + state.state + "; native execution refused after bounded awake wait (" + state.reason + ")", file=sys.stderr)
                return 78
            sleep(min(0.1, left))
        print("native-display-awake-check: " + json.dumps({"observations": states, "awake": True}, sort_keys=True), flush=True)
        execute(command[0], command, True)
    else:
        pre_state = read_display()
        print("native-display-pre-state: " + json.dumps(pre_state.__dict__, sort_keys=True), flush=True)
        # -u may awaken the display. Record that cause and verify its actual
        # effect instead of declaring admission from assertions alone.
        execute("/usr/bin/caffeinate", ["/usr/bin/caffeinate", "-dimsu", sys.executable,
            os.path.realpath(__file__), "--assertions-held", "--", *command], False)
    return 0  # Only reached by the injected receiving control, never real exec.


def main(argv=None):
    args = list(sys.argv[1:] if argv is None else argv)
    held = args[:1] == ["--assertions-held"]
    if held:
        args.pop(0)
    if args[:1] != ["--"]:
        print("INSTRUMENT_INVALID: use with-awake-display.py -- COMMAND", file=sys.stderr)
        return 78
    return run(args[1:], held=held)


if __name__ == "__main__":
    raise SystemExit(main())
