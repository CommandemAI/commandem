#!/usr/bin/env python3
"""Generate the abstract demo-fleet icons (stdlib only; no photos, no downloads).

Writes one 128x128 PNG per fictional project plus the owner avatar into
scripts/fixtures/demo_fleet/. Deterministic: the same call yields the same bytes.
Run: python3 -I scripts/demo_fleet_art.py
"""
import math
from pathlib import Path
import struct
import zlib

OUT = Path(__file__).resolve().parent / "fixtures" / "demo_fleet"
SIZE = 128
# One coherent palette (Midnight-friendly): (top-left, bottom-right).
PAL = {
    "indigo": ((0x5B, 0x7C, 0xF5), (0x2B, 0x3A, 0x8F)),
    "teal": ((0x3F, 0xC9, 0xB0), (0x12, 0x6B, 0x71)),
    "violet": ((0xA7, 0x7B, 0xF0), (0x4B, 0x2D, 0x9B)),
    "amber": ((0xF5, 0xB9, 0x4A), (0xB5, 0x5A, 0x1F)),
    "rose": ((0xF0, 0x7A, 0xA6), (0x8F, 0x2A, 0x56)),
    "sky": ((0x6C, 0xC4, 0xF2), (0x1F, 0x5F, 0xA8)),
    "lime": ((0xA6, 0xD9, 0x5B), (0x3F, 0x7A, 0x2E)),
    "slate": ((0x8E, 0xA0, 0xC4), (0x35, 0x40, 0x63)),
}
# name -> (palette, shape)
ICONS = {
    "Harbor Desk": ("teal", "bars"), "Harbor API": ("indigo", "ring"),
    "Harbor Pocket": ("sky", "diamond"), "Harbor Guide": ("lime", "wave"),
    "Harbor Ops": ("slate", "triangle"), "Tideline Auth": ("violet", "ring"),
    "Mooring Sync": ("amber", "bars"), "Lighthouse Metrics": ("rose", "triangle"),
    "Kiosk Sketch": ("sky", "wave"), "Lantern Translate": ("amber", "diamond"),
    "profile": ("violet", "wave"),
}


def shape_alpha(shape, x, y):
    cx = cy = SIZE / 2
    dx, dy = x - cx, y - cy
    r = math.hypot(dx, dy)
    if shape == "ring":
        return 1.0 if 24 <= r <= 38 else 0.0
    if shape == "diamond":
        return 1.0 if abs(dx) + abs(dy) <= 36 else 0.0
    if shape == "triangle":
        return 1.0 if dy >= -30 and dy <= 30 and abs(dx) <= (30 - dy) * 0.62 + 0 and abs(dx) <= (dy + 30) * 0.62 + 0 or (-30 <= dy <= 30 and abs(dx) <= (30 - dy) * 0.6) else 0.0
    if shape == "bars":
        return 1.0 if (-36 <= dy <= 36) and any(abs(dx - o) <= 7 for o in (-24, 0, 24)) and (abs(dy) <= 36 - abs(dx) * 0.5) else 0.0
    if shape == "wave":
        return 1.0 if abs(dy - 14 * math.sin(dx / 11.0)) <= 7 and abs(dx) <= 40 else 0.0
    return 0.0


def render(palette, shape):
    c0, c1 = PAL[palette]
    rows = []
    for y in range(SIZE):
        row = bytearray([0])
        for x in range(SIZE):
            # Rounded square mask, 22px radius.
            qx = max(abs(x - SIZE / 2 + 0.5) - (SIZE / 2 - 22), 0)
            qy = max(abs(y - SIZE / 2 + 0.5) - (SIZE / 2 - 22), 0)
            inside = math.hypot(qx, qy) <= 22
            t = (x + y) / (2 * SIZE - 2)
            base = [c0[i] + (c1[i] - c0[i]) * t for i in range(3)]
            a = shape_alpha(shape, x, y) * 0.88
            px = [round(base[i] * (1 - a) + 255 * a) for i in range(3)]
            row += bytes(px + [255 if inside else 0])
        rows.append(bytes(row))
    raw = b"".join(rows)

    def chunk(tag, data):
        body = tag + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", SIZE, SIZE, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b""))


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    for name, (palette, shape) in ICONS.items():
        (OUT / (name.replace(" ", "-").lower() + ".png")).write_bytes(render(palette, shape))
    print(f"wrote {len(ICONS)} icons to {OUT}")


if __name__ == "__main__":
    main()
