"""polaris CLI entry point.

Subcommands so far:

  polaris status [--json]   Cross-project status, currently sourced from
                            beacon (`beacon status --json`). Future sources
                            (git, gh, claude session state) will fold in
                            additively without changing the surface.

Sources are intentionally pluggable but not over-abstracted yet — the
status source registry lands when there is a second source to register.
"""

from __future__ import annotations

import argparse
import json
import shutil
import subprocess
import sys

from . import __version__


def main() -> int:
    parser = argparse.ArgumentParser(
        prog="polaris",
        description="Personal command center for coordinating coding work across projects.",
    )
    parser.add_argument(
        "--version", action="version", version=f"polaris {__version__}"
    )
    sub = parser.add_subparsers(dest="cmd")

    p_status = sub.add_parser(
        "status", help="Cross-project status (currently sourced from beacon)."
    )
    p_status.add_argument(
        "--json",
        action="store_true",
        help="Emit machine-readable JSON instead of a human summary.",
    )

    args = parser.parse_args()

    if args.cmd is None:
        parser.print_help()
        return 0
    if args.cmd == "status":
        return _cmd_status(json_out=args.json)
    return 0


def _cmd_status(json_out: bool = False) -> int:
    if shutil.which("beacon") is None:
        print(
            "polaris: `beacon` is not on PATH — status currently depends on it.\n"
            "Install with: pipx install --editable ~/Documents/Shared/beacon",
            file=sys.stderr,
        )
        return 1

    try:
        result = subprocess.run(
            ["beacon", "status", "--json"],
            capture_output=True,
            text=True,
            check=True,
            timeout=10,
        )
    except subprocess.CalledProcessError as exc:
        print(
            f"polaris: `beacon status --json` failed (exit {exc.returncode}).\n"
            f"stderr: {exc.stderr.strip()}",
            file=sys.stderr,
        )
        return exc.returncode
    except subprocess.TimeoutExpired:
        print("polaris: `beacon status --json` timed out after 10s.", file=sys.stderr)
        return 1

    try:
        rows = json.loads(result.stdout)
    except json.JSONDecodeError as exc:
        print(f"polaris: beacon emitted unparseable JSON: {exc}", file=sys.stderr)
        return 1

    if json_out:
        # Pass through as-is for now. When polaris adds non-beacon sources,
        # this becomes a merged view.
        print(json.dumps({"sources": {"beacon": rows}}, indent=2, default=str))
        return 0

    if not rows:
        print("No projects tracked by beacon yet.")
        return 0

    print(f"{'project':28s}  {'mode':14s}  state")
    print("-" * 78)
    for r in rows:
        mode = "periodic" if r["is_periodic"] else "long-running"
        state = _project_state_summary(r)
        print(f"{r['name']:28s}  {mode:14s}  {state}")
    return 0


def _project_state_summary(r: dict) -> str:
    """One-line state summary; mirrors beacon's status formatting but
    keeps polaris's vocabulary so future non-beacon sources read consistently."""
    if r["is_periodic"]:
        ok = r.get("check_ok")
        if ok is None:
            return "(no check yet)"
        if ok:
            return f"OK ({len(r.get('check_results', []))} checks)"
        fails = [c for c in r.get("check_results", []) if not c["ok"]]
        return f"FAILING ({len(fails)} of {len(r.get('check_results', []))} checks)"
    if r.get("error"):
        return f"ERROR: {r['error']}"
    if r.get("running_pid"):
        tag = f"running pid={r['running_pid']}"
        if r.get("progress_total") and r.get("progress_done") is not None:
            tag += f"  {r['progress_done']}/{r['progress_total']}"
        if r.get("running_elapsed"):
            tag += f"  elapsed={r['running_elapsed']}"
        return tag
    if r.get("last_completion"):
        return f"finished ({r['last_completion']})"
    return "idle"


if __name__ == "__main__":
    sys.exit(main())
