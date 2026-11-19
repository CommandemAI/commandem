"""Pure-stdlib PNG mean-luminance reader.

No PIL/Pillow dependency: this project's site-verification tooling is
stdlib-only (scripts/site_screenshots.py, scripts/verify-site.py, ...), and
`make site-verify` must keep working on a machine with nothing but python3
installed. Decodes the common 8-bit, non-interlaced PNG shapes macOS's
NSBitmapImageRep PNG representation (the screenshot harness's own output,
see menubar/Sources/CommandemMenuBar/Snapshot.swift's `shot()` helper)
actually produces -- grayscale, truecolor, indexed, grayscale+alpha,
truecolor+alpha -- and raises clearly (never silently mis-measures) outside
that support window.

Luminance uses the ITU-R BT.601 luma weights (0.299/0.587/0.114), the same
transform Pillow's `Image.convert("L")` documents, so a mean computed here
is directly comparable to one computed with Pillow.
"""
from pathlib import Path
import struct
import zlib

SIGNATURE = b"\x89PNG\r\n\x1a\n"


def _paeth(a, b, c):
    p = a + b - c
    pa, pb, pc = abs(p - a), abs(p - b), abs(p - c)
    if pa <= pb and pa <= pc:
        return a
    if pb <= pc:
        return b
    return c


def _read_chunks(data):
    if data[:8] != SIGNATURE:
        raise ValueError("not a PNG file (bad signature)")
    pos = 8
    chunks = []
    while pos < len(data):
        (length,) = struct.unpack(">I", data[pos:pos + 4])
        ctype = data[pos + 4:pos + 8]
        cdata = data[pos + 8:pos + 8 + length]
        (crc,) = struct.unpack(">I", data[pos + 8 + length:pos + 12 + length])
        expected = zlib.crc32(ctype + cdata) & 0xFFFFFFFF
        if crc != expected:
            raise ValueError(f"corrupt PNG chunk {ctype!r}: CRC mismatch")
        chunks.append((ctype, cdata))
        pos += 12 + length
        if ctype == b"IEND":
            break
    return chunks


_CHANNELS = {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}


def _decode(path):
    """Shared PNG parse/validate step: returns the raw unfiltered-input
    materials every per-pixel reader below needs (width, height, color_type,
    channels, palette, decompressed scanline bytes, row stride in bytes
    including the filter-type byte, and the pixel stride in bytes)."""
    data = Path(path).read_bytes()
    chunks = _read_chunks(data)
    ihdr = next(cdata for ctype, cdata in chunks if ctype == b"IHDR")
    width, height, bit_depth, color_type, compression, filter_method, interlace = \
        struct.unpack(">IIBBBBB", ihdr)
    if compression != 0 or filter_method != 0:
        raise ValueError("unsupported PNG compression/filter method")
    if interlace != 0:
        raise ValueError("interlaced PNG not supported")
    if bit_depth != 8:
        raise ValueError(f"unsupported PNG bit depth {bit_depth} (only 8 is handled)")
    if color_type not in _CHANNELS:
        raise ValueError(f"unsupported PNG color type {color_type}")
    channels = _CHANNELS[color_type]

    palette = None
    if color_type == 3:
        plte = next((cdata for ctype, cdata in chunks if ctype == b"PLTE"), None)
        if plte is None:
            raise ValueError("indexed PNG missing PLTE chunk")
        palette = [plte[i:i + 3] for i in range(0, len(plte), 3)]

    idat = b"".join(cdata for ctype, cdata in chunks if ctype == b"IDAT")
    raw = zlib.decompress(idat)

    stride = width * channels
    row_bytes = stride + 1  # + filter-type byte
    if len(raw) < row_bytes * height:
        raise ValueError("truncated PNG pixel data")
    return width, height, color_type, channels, palette, raw, row_bytes, stride


def _unfilter_rows(raw, height, row_bytes, stride, channels):
    """Yield each scanline's reconstructed (post-filter) bytes, in order.
    PNG filters are stateful (Up/Average/Paeth reference the previous
    row), so every row must be unfiltered in sequence even when a caller
    only wants the last few -- there is no way to seek directly to the end.
    """
    prev = bytearray(stride)
    pos = 0
    for _ in range(height):
        ftype = raw[pos]
        row = bytearray(raw[pos + 1:pos + 1 + stride])
        pos += row_bytes
        for i in range(stride):
            a = row[i - channels] if i >= channels else 0
            b = prev[i]
            c = prev[i - channels] if i >= channels else 0
            x = row[i]
            if ftype == 0:
                recon = x
            elif ftype == 1:
                recon = (x + a) & 0xFF
            elif ftype == 2:
                recon = (x + b) & 0xFF
            elif ftype == 3:
                recon = (x + (a + b) // 2) & 0xFF
            elif ftype == 4:
                recon = (x + _paeth(a, b, c)) & 0xFF
            else:
                raise ValueError(f"unsupported PNG filter type {ftype}")
            row[i] = recon
        prev = row
        yield row


def _row_rgb(row, width, color_type, channels, palette):
    """Convert one reconstructed scanline into a list of (r, g, b) tuples,
    ignoring alpha (not composited) -- matching mean_luminance's existing
    convention, fine for an opaque, fully-painted window capture."""
    out = []
    for px in range(width):
        base = px * channels
        if color_type == 0 or color_type == 4:  # grayscale(+alpha)
            v = row[base]
            out.append((v, v, v))
        elif color_type == 3:  # indexed
            r, g, b = palette[row[base]]
            out.append((r, g, b))
        else:  # 2: truecolor, 6: truecolor+alpha
            out.append((row[base], row[base + 1], row[base + 2]))
    return out


def mean_luminance(path):
    """Return the mean BT.601 luminance (0-255) over every pixel in `path`.

    Alpha is ignored (not composited), matching Pillow's convert("L")
    behavior on an RGBA source -- fine here since every screenshot this
    gates is an opaque, fully-painted window capture.
    """
    width, height, color_type, channels, palette, raw, row_bytes, stride = _decode(path)
    total = 0
    count = 0
    for row in _unfilter_rows(raw, height, row_bytes, stride, channels):
        for r, g, b in _row_rgb(row, width, color_type, channels, palette):
            total += r * 299 / 1000 + g * 587 / 1000 + b * 114 / 1000
            count += 1
    return total / count


def edge_clip_fraction(path, rows=1, threshold=18, background_row=1):
    """Fraction (0..1) of pixels in the bottom `rows` scanline(s) that differ
    from the capture's own background color by more than `threshold` (summed
    absolute per-channel difference).

    Exists to catch a frame cut mid-content (Mission m-914cd4b5, 2026-10-21:
    gallery/shots/01-command-center-current.png's capture frame ended partway
    through a "Fleet" header row, showing the label whole but its
    "Workspace..." button sliced off at the pixel boundary). A genuine
    end-of-content crop lands in ordinary page background (near-0 here); a
    cut through a live row leaves real row content -- a button fill, label
    glyphs -- right at the very edge. Grounded in a real measurement: the
    clipped image's last row measured 15.3% non-background versus 0.0-0.2%
    across every other then-published screenshot (scripts/test_site_screenshots.py's
    ScreenshotAppearanceTests pins the gap). The reference background color
    is sampled from (1, 1) rather than the (0, 0) corner, matching the same
    corner-anti-aliasing avoidance used to derive that measurement.

    `background_row` picks the sampled row. A full-window capture ends on the
    window's own bottom edge and its last scanline spans the sidebar and the
    body, so no single background pixel describes it, and it carries the
    window's own 1px edge line. Pass -2 there: the scanline above the edge line
    is measured, each pixel against the pixel above it.
    """
    width, height, color_type, channels, palette, raw, row_bytes, stride = _decode(path)
    if height < 2 or width < 2:
        raise ValueError("image too small to sample a background corner")
    if rows < 1 or rows > height:
        raise ValueError("rows must be between 1 and the image height")
    bg = None
    above = None
    tail = []
    for index, row in enumerate(_unfilter_rows(raw, height, row_bytes, stride, channels)):
        pixels = _row_rgb(row, width, color_type, channels, palette)
        if background_row < 0 and index == height - 3:
            above = pixels
        if background_row >= 0 and index == background_row:
            bg = pixels[1]
        tail.append(pixels)
        if len(tail) > rows:
            tail.pop(0)
        if background_row < 0 and index == height - 2:
            break
    if background_row >= 0 and bg is None:
        raise ValueError("image too small to sample a background corner")
    total = 0
    off_background = 0
    for pixels in tail:
        for i, (r, g, b) in enumerate(pixels):
            ref = bg if background_row >= 0 else above[i]
            total += 1
            if abs(r - ref[0]) + abs(g - ref[1]) + abs(b - ref[2]) > threshold:
                off_background += 1
    return off_background / total if total else 0.0
