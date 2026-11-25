#!/usr/bin/env python3
"""Interactive keyboard-driven labeller for Matrix session-relationship
judgments (Mission 592: train and validate Matrix retrieval before the
reserved-project transfer test).

Why this exists: `commandem sessions` already has the full labelling CLI
(`--label-queue`, `--label`, `--label-batch`) -- this script adds nothing new
to the product. It just makes answering ~110 "are these two sessions
related?" questions fast: one key per judgment, candidates shown with their
titles/projects/providers/reasons, submitted in small batches so nothing is
lost on an ordinary quit, and progress shown against the exact gate the
corpus must clear (docs/mission-592-corpus-sample.md). It does not train
anything. WARNING: the live CLI refreshes the session graph for queue and
save operations; this can read transcripts across projects and invoke embedding
work. Filtering reserved-project candidates afterward is not proof its source was unseen.
This is not the offline validation sample and is not suitable for a reserved-project-unseen
study until the backend has a qualified no-scan path. Only explicit judgments
are written to the same matrix_feedback.jsonl the CLI writes.

Labels are YOUR judgment alone. The script never infers, guesses, or
defaults a label; every row needs an explicit keypress.

Usage:
    python3 scripts/matrix-label.py            # cross-provider first, then general
    python3 scripts/matrix-label.py --general  # skip the cross-provider pass
    python3 scripts/matrix-label.py --offline-pack /private/pack/review-pack.json --output-root /private/review

Offline mode consumes only a prepared frozen sample (at most3 cached pairs).
It writes private study artifacts, not product feedback. Prepare it with
scripts/studies/matrix_review_pack.py. It never calls commandem or a provider;
historical cache construction and human authorship remain unverified.

Keys while a pair is shown:
    r  related        u  unrelated        s  skip (ask again later)
    ?  show more context (full titles)    q  quit (saves what you've labelled)
"""
from __future__ import annotations

import json
import argparse
from pathlib import Path
import subprocess
import sys
import termios
import tty

COMMANDEM = "commandem"
BATCH_SIZE = 10  # submit often; a crash or Ctrl-C loses at most this many


def run_json(args: list[str]) -> dict:
    out = subprocess.run([COMMANDEM, *args, "--json"], capture_output=True, text=True)
    if out.returncode != 0:
        raise SystemExit(f"commandem sessions failed (exit {out.returncode}); no acknowledged result.")
    try:
        return json.loads(out.stdout)
    except json.JSONDecodeError:
        raise SystemExit("commandem sessions did not return valid JSON; no acknowledged result.")


def status() -> dict:
    return run_json(["sessions", "--learning-status"])["corpus"]


def fetch_queue(cross_provider: bool, limit: int = 60) -> list[dict]:
    args = ["sessions", "--label-queue", "--limit", str(limit)]
    if cross_provider:
        args.append("--cross-provider")
    return run_json(args)["candidates"]


def submit(batch: list[tuple[dict, str]]) -> dict:
    payload = [{"from": c["from"], "to": c["to"], "label": label} for c, label in batch]
    result = run_json(["sessions", "--label-batch", json.dumps(payload)])
    if (type(result) is not dict or result.get("recorded") is not True or
            type(result.get("labels_added")) is not int or result["labels_added"] != len(batch) or
            type(result.get("labels")) is not int or result["labels"] < len(batch)):
        raise SystemExit("Save was not acknowledged; check learning status before retrying.")
    return result


def read_key() -> str:
    fd = sys.stdin.fileno()
    old = termios.tcgetattr(fd)
    try:
        tty.setraw(fd)
        ch = sys.stdin.read(1)
    finally:
        termios.tcsetattr(fd, termios.TCSADRAIN, old)
    return ch


def shorten(s: str, n: int) -> str:
    s = s or "(untitled)"
    return s if len(s) <= n else s[: n - 1] + "…"


def render(candidate: dict, index: int, total: int, corpus: dict) -> None:
    bal = ""
    if corpus["labels"]:
        bal = f" (related {corpus['related']}/unrelated {corpus['unrelated']})"
    print(
        f"\n[{index}/{total}]  labels {corpus['labels']}/{corpus['minimum_labels']}"
        f"  cross-provider {corpus['cross_provider_labels']}/{corpus['minimum_cross_provider_labels']}"
        f"  projects {corpus['projects']}/{corpus['minimum_projects']}{bal}"
    )
    print(f"  A  [{candidate['from_project']}/{candidate['from_provider']}] {shorten(candidate.get('from_title',''), 70)}")
    print(f"  B  [{candidate['to_project']}/{candidate['to_provider']}]   {shorten(candidate.get('to_title',''), 70)}")
    reasons = ", ".join(candidate.get("reasons") or []) or "(no stated reason)"
    print(f"     similarity={candidate['features']['similarity']:.2f}  why sampled: {reasons}")
    print("  Are A and B part of the same real task/thread? [r]elated  [u]nrelated  [s]kip  [?]more  [q]uit ", end="", flush=True)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--general", action="store_true")
    parser.add_argument("--offline-pack")
    parser.add_argument("--output-root")
    args = parser.parse_args()
    if args.offline_pack or args.output_root:
        if not args.offline_pack or not args.output_root or args.general:
            parser.error("offline mode requires --offline-pack and --output-root, without --general")
        sys.path.insert(0, str(Path(__file__).resolve().parent / "studies"))
        from matrix_review_pack import review
        try:
            review(args.offline_pack, args.output_root,
                   lambda: read_key() if sys.stdin.isatty() else sys.stdin.read(1))
        except (ValueError, OSError, TypeError, KeyError, UnicodeError):
            raise SystemExit("Offline review refused; inspect private artifacts before retrying. No import or training.") from None
        return
    general_only = args.general
    print("Matrix labelling. One key per pair; nothing is inferred for you.")
    print("Live CLI operations may refresh transcripts/embeddings; not an offline or reserved-project-unseen run.")
    print("Ctrl-C or q flushes pending judgments; only acknowledged saves count. Interrupted saves remain unknown.\n")

    passes = [False] if general_only else [True, False]
    total_recorded = 0
    batch: list[tuple[dict, str]] = []
    seen_pairs = set()
    save_unknown = False

    def flush() -> None:
        nonlocal batch, total_recorded, save_unknown
        if not batch:
            return
        pending, batch = batch, []  # an interrupted in-flight write must not be retried
        try:
            result = submit(pending)
        except (KeyboardInterrupt, SystemExit):
            save_unknown = True
            print("\nSave not acknowledged; its outcome is unknown. Check status before retrying.")
            raise
        total_recorded += result["labels_added"]
        print(f"  -> saved {result['labels_added']} judgments ({result['labels']} total on disk)")

    try:
        for cross_provider_pass in passes:
            while True:
                corpus = status()
                if corpus["ready"] is True:
                    print("\nAll corpus readiness thresholds are met. Stopping this pass.")
                    break
                queue = fetch_queue(cross_provider_pass)
                queue = [c for c in queue if tuple(sorted((c["from"], c["to"]))) not in seen_pairs]
                if not queue:
                    print(f"\nNo more {'cross-provider ' if cross_provider_pass else ''}candidates available right now.")
                    break
                if cross_provider_pass and corpus["cross_provider_labels"] >= corpus["minimum_cross_provider_labels"]:
                    print("\nCross-provider minimum met; moving to the general pass.")
                    break

                saved_before_queue = total_recorded
                for i, candidate in enumerate(queue, 1):
                    render(candidate, i, len(queue), corpus)
                    while True:
                        key = read_key().lower()
                        print(key)
                        if key in ("r", "u", "s"):
                            break
                        if key == "q":
                            flush()
                            print(f"\nStopped. Recorded {total_recorded} judgment(s) this session.")
                            return
                        if key == "?":
                            print(f"     A full: {candidate.get('from_title','(untitled)')}")
                            print(f"     B full: {candidate.get('to_title','(untitled)')}")
                            continue
                        if key == "\x03":  # Ctrl-C
                            raise KeyboardInterrupt
                        print("     (press r, u, s, ?, or q)")
                    seen_pairs.add(tuple(sorted((candidate["from"], candidate["to"]))))
                    if key == "s":
                        continue
                    label = "related" if key == "r" else "unrelated"
                    batch.append((candidate, label))
                    if len(batch) >= BATCH_SIZE:
                        flush()
                flush()
                if total_recorded == saved_before_queue:
                    print("\nNo new judgments in this pass; stopping instead of reloading skipped pairs.")
                    break
    except KeyboardInterrupt:
        if not save_unknown:
            try:
                flush()
            except KeyboardInterrupt:
                print("\nSave interrupted; check status before retrying.")
        print(f"\nInterrupted. Recorded {total_recorded} judgment(s) this session.")
        return

    final = status()
    print(
        f"\nDone for now: {final['labels']}/{final['minimum_labels']} labels, "
        f"{final['cross_provider_labels']}/{final['minimum_cross_provider_labels']} cross-provider, "
        f"{final['projects']}/{final['minimum_projects']} projects, "
        f"ready={final['ready']}"
    )
    if not final["ready"]:
        print(f"Still blocked: {final['blocked_reason']}")


if __name__ == "__main__":
    main()
