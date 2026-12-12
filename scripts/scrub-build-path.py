#!/usr/bin/env python3
"""Replace the build checkout's absolute path inside a built binary.

SwiftPM's generated resource-bundle accessor (and #file strings) embed the
absolute path of the machine that built the app, such as /Users/<name>/...
That is a private home path in a shipped artifact. The accessor's path is only
a fallback: build.sh copies every .bundle into Contents/Resources, which the
accessor tries first. The replacement keeps the byte length (padding with
slashes, which a path ignores), so nothing in the Mach-O moves. Run before
codesigning.

Usage: scrub-build-path.py <binary> <checkout-root> [...more roots]
"""
import sys

NEUTRAL = b"/commandem-build"


def main() -> int:
    if len(sys.argv) < 3:
        print(__doc__, file=sys.stderr)
        return 2
    path, roots = sys.argv[1], sys.argv[2:]
    data = open(path, "rb").read()
    total = 0
    for root in sorted({r.rstrip("/").encode() for r in roots}, key=len, reverse=True):
        if len(root) < len(NEUTRAL):
            print(f"scrub-build-path: root shorter than the neutral prefix, skipped: {root!r}", file=sys.stderr)
            continue
        repl = NEUTRAL + b"/" * (len(root) - len(NEUTRAL))
        n = data.count(root)
        data = data.replace(root, repl)
        total += n
    open(path, "wb").write(data)
    print(f"scrub-build-path: replaced {total} occurrence(s) of the build path in {path}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
