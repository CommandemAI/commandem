#!/usr/bin/env python3
"""Offline, content-free Matrix corpus validator; never calls a provider.

Only saved metadata files are read. Candidate pairs are NOT human judgments.
Structural eligibility never authorizes training or a full study.
"""
import argparse
from collections import Counter
from datetime import datetime, timezone
import hashlib
import json
import math
import os
from pathlib import Path
import stat
import sys

REVISION = "matrix-link-features-v1"
PROVIDERS = {"claude", "codex", "gemini", "local", "openai"}
FEATURES = {"similarity", "shared_file", "shared_mission", "same_model",
            "cross_provider", "time_proximity"}
FIELDS = {"from", "to", "from_project", "to_project", "from_provider",
          "to_provider", "feature_revision", "related", "features", "created_at"}


def encode(value):
    return (json.dumps(value, sort_keys=True, indent=2, allow_nan=False) + "\n").encode()


def digest(value):
    return hashlib.sha256(encode(value)).hexdigest()


def strict_json(raw):
    def pairs(items):
        result = {}
        for key, value in items:
            if key in result:
                raise ValueError("duplicate JSON member")
            result[key] = value
        return result
    return json.loads(raw, object_pairs_hook=pairs,
                      parse_constant=lambda _: (_ for _ in ()).throw(ValueError("nonfinite JSON")))


def identity(value):
    return (type(value) is str and 0 < len(value) <= 1024 and value == value.strip()
            and not any(ord(c) < 32 for c in value))


def reserved_name():
    """The project held out for transfer evaluation: local configuration only.

    Read from COMMANDEM_MATRIX_RESERVED_PROJECT, else the first line of
    matrix-reserved-project in the support directory. Empty means none.
    """
    name = os.environ.get("COMMANDEM_MATRIX_RESERVED_PROJECT", "").strip()
    if not name:
        root = (os.environ.get("COMMANDEM_SUPPORT_DIR", "").strip()
                or os.environ.get("COMMANDEM_HOME", "").strip()
                or str(Path.home() / "Library/Application Support/commandem"))
        try:
            with open(Path(root).expanduser() / "matrix-reserved-project", encoding="utf-8") as handle:
                name = handle.read(257).split("\n", 1)[0].strip()
        except (OSError, ValueError):
            name = ""
    return name.casefold() if identity(name) and len(name) <= 256 else ""


def reserved(project):
    name = reserved_name()
    return bool(name) and type(project) is str and (project.strip().casefold() == name
                                                    or project.strip().casefold().startswith(name + "-"))


def number(value):
    return type(value) in (int, float) and math.isfinite(value) and 0 <= value <= 1


def stable_read(path, maximum=32 * 1024 * 1024):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        before = os.fstat(fd)
        if not stat.S_ISREG(before.st_mode) or before.st_size > maximum:
            raise ValueError("input is not a bounded regular metadata file")
        chunks = []
        total = 0
        while block := os.read(fd, 65536):
            total += len(block)
            if total > maximum:
                raise ValueError("input size bound exceeded")
            chunks.append(block)
        after = os.fstat(fd)
        fields = ("st_dev", "st_ino", "st_size", "st_mtime_ns", "st_ctime_ns")
        if any(getattr(before, k) != getattr(after, k) for k in fields):
            raise ValueError("saved metadata changed during read")
        raw = b"".join(chunks)
        return raw, {"bytes": len(raw), "sha256": hashlib.sha256(raw).hexdigest()}
    finally:
        os.close(fd)


def valid_label(row):
    if type(row) is not dict or set(row) != FIELDS:
        return False
    if not all(identity(row[k]) for k in FIELDS - {"related", "features", "created_at"}):
        return False
    if row["from"] == row["to"] or row["feature_revision"] != REVISION:
        return False
    if row["from_provider"] not in PROVIDERS or row["to_provider"] not in PROVIDERS:
        return False
    if type(row["related"]) is not bool or type(row["created_at"]) is not str:
        return False
    try:
        at = datetime.fromisoformat(row["created_at"].replace("Z", "+00:00"))
        if at.tzinfo is None or at.year < 1970:
            return False
    except ValueError:
        return False
    f = row["features"]
    if type(f) is not dict or set(f) != FEATURES:
        return False
    if not all(number(f[k]) for k in ("similarity", "time_proximity")):
        return False
    if not all(type(f[k]) is bool for k in FEATURES - {"similarity", "time_proximity"}):
        return False
    return f["cross_provider"] == (row["from_provider"] != row["to_provider"])


def validate(rows, inventory, malformed=0):
    """Return all criterion verdicts, not just the first refusal."""
    accepted = {}
    invalid = malformed
    excluded = amendments = duplicates = conflicts = 0
    provenance = {}
    conflicting = set()
    for raw in rows:
        if type(raw) is dict and (reserved(raw.get("from_project")) or reserved(raw.get("to_project"))):
            excluded += 1
            continue
        if not valid_label(raw):
            invalid += 1
            continue
        row = dict(raw)
        if row["to"] < row["from"]:
            for a, b in (("from", "to"), ("from_project", "to_project"), ("from_provider", "to_provider")):
                row[a], row[b] = row[b], row[a]
        key = (row["from"], row["to"])
        origin = tuple(row[k] for k in ("from_project", "to_project", "from_provider", "to_provider"))
        if key in accepted:
            duplicates += 1
            if accepted[key] != row:
                amendments += 1
            if provenance[key] != origin:
                conflicting.add(key)
        provenance[key] = origin
        accepted[key] = row
    for key in conflicting:
        accepted.pop(key)
        conflicts += 1
    labels = [accepted[key] for key in sorted(accepted)]
    projects, providers, contributions = set(), set(), Counter()
    related = cross = 0
    for row in labels:
        touched = {row["from_project"], row["to_project"]}
        projects.update(touched)
        contributions.update(touched)
        providers.update((row["from_provider"], row["to_provider"]))
        related += row["related"]
        cross += row["features"]["cross_provider"]
    n = len(labels)
    known = set(inventory.get("projects", []))
    observed = set(inventory.get("providers", []))
    verdicts = {
        "reserved_input_absent": "PASS" if excluded == 0 else "FAIL",
        "reserved_not_admitted": "PASS",
        "unique_judgments_120": "PASS" if n >= 120 else "FAIL",
        "projects_8": "PASS" if len(projects) >= 8 else "FAIL",
        "providers_3": "PASS" if len(providers) >= 3 else ("FAIL" if len(observed) >= 3 else "UNKNOWN"),
        "cross_provider_30": "PASS" if cross >= 30 else "FAIL",
        "class_balance_40_percent": "PASS" if n and related * 10 >= n * 4 and (n - related) * 10 >= n * 4 else "FAIL",
        "project_concentration_25_percent": "PASS" if n and max(contributions.values()) * 4 <= n else "FAIL",
        "complete_typed_provenance": "PASS" if invalid == 0 and conflicts == 0 else "FAIL",
        "canonical_project_provenance": "PASS" if projects.issubset(known) else "UNKNOWN",
    }
    counts = {"raw_rows": len(rows) + malformed, "unique_valid_judgments": n,
              "invalid_rows": invalid, "reserved_excluded_rows": excluded,
              "duplicate_or_reverse_rows": duplicates, "amended_rows": amendments,
              "conflicting_provenance_pairs": conflicts, "projects": len(projects),
              "providers": len(providers), "cross_provider_judgments": cross,
              "related": related, "unrelated": n - related,
              "maximum_project_judgments": max(contributions.values(), default=0)}
    eligible = all(v == "PASS" for v in verdicts.values())
    return labels, {"counts": counts, "criteria": verdicts,
                    "decision": "STRUCTURALLY_ELIGIBLE_ONLY" if eligible else "NO-GO",
                    "launch_authorized": False, "human_authorship_independently_verified": False,
                    "provider_calls": 0, "feature_revision": REVISION,
                    "dataset_sha256": digest(labels)}


def project_cache(index, excluded_pairs=()):
    if type(index) is not dict or index.get("schema") != 3:
        raise ValueError("unsupported saved Matrix index schema")
    projection = index.get("projection")
    if type(projection) is not dict or projection.get("index_updated_at") != index.get("updated_at"):
        raise ValueError("missing or mismatched saved graph projection; no refresh fallback")
    graph = projection.get("graph")
    if type(graph) is not dict or type(graph.get("nodes")) is not list:
        raise ValueError("missing saved graph nodes")
    nodes, excluded = {}, 0
    for node in graph["nodes"]:
        if type(node) is not dict:
            raise ValueError("malformed saved node")
        if reserved(node.get("project")):
            excluded += 1
            continue
        if not identity(node.get("id")) or not identity(node.get("project")) or node.get("source") not in PROVIDERS:
            raise ValueError("unknown saved node provenance")
        if node["id"] in nodes:
            raise ValueError("duplicate saved node identity")
        nodes[node["id"]] = {k: node[k] for k in ("id", "project", "source")}
        nodes[node["id"]]["model"] = node.get("model", "")
    inventory = {"projects": sorted({n["project"] for n in nodes.values()}),
                 "providers": sorted({n["source"] for n in nodes.values()}),
                 "non_reserved_sessions": len(nodes), "reserved_nodes_excluded": excluded,
                 "cache_updated_at": index["updated_at"],
                 "truncated": projection.get("truncated", True),
                 "current_complete_inventory": False}
    refs = {}
    for e in graph.get("evidence_edges", []) or []:
        if e.get("session") in nodes and e.get("kind") in ("file", "mission"):
            refs.setdefault(e["session"], set()).add((e["kind"], e["id"]))
    candidates = {}
    for edge in graph.get("edges", []) or []:
        if edge.get("kind") != "similar":
            continue
        a, b = nodes.get(edge.get("parent")), nodes.get(edge.get("child"))
        if not a or not b or a["id"] == b["id"]:
            continue
        a, b = sorted((a, b), key=lambda n: n["id"])
        score = edge.get("baseline_weight") if edge.get("score_source", "").startswith("learned:") else edge.get("weight", 0)
        if not number(score):
            raise ValueError("unknown saved deterministic score")
        shared = refs.get(a["id"], set()) & refs.get(b["id"], set())
        key = (a["id"], b["id"])
        candidates[key] = {"from": a["id"], "to": b["id"],
                           "from_project": a["project"], "to_project": b["project"],
                           "from_provider": a["source"], "to_provider": b["source"],
                           "feature_revision": REVISION, "label": None,
                           "candidate_source": "saved_similar_edge",
                           "features": {"similarity": score, "shared_file": any(k == "file" for k, _ in shared),
                                        "shared_mission": any(k == "mission" for k, _ in shared),
                                        "same_model": bool(a["model"]) and a["model"] == b["model"],
                                        "cross_provider": a["source"] != b["source"], "time_proximity": 0}}
    # Cross-provider first, then content-free deterministic exploration seed.
    excluded_pairs = set(excluded_pairs)
    remaining = [r for key, r in candidates.items() if key not in excluded_pairs]
    ordered = sorted(remaining, key=lambda r: (not r["features"]["cross_provider"],
                     hashlib.sha256(("592-sample-v1\0" + r["from"] + "\0" + r["to"]).encode()).hexdigest()))
    return inventory, ordered[:3], len(remaining)


def write_exclusive(root, name, value):
    raw = encode(value)
    fd = os.open(root / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "wb") as handle:
        handle.write(raw)
        handle.flush()
        os.fsync(handle.fileno())
    return hashlib.sha256(raw).hexdigest()


def sample(index_path, feedback_path, root):
    root = Path(root)
    if not root.is_dir() or root.is_symlink() or stat.S_IMODE(root.stat().st_mode) != 0o700:
        raise ValueError("output root must already be ordinary0700")
    index_raw, index_binding = stable_read(index_path)
    inventory, candidates, available = project_cache(strict_json(index_raw))
    rows, malformed = [], 0
    feedback_raw, feedback_binding = stable_read(feedback_path, maximum=8 * 1024 * 1024)
    for line in feedback_raw.splitlines():
        if not line.strip():
            continue
        try:
            rows.append(strict_json(line))
        except (ValueError, UnicodeError):
            malformed += 1
    labels, report = validate(rows, inventory, malformed)
    report["inventory"] = {k: v for k, v in inventory.items() if k != "projects"}
    report["inventory"]["projects"] = len(inventory["projects"])
    report["sample"] = {"available_saved_pairs": available, "delivered_unlabeled_candidates": len(candidates),
                        "input_projection_sha256": digest(inventory),
                        "candidate_sha256": digest(candidates), "labels_inferred": 0}
    report["input_bindings"] = {"saved_index": index_binding, "feedback": feedback_binding}
    # Check unchanged bytes a second time; never restamp drift or refresh.
    if stable_read(index_path)[1] != index_binding or stable_read(feedback_path, 8 * 1024 * 1024)[1] != feedback_binding:
        raise ValueError("saved inputs drifted; no sample accepted")
    write_exclusive(root, "dataset.json", {"feature_revision": REVISION, "examples": labels})
    write_exclusive(root, "candidate-sample.json", {"candidates": candidates, "labeling_only": True,
                                                   "feature_time_proximity": "existing software default0, not a new measurement"})
    report["preservation"] = "PASS"
    report["sample_boundary"] = "PASS"
    report["captured_at"] = datetime.now(timezone.utc).isoformat()
    write_exclusive(root, "verdict.json", report)
    return report


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cached-index", required=True)
    p.add_argument("--feedback", required=True)
    p.add_argument("--output-root", required=True)
    args = p.parse_args()
    try:
        report = sample(args.cached_index, args.feedback, args.output_root)
    except (ValueError, OSError, TypeError, KeyError) as exc:
        # Never echo arbitrary saved content or a private input path.
        print(json.dumps({"decision": "HOLD", "error_type": type(exc).__name__,
                          "provider_calls": 0, "launch_authorized": False}))
        return 2
    print(json.dumps(report, sort_keys=True))
    return 0 if report["decision"] == "STRUCTURALLY_ELIGIBLE_ONLY" else 1


if __name__ == "__main__":
    sys.exit(main())
