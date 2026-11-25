#!/usr/bin/env python3
"""Prepare/review at most three saved Matrix pairs. No subprocess or refresh.

Private cached titles are review hints, not transcript or human-label evidence.
Judgments remain separate study artifacts; this never imports or trains them.
"""
import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import stat
import sys

import matrix_corpus_sample as corpus

PACK_FIELDS = {"schema", "candidates", "input_bindings", "inventory", "baseline_sha256",
               "cache_limitations", "provider_calls", "training_authorized"}
CANDIDATE_FIELDS = {"from", "to", "from_project", "to_project", "from_provider",
                    "to_provider", "feature_revision", "label", "candidate_source",
                    "features", "from_title", "to_title"}


def private_root(root):
    root = Path(root)
    if not root.is_dir() or root.is_symlink() or stat.S_IMODE(root.stat().st_mode) != 0o700:
        raise ValueError("output root must already be ordinary0700")
    return root


def title(value):
    if value is None:
        return "(cached title unknown)"
    if type(value) is not str:
        raise ValueError("malformed cached title")
    # No terminal control sequences; never add account/path/transcript fields.
    return "".join(c for c in value[:2000] if ord(c) >= 32 and ord(c) != 127) or "(untitled)"


def feedback_rows(raw):
    rows = []
    for line in raw.splitlines():
        if line.strip():
            rows.append(corpus.strict_json(line))
    return rows


def prepare(index_path, feedback_path, output):
    root = private_root(output)
    index_raw, index_binding = corpus.stable_read(index_path)
    feedback_raw, feedback_binding = corpus.stable_read(feedback_path, 8 * 1024 * 1024)
    index = corpus.strict_json(index_raw)
    inventory, candidates, available = corpus.project_cache(index)
    labels, verdict = corpus.validate(feedback_rows(feedback_raw), inventory)
    if verdict["counts"]["invalid_rows"] or verdict["counts"]["conflicting_provenance_pairs"]:
        raise ValueError("malformed baseline provenance")
    known = {tuple(sorted((r["from"], r["to"]))) for r in labels}
    _, candidates, available = corpus.project_cache(index, excluded_pairs=known)
    if not candidates:
        raise ValueError("no unjudged pairs in the bounded saved sample")
    # Reserved-project context is excluded before title assembly. Read saved metadata only.
    titles = {n["id"]: n.get("title") for n in index["projection"]["graph"]["nodes"]
              if not corpus.reserved(n.get("project"))}
    for c in candidates:
        c["from_title"], c["to_title"] = title(titles[c["from"]]), title(titles[c["to"]])
    baseline = {"feature_revision": corpus.REVISION, "examples": labels}
    pack = {"schema": 1, "candidates": candidates,
            "input_bindings": {"saved_index": index_binding, "feedback": feedback_binding},
            "inventory": inventory, "baseline_sha256": corpus.digest(baseline),
            "cache_limitations": {"titles_only": True, "historical_reserved_reads_unknown": True,
                                  "current_complete_inventory": False,
                                  "time_proximity": "existing software default0; not measured"},
            "provider_calls": 0, "training_authorized": False}
    if corpus.stable_read(index_path)[1] != index_binding or corpus.stable_read(feedback_path, 8 * 1024 * 1024)[1] != feedback_binding:
        raise ValueError("saved inputs drifted")
    corpus.write_exclusive(root, "baseline-dataset.json", baseline)
    pack_hash = corpus.write_exclusive(root, "review-pack.json", pack)
    receipt = {"pack_sha256": pack_hash, "input_bindings": pack["input_bindings"],
               "delivered_candidates": len(candidates), "available_saved_pairs": available,
               "baseline_corpus": verdict, "provider_calls": 0, "labels_inferred": 0,
               "training_authorized": False, "preservation": "PASS"}
    corpus.write_exclusive(root, "preparation-verdict.json", receipt)
    return receipt


def load_pack(path):
    path = Path(path)
    private_root(path.parent)
    if stat.S_IMODE(path.lstat().st_mode) != 0o600:
        raise ValueError("pack must be private0600")
    raw, binding = corpus.stable_read(path, 256 * 1024)
    pack = corpus.strict_json(raw)
    if type(pack) is not dict or set(pack) != PACK_FIELDS or type(pack["schema"]) is not int or pack["schema"] != 1 or type(pack["provider_calls"]) is not int or pack["provider_calls"] != 0 or pack["training_authorized"] is not False:
        raise ValueError("invalid review pack")
    receipt_raw, _ = corpus.stable_read(path.parent/"preparation-verdict.json", 256 * 1024)
    receipt = corpus.strict_json(receipt_raw)
    if type(receipt) is not dict:
        raise ValueError("malformed pack receipt")
    if receipt.get("pack_sha256") != binding["sha256"] or receipt.get("input_bindings") != pack["input_bindings"]:
        raise ValueError("pack receipt mismatch")
    baseline_raw, _ = corpus.stable_read(path.parent/"baseline-dataset.json", 256 * 1024)
    baseline = corpus.strict_json(baseline_raw)
    if corpus.digest(baseline) != pack["baseline_sha256"]:
        raise ValueError("baseline binding mismatch")
    if type(pack["candidates"]) is not list or not 1 <= len(pack["candidates"]) <= 3:
        raise ValueError("review exceeds sample boundary")
    seen = set()
    for c in pack["candidates"]:
        if type(c) is not dict or set(c) != CANDIDATE_FIELDS or c["label"] is not None:
            raise ValueError("malformed or prelabelled candidate")
        row = label_row(c, "related")  # validation only; never saved/inferred
        if not corpus.valid_label(row) or corpus.reserved(c["from_project"]) or corpus.reserved(c["to_project"]):
            raise ValueError("invalid candidate provenance")
        if any(type(c[k]) is not str or len(c[k]) > 2000 or title(c[k]) != c[k] for k in ("from_title", "to_title")):
            raise ValueError("invalid review title")
        pair = tuple(sorted((c["from"], c["to"])))
        if pair in seen:
            raise ValueError("duplicate candidate")
        seen.add(pair)
    labels, report = corpus.validate(baseline["examples"], pack["inventory"])
    if report["counts"]["invalid_rows"] or report["counts"]["reserved_excluded_rows"] or report["counts"]["conflicting_provenance_pairs"]:
        raise ValueError("invalid baseline")
    if any(tuple(sorted((r["from"], r["to"]))) in seen for r in labels):
        raise ValueError("candidate already judged")
    return pack, labels, binding["sha256"]


def label_row(candidate, label):
    row = {k: candidate[k] for k in ("from", "to", "from_project", "to_project",
            "from_provider", "to_provider", "feature_revision", "features")}
    row["related"] = label == "related"
    row["created_at"] = datetime.now(timezone.utc).isoformat()
    return row


def review(path, output, read_key):
    root = private_root(output)
    pack, baseline, pack_hash = load_pack(path)
    journal = root/"review-journal.jsonl"
    # Never overwrite/resume/retry a possibly interrupted save automatically.
    fd = os.open(journal, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    labels, decisions = [], []
    interrupted = False
    delivered = 0
    try:
        with os.fdopen(fd, "wb") as stream:
            print("Offline frozen sample: at most3 pairs; cached titles only.")
            print("No commandem/refresh/import/train. Missing context: skip; labels require your judgment.")
            print("Historical reserved-project reads unknown; no new transcript reads. r=related u=unrelated s=skip q=quit")
            for i, c in enumerate(pack["candidates"], 1):
                delivered += 1
                print(f"\n[{i}/{len(pack['candidates'])}] A [{c['from_project']}/{c['from_provider']}] {c['from_title']}")
                print(f"B [{c['to_project']}/{c['to_provider']}] {c['to_title']}")
                while True:
                    try:
                        key = read_key().lower()
                    except KeyboardInterrupt:
                        interrupted, key = True, "q"
                    if key in ("r", "u", "s", "q", "\x03", ""):
                        break
                    print("Use r/u/s/q; no label inferred.")
                if key in ("q", "\x03", ""):
                    interrupted = interrupted or key == "\x03"
                    break
                decision = {"from": c["from"], "to": c["to"], "key": key, "pack_sha256": pack_hash}
                row = label_row(c, "related" if key == "r" else "unrelated") if key != "s" else None
                stream.write(corpus.encode({"decision": decision, "label": row}))
                stream.flush()
                os.fsync(stream.fileno())
                decisions.append(decision)
                if row is not None:
                    labels.append(row)
                print("Durably recorded explicit decision in private study journal.")
    except (OSError, KeyboardInterrupt):
        # The journal is authoritative for recovery, never claim a failed ack.
        raise ValueError("save outcome unknown; inspect private journal before retrying") from None
    dataset = {"feature_revision": corpus.REVISION, "examples": baseline + labels}
    _, verdict = corpus.validate(dataset["examples"], pack["inventory"])
    result = {"pack_sha256": pack_hash, "input_bindings": pack["input_bindings"],
              "delivered_candidates": delivered,
              "decisions": decisions, "examples": labels, "labels_added": len(labels),
              "skipped": sum(d["key"] == "s" for d in decisions), "interrupted": interrupted,
              "provider_calls": 0, "product_feedback_writes": 0,
              "human_authorship_independently_verified": False, "training_authorized": False}
    corpus.write_exclusive(root, "judgments.json", result)
    corpus.write_exclusive(root, "dataset.json", dataset)
    corpus.write_exclusive(root, "corpus-verdict.json", verdict)
    print(json.dumps({k: result[k] for k in ("labels_added", "skipped", "provider_calls", "product_feedback_writes", "training_authorized")}))
    print("Corpus decision: " + verdict["decision"] + "; no import or training authorization.")
    return result, verdict


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cached-index", required=True)
    p.add_argument("--feedback", required=True)
    p.add_argument("--output-root", required=True)
    args = p.parse_args()
    try:
        result = prepare(args.cached_index, args.feedback, args.output_root)
    except (ValueError, OSError, TypeError, KeyError, UnicodeError):
        print(json.dumps({"decision": "HOLD", "reason": "saved-input-or-private-output-refused",
                          "provider_calls": 0, "training_authorized": False}))
        return 2
    print(json.dumps(result, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
