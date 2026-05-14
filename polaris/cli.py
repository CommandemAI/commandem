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

    grouped = {"attention": [], "active": [], "quiet": []}
    for r in rows:
        grouped[_attention_bucket(r)].append(r)

    print(f"Needs attention ({len(grouped['attention'])}):")
    if grouped["attention"]:
        for r in grouped["attention"]:
            state = _project_state_summary(r)
            action = _suggested_action(r)
            print(f"  {r['name']:28s}  {state}")
            print(f"  {'':28s}  → {action}")
    else:
        print("  (none)")

    print()
    print(f"Active ({len(grouped['active'])}):")
    if grouped["active"]:
        for r in grouped["active"]:
            state = _project_state_summary(r)
            print(f"  {r['name']:28s}  {state}")
    else:
        print("  (none)")

    if grouped["quiet"]:
        names = ", ".join(r["name"] for r in grouped["quiet"])
        print()
        print(f"Quiet ({len(grouped['quiet'])}): {names}")
    return 0


def _attention_bucket(r: dict) -> str:
    """Categorize a project state into 'attention' / 'active' / 'quiet'.

    attention: needs human action (failing checks, finished waiting for review,
               error state).
    active:    currently in motion, no action needed yet (running long-running
               job).
    quiet:     steady state, nothing to do (passing periodic checks, idle
               long-running with no completion).
    """
    if r.get("error"):
        return "attention"
    if r["is_periodic"]:
        ok = r.get("check_ok")
        if ok is False:
            return "attention"
        return "quiet"
    # long-running
    if r.get("running_pid"):
        return "active"
    if r.get("last_completion"):
        return "attention"
    return "quiet"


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
        fail_names = ", ".join(c["name"] for c in fails)
        return f"FAILING {len(fails)}/{len(r.get('check_results', []))}: {fail_names}"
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
        return f"finished: {r['last_completion']}"
    return "idle"


def _suggested_action(r: dict) -> str:
    """Concrete next step to take. Kept opinionated and short — the goal is
    'what's my next move?', not 'every option'."""
    if r.get("error"):
        return f"debug the error in {r['name']}"
    if r["is_periodic"] and r.get("check_ok") is False:
        fails = [c for c in r.get("check_results", []) if not c["ok"]]
        return f"investigate {len(fails)} failing check(s) in {r['working_dir']}"
    if r.get("last_completion") and not r.get("running_pid"):
        return f"review results, then queue next run (working dir: {r['working_dir']})"
    return "no action suggested"


if __name__ == "__main__":
    sys.exit(main())
