#!/usr/bin/env python3
"""Perceptual hashes for snapshot PNGs (Mission m-e0a9666c, no false greens).

The snapshot test only asserts a per-PNG size floor, so a view can change look
(or go subtly wrong) and stay green. This writes one perceptual hash per PNG
to a text manifest and prints the views whose hash differs from the last
recorded main run on this machine.

REPORT ONLY: it never fails a run. The baseline is rewritten only on main (or
with --record), so a branch run is compared against main, not against itself.

Hash = 64-bit average hash of an 8x8 luma grid, then the mean color quantized
to 8 levels per channel (so a pure recolor that keeps the layout still moves
it), then a 1024-bit average hash of a 32x32 luma grid. The finer grid gives a
Hamming DISTANCE per view: a small text change (an ellipsis clip) moves
dozens of bits, a one-pixel antialias shift moves a handful. A view is
"changed" when the distance exceeds DISTANCE_THRESHOLD or its color moved;
smaller differences print as drift with their distance. Older two-part
baseline entries (no fine grid) still compare exactly on the 8x8 hash.
Standard library only (own PNG reader, 8-bit, non-interlaced).

Usage: snapshot_hashes.py <snapshot-dir> [--manifest FILE] [--record]
"""
import argparse
import os
import struct
import subprocess
import sys
import zlib

GRID = 8
FINE = 32
# Bits of 1024 that may differ before a view counts as changed. Measured on the
# account-sheet red/green PNGs: a clipped caption moved 75 to 389 bits, a 1px
# shift 3 to 13.
DISTANCE_THRESHOLD = 20


def read_png(path):
    """Return (width, height, channels, rows) for an 8-bit non-interlaced PNG."""
    with open(path, "rb") as f:
        data = f.read()
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG")
    pos, idat, w = 8, [], None
    while pos < len(data):
        n, kind = struct.unpack(">I4s", data[pos:pos + 8])
        body = data[pos + 8:pos + 8 + n]
        pos += 12 + n
        if kind == b"IHDR":
            w, h, depth, ctype, _, _, interlace = struct.unpack(">IIBBBBB", body)
            if depth != 8 or interlace != 0 or ctype not in (0, 2, 4, 6):
                raise ValueError("unsupported PNG format")
            ch = {0: 1, 2: 3, 4: 2, 6: 4}[ctype]
        elif kind == b"IDAT":
            idat.append(body)
        elif kind == b"IEND":
            break
    raw = zlib.decompress(b"".join(idat))
    stride, rows, prev = w * ch, [], bytearray(w * ch)
    for y in range(h):
        base = y * (stride + 1)
        ft, line = raw[base], bytearray(raw[base + 1:base + 1 + stride])
        for i in range(stride):
            a = line[i - ch] if i >= ch else 0
            b = prev[i]
            c = prev[i - ch] if i >= ch else 0
            if ft == 1:
                line[i] = (line[i] + a) & 255
            elif ft == 2:
                line[i] = (line[i] + b) & 255
            elif ft == 3:
                line[i] = (line[i] + (a + b) // 2) & 255
            elif ft == 4:
                p = a + b - c
                pa, pb, pc = abs(p - a), abs(p - b), abs(p - c)
                pr = a if pa <= pb and pa <= pc else (b if pb <= pc else c)
                line[i] = (line[i] + pr) & 255
        rows.append(line)
        prev = line
    return w, h, ch, rows


def phash(path):
    w, h, ch, rows = read_png(path)
    sums = [[[0, 0, 0, 0] for _ in range(GRID)] for _ in range(GRID)]  # r, g, b, count
    fine = [[[0, 0] for _ in range(FINE)] for _ in range(FINE)]        # luma sum, count
    for y in range(h):
        gy = y * GRID // h
        fy = y * FINE // h
        row = rows[y]
        for x in range(w):
            o = x * ch
            if ch >= 3:
                r, g, b = row[o], row[o + 1], row[o + 2]
            else:
                r = g = b = row[o]
            cell = sums[gy][x * GRID // w]
            cell[0] += r
            cell[1] += g
            cell[2] += b
            cell[3] += 1
            fcell = fine[fy][x * FINE // w]
            fcell[0] += (299 * r + 587 * g + 114 * b) // 1000
            fcell[1] += 1
    lumas, tr, tg, tb, tn = [], 0, 0, 0, 0
    for gy in range(GRID):
        for gx in range(GRID):
            r, g, b, n = sums[gy][gx]
            n = max(n, 1)
            lumas.append((299 * r + 587 * g + 114 * b) // (1000 * n))
            tr, tg, tb, tn = tr + r, tg + g, tb + b, tn + n
    mean = sum(lumas) / len(lumas)
    bits = 0
    for v in lumas:
        bits = (bits << 1) | (1 if v >= mean else 0)
    tn = max(tn, 1)
    color = "%x%x%x" % (tr // tn // 32, tg // tn // 32, tb // tn // 32)
    flat = [c[0] // max(c[1], 1) for row_ in fine for c in row_]
    fmean = sum(flat) / len(flat)
    fbits = 0
    for v in flat:
        fbits = (fbits << 1) | (1 if v >= fmean else 0)
    return "%016x-%s-%0256x" % (bits, color, fbits)


def split_hash(value):
    """(coarse, color, fine_int or None) from a manifest value."""
    parts = value.split("-")
    if len(parts) == 2:
        return parts[0], parts[1], None
    if len(parts) == 3:
        try:
            return parts[0], parts[1], int(parts[2], 16)
        except ValueError:
            return None
    return None


def distance(old, new):
    """(bits, total) between two hashes, or None when they are not comparable.
    Uses the fine grid when both carry it, else the coarse 64 bits."""
    a, b = split_hash(old), split_hash(new)
    if a is None or b is None:
        return None
    if a[2] is not None and b[2] is not None:
        return bin(a[2] ^ b[2]).count("1"), FINE * FINE
    try:
        return bin(int(a[0], 16) ^ int(b[0], 16)).count("1"), GRID * GRID
    except ValueError:
        return None


def is_changed(old, new):
    if old == new:
        return False
    a, b = split_hash(old), split_hash(new)
    d = distance(old, new)
    if a is None or b is None or d is None or a[1] != b[1]:
        return True  # unreadable, or the average color moved
    bits, total = d
    return bits > (DISTANCE_THRESHOLD if total == FINE * FINE else 0)


def scan(directory):
    out = {}
    for name in sorted(os.listdir(directory)):
        if name.endswith(".png"):
            try:
                out[name[:-4]] = phash(os.path.join(directory, name))
            except (ValueError, zlib.error, struct.error, IndexError):
                out[name[:-4]] = "unreadable"
    return out


def read_manifest(path):
    out = {}
    try:
        with open(path) as f:
            for line in f:
                name, _, value = line.rstrip("\n").partition("\t")
                if name and value:
                    out[name] = value
    except FileNotFoundError:
        pass
    return out


def write_manifest(path, hashes):
    os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
    tmp = path + ".tmp"
    with open(tmp, "w") as f:
        for name in sorted(hashes):
            f.write("%s\t%s\n" % (name, hashes[name]))
    os.replace(tmp, path)


def changed_views(old, new):
    return sorted(n for n in new if n in old and is_changed(old[n], new[n]))


def drifted_views(old, new):
    """Views whose hash differs but not enough to count as changed."""
    return sorted(n for n in new if n in old and old[n] != new[n] and not is_changed(old[n], new[n]))


def describe(old, new):
    d = distance(old, new)
    return "" if d is None else " (distance %d/%d)" % d


def added_views(old, new):
    return sorted(n for n in new if n not in old)


def removed_views(old, new):
    return sorted(n for n in old if n not in new)


def default_manifest():
    base = os.environ.get("COMMANDEM_SUPPORT_DIR") or os.path.expanduser(
        "~/Library/Application Support/commandem")
    return os.path.join(base, "snapshot-hashes", "main.txt")


def on_main():
    try:
        branch = subprocess.run(["git", "rev-parse", "--abbrev-ref", "HEAD"],
                                capture_output=True, text=True, timeout=10).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        return False
    return branch == "main"


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("dir")
    ap.add_argument("--manifest", default=default_manifest())
    ap.add_argument("--record", action="store_true",
                    help="rewrite the baseline even when not on main")
    args = ap.parse_args(argv)
    new = scan(args.dir)
    old = read_manifest(args.manifest)
    if not old:
        print("snapshot hashes: no baseline yet at %s" % args.manifest)
    else:
        changed = changed_views(old, new)
        print("snapshot hashes: %d view(s) changed versus the last main run" % len(changed))
        for name in changed:
            print("  changed: %s%s" % (name, describe(old[name], new[name])))
        for name in drifted_views(old, new):
            print("  drift: %s%s" % (name, describe(old[name], new[name])))
        added, removed = added_views(old, new), removed_views(old, new)
        if added:
            print("  new views: %d" % len(added))
        if removed and len(removed) < len(old):
            print("  not rendered this run: %d (partial runs are normal)" % len(removed))
    if args.record or on_main() or not old:
        merged = dict(old)
        merged.update(new)
        write_manifest(args.manifest, merged)
        print("snapshot hashes: baseline updated (%d views)" % len(merged))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
