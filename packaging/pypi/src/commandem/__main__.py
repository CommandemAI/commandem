"""Placeholder entry point: tell the user where the real Commandem lives.

Commandem is a single Go binary, not a Python package. This module exists so
the PyPI name is reserved and `pip install commandem` gives a helpful pointer
instead of a broken import. When this package graduates into a real installer,
replace main() with the binary-fetch-and-exec shim.
"""

import sys

_MSG = """\
Commandem is a Go binary, not a Python package.

Download the Mac app (Apple silicon) from https://commandem.ai or
https://github.com/CommandemAI/commandem/releases. The app embeds the
commandem CLI at Contents/Helpers/commandem inside the app bundle.

Docs: https://github.com/CommandemAI/commandem
"""


def main() -> int:
    sys.stderr.write(_MSG)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
