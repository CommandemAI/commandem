"""polaris CLI entry point.

Initial scaffolding. Real subcommands (status, open, dispatch, ...) land as
the design firms up. For now this just proves the package installs and the
`polaris` shim resolves on $PATH.
"""

from __future__ import annotations

import argparse
import sys

from . import __version__


def main() -> int:
    parser = argparse.ArgumentParser(
        prog="polaris",
        description="Personal command center for coordinating coding work across projects.",
    )
    parser.add_argument("--version", action="version", version=f"polaris {__version__}")
    sub = parser.add_subparsers(dest="cmd")

    sub.add_parser("status", help="(stub) Summarize state of every known project")

    args = parser.parse_args()
    if args.cmd is None:
        parser.print_help()
        return 0
    if args.cmd == "status":
        print("polaris status: not implemented yet")
        return 0
    return 0


if __name__ == "__main__":
    sys.exit(main())
