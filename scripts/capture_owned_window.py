#!/usr/bin/env python3
"""Terminal-owned exact-window Quartz capture. No display or fallback capture."""
import ctypes as C
import json
import math
import os
from pathlib import Path
import plistlib
import sys

class Point(C.Structure):
    _fields_ = [("x", C.c_double), ("y", C.c_double)]
class Size(C.Structure):
    _fields_ = [("width", C.c_double), ("height", C.c_double)]
class Rect(C.Structure):
    _fields_ = [("origin", Point), ("size", Size)]

def owned_window(rows, pid, window):
    matches = [r for r in rows if r.get("kCGWindowNumber") == window]
    if len(matches) != 1:
        raise ValueError("exact window missing or ambiguous")
    row = matches[0]
    bounds = row.get("kCGWindowBounds", {})
    if (row.get("kCGWindowOwnerPID") != pid or row.get("kCGWindowIsOnscreen") is not True
            or row.get("kCGWindowAlpha", 0) <= 0
            or any(type(bounds.get(k)) not in (int, float) for k in ("X", "Y", "Width", "Height"))
            or any(not math.isfinite(bounds[k]) for k in ("X", "Y", "Width", "Height"))
            or bounds["Width"] <= 0 or bounds["Height"] <= 0):
        raise ValueError("owned visible window with finite bounds required")
    return bounds

def capture(pid, window, destination):
    path = Path(destination)
    if not path.is_absolute() or path.exists() or path.is_symlink() or path.parent.resolve() != path.parent:
        raise ValueError("fresh physical owned capture path required")
    parent = path.parent.stat()
    if parent.st_uid != os.getuid() or parent.st_mode & 0o777 != 0o700:
        raise ValueError("private capture parent required")
    cg = C.CDLL("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
    cf = C.CDLL("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
    io = C.CDLL("/System/Library/Frameworks/ImageIO.framework/ImageIO")
    def fn(lib, name, result, *args):
        value = getattr(lib, name); value.restype = result; value.argtypes = list(args); return value
    release = fn(cf, "CFRelease", None, C.c_void_p)
    info = fn(cg, "CGWindowListCopyWindowInfo", C.c_void_p, C.c_uint32, C.c_uint32)
    prop = fn(cf, "CFPropertyListCreateData", C.c_void_p, C.c_void_p, C.c_void_p, C.c_int64, C.c_uint64, C.c_void_p)
    length = fn(cf, "CFDataGetLength", C.c_long, C.c_void_p)
    pointer = fn(cf, "CFDataGetBytePtr", C.c_void_p, C.c_void_p)
    def bounds():
        array = info(8, window) # Including this window only.
        if not array: raise ValueError("window list unavailable")
        data = prop(None, array, 100, 0, None)
        try:
            if not data or length(data) > 262144: raise ValueError("bounded window metadata required")
            return owned_window(plistlib.loads(C.string_at(pointer(data), length(data))), pid, window)
        finally:
            if data: release(data)
            release(array)
    before = bounds()
    image = fn(cg, "CGWindowListCreateImage", C.c_void_p, Rect, C.c_uint32, C.c_uint32, C.c_uint32)(
        Rect(Point(float("inf"), float("inf")), Size(0, 0)), 8, window, 1 | 16)
    if not image: raise ValueError("owned window compositor capture unavailable; no fallback")
    url = kind = target = None
    try:
        width = fn(cg, "CGImageGetWidth", C.c_size_t, C.c_void_p)(image)
        height = fn(cg, "CGImageGetHeight", C.c_size_t, C.c_void_p)(image)
        if width != round(before["Width"]) or height != round(before["Height"]) or bounds() != before:
            raise ValueError("bounds-only nominal capture dimensions or window changed")
        raw = os.fsencode(path)
        url = fn(cf, "CFURLCreateFromFileSystemRepresentation", C.c_void_p, C.c_void_p, C.c_char_p, C.c_long, C.c_bool)(None, raw, len(raw), False)
        kind = fn(cf, "CFStringCreateWithCString", C.c_void_p, C.c_void_p, C.c_char_p, C.c_uint32)(None, b"public.png", 0x08000100)
        target = fn(io, "CGImageDestinationCreateWithURL", C.c_void_p, C.c_void_p, C.c_void_p, C.c_size_t, C.c_void_p)(url, kind, 1, None)
        if not target: raise ValueError("PNG destination unavailable")
        fn(io, "CGImageDestinationAddImage", None, C.c_void_p, C.c_void_p, C.c_void_p)(target, image, None)
        if not fn(io, "CGImageDestinationFinalize", C.c_bool, C.c_void_p)(target): raise ValueError("PNG encoding failed")
        path.chmod(0o600)
        print(json.dumps({"source": "external-window-quartz-bounds-only", "width": width, "height": height, "window_bounds": before}))
    finally:
        for ref in (target, kind, url, image):
            if ref: release(ref)

if __name__ == "__main__":
    if len(sys.argv) != 4: raise SystemExit("pid, window id and owned destination required")
    capture(int(sys.argv[1]), int(sys.argv[2]), sys.argv[3])
