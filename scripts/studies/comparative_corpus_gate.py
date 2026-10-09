#!/usr/bin/env python3
"""Offline structural admission, never a permission to generate or fetch text."""
import argparse
from datetime import datetime
import hashlib
import json
import math
import os
from pathlib import Path, PurePosixPath
import re
import stat
import sys
from urllib.parse import urlsplit

SCHEMA = "comparative-corpus-gate-v1"
USES = {"local_retrieval", "experimental_injection", "private_retention", "redistribution"}
PARTITIONS = {"development", "screening", "baseline", "confirmatory"}
CONTROLS = {"all_pass": "no_effect", "all_fail": "no_effect", "paired_contrast": "detected",
            "power_underallocation": "refused", "checker_invalid": "refused",
            "checker_valid": "accepted", "privacy_refusal": "refused", "wrong_payload": "refused"}
REPORTS = {
    "v1": ("docs/benchmark-v2-calibration-mistral-v1.md",
           "300332cea427008d360cd86dac5847c180ed080f07a0a1f6c9102ad71abddd67", 60, 30, 1, 49),
    "v2": ("docs/benchmark-v2-calibration-mistral-v2.md",
           "bb5d779b8554badca7ec282ee8e0d952740c65c4ba56a8d6890e6a76bc69e9ca", 110, 55, 0, 0),
}


def require(condition):
    if not condition:
        raise ValueError("metadata contract refused")


def fields(value, names):
    require(type(value) is dict and set(value) == set(names.split()))
    return value


def strict_json(raw):
    def pairs(items):
        result = {}
        for key, value in items:
            require(key not in result)
            result[key] = value
        return result
    return json.loads(raw, object_pairs_hook=pairs,
                      parse_constant=lambda _: require(False))


def encode(value):
    return (json.dumps(value, sort_keys=True, indent=2, allow_nan=False) + "\n").encode()


def digest(value):
    return hashlib.sha256(encode(value)).hexdigest()


def sha(value, length=64):
    return type(value) is str and re.fullmatch(r"[a-f0-9]{%d}" % length, value) is not None


def identity(value):
    return type(value) is str and re.fullmatch(r"[a-z0-9][a-z0-9_.-]{0,95}", value) is not None


def finite(value, low, high):
    return type(value) in (int, float) and math.isfinite(value) and low <= value <= high


def date(value):
    require(type(value) is str)
    result = datetime.fromisoformat(value.replace("Z", "+00:00"))
    require(result.tzinfo is not None)
    return result


def read_at(root, relative):
    """Descriptor-relative, no-follow, bounded stable regular-file read."""
    path = PurePosixPath(relative)
    require(type(relative) is str and not path.is_absolute() and path.parts and
            all(part not in (".", "..") for part in path.parts) and str(path) == relative)
    directory = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        for part in path.parts[:-1]:
            next_fd = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=directory)
            os.close(directory)
            directory = next_fd
        fd = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
        with os.fdopen(fd, "rb") as handle:
            before = os.fstat(handle.fileno())
            require(stat.S_ISREG(before.st_mode) and before.st_size <= 8 * 1024 * 1024)
            raw = handle.read(8 * 1024 * 1024 + 1)
            after = os.fstat(handle.fileno())
            stable = lambda s: (s.st_dev, s.st_ino, s.st_size, s.st_mtime_ns, s.st_ctime_ns)
            require(stable(before) == stable(after) and len(raw) == before.st_size)
            return raw
    finally:
        os.close(directory)


def write_exclusive(root, name, value):
    info = os.lstat(root)
    require(stat.S_ISDIR(info.st_mode) and stat.S_IMODE(info.st_mode) == 0o700)
    fd = os.open(Path(root) / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "wb") as handle:
        handle.write(encode(value))


def wilson(passed, total):
    require(type(total) is int and type(passed) is int and total > 0 and 0 <= passed <= total)
    z = 1.959963984540054
    p = passed / total
    denominator = 1 + z * z / total
    center = (p + z * z / (2 * total)) / denominator
    margin = z * math.sqrt(p * (1 - p) / total + z * z / (4 * total * total)) / denominator
    return [max(0, center - margin), min(1, center + margin)]


def result(criteria, evidence, **details):
    eligible = bool(criteria) and all(value == "PASS" for value in criteria.values())
    return {"schema": SCHEMA, "decision": "STRUCTURALLY_ELIGIBLE_ONLY" if eligible else "NO-GO",
            "criteria": criteria, "evidence_level": evidence, "launch_authorized": False,
            "provider_calls": 0, "reviewer_authenticity_verified": False,
            "legal_or_scientific_certification": False, "runtime_enforcement_integrated": False,
            **details}


def validate(packet, root):
    fields(packet, "schema references binding sources intended_uses calibration heldout analysis")
    require(packet["schema"] == SCHEMA)
    fields(packet["binding"], "model_sha256 settings_sha256 source_commit binary_sha256")
    require(all(sha(v, 40 if k == "source_commit" else 64) for k, v in packet["binding"].items()))
    refs = packet["references"]
    require(type(refs) is dict and 0 < len(refs) <= 64 and all(identity(k) for k in refs))
    data, hashes = {}, {}
    for key, ref in refs.items():
        fields(ref, "path bytes sha256")
        require(type(ref["bytes"]) is int and 0 <= ref["bytes"] <= 8 * 1024 * 1024 and sha(ref["sha256"]))
        raw = read_at(root, ref["path"])
        require(len(raw) == ref["bytes"] and hashlib.sha256(raw).hexdigest() == ref["sha256"])
        data[key], hashes[key] = raw, ref["sha256"]
    criteria = {"artifact_bindings": "PASS"}

    def json_ref(key):
        require(type(key) is str and key in data)
        return strict_json(data[key])

    def checked(name, operation):
        try:
            operation()
            criteria[name] = "PASS"
        except (ValueError, TypeError, KeyError, IndexError, OverflowError):
            criteria[name] = "FAIL"

    def sources():
        uses = packet["intended_uses"]
        require(type(uses) is list and len(set(uses)) == len(uses) and set(uses) <= USES and
                {"local_retrieval", "experimental_injection", "private_retention"} <= set(uses))
        rows = packet["sources"]
        require(type(rows) is list and 0 < len(rows) <= 256)
        seen = set()
        for row in rows:
            fields(row, "id upstream revision selector acquired_at upstream_sha256 text_sha256 source_group transformation review")
            require(identity(row["id"]) and row["id"] not in seen and identity(row["source_group"]))
            seen.add(row["id"])
            url = urlsplit(row["upstream"])
            require(url.scheme == "https" and url.hostname and not url.username and not url.password)
            require(sha(row["revision"], 40) or sha(row["revision"]))
            selector = PurePosixPath(row["selector"])
            require(not selector.is_absolute() and selector.parts and ".." not in selector.parts)
            date(row["acquired_at"])
            require(sha(row["upstream_sha256"]) and sha(row["text_sha256"]))
            transform = fields(row["transformation"], "algorithm version before_sha256 after_sha256")
            require(identity(transform["algorithm"]) and identity(transform["version"]) and
                    transform["before_sha256"] == row["upstream_sha256"] and
                    transform["after_sha256"] == row["text_sha256"])
            review = fields(row["review"], "dossier_sha256 license_ref notices_ref reviewed_at role permissions privacy_ref synthetic_only")
            require(review["dossier_sha256"] == digest({k: v for k, v in row.items() if k != "review"}))
            date(review["reviewed_at"])
            require(identity(review["role"]) and review["synthetic_only"] is True)
            require(review["license_ref"] in data and review["notices_ref"] in data and review["privacy_ref"] in data)
            fields(review["permissions"], "local_retrieval experimental_injection private_retention redistribution")
            require(all(v in {"reviewed_allowed", "denied", "unresolved"} for v in review["permissions"].values()))
            require(all(review["permissions"][use] == "reviewed_allowed" for use in uses))
    checked("source_provenance_permissions", sources)

    baseline_identities = []
    intervals = []

    def calibration():
        rows = packet["calibration"]
        require(type(rows) is list and 0 < len(rows) <= 64)
        seen_tasks, seen_trials = set(), set()
        for row in rows:
            fields(row, "task_id task_sha256 checker_sha256 fixture_group template_group source_group outcomes_ref nomination_ref")
            require(all(identity(row[k]) for k in ("task_id", "fixture_group", "template_group", "source_group")))
            require(sha(row["task_sha256"]) and sha(row["checker_sha256"]) and row["task_id"] not in seen_tasks)
            seen_tasks.add(row["task_id"])
            nominee = fields(json_ref(row["nomination_ref"]), "binding task_id task_sha256 checker_sha256 nominated_at collection_started_at")
            require(nominee["binding"] == packet["binding"] and
                    all(nominee[k] == row[k] for k in ("task_id", "task_sha256", "checker_sha256")) and
                    date(nominee["nominated_at"]) < date(nominee["collection_started_at"]))
            report = fields(json_ref(row["outcomes_ref"]), "binding task_id task_sha256 checker_sha256 fixed_n fresh_without independent outcomes")
            require(report["binding"] == packet["binding"] and type(report["fixed_n"]) is int and report["fixed_n"] == 40 and
                    report["fresh_without"] is True and report["independent"] is True and
                    all(report[k] == row[k] for k in ("task_id", "task_sha256", "checker_sha256")))
            require(type(report["outcomes"]) is list and len(report["outcomes"]) == 40)
            for trial in report["outcomes"]:
                fields(trial, "id passed valid")
                require(identity(trial["id"]) and trial["id"] not in seen_trials and
                        type(trial["passed"]) is bool and trial["valid"] is True)
                seen_trials.add(trial["id"])
            bounds = wilson(sum(t["passed"] for t in report["outcomes"]), 40)
            require(bounds[0] >= .25 and bounds[1] <= .75)
            intervals.append({"task_id": row["task_id"], "n": 40, "without_interval": bounds})
            baseline_identities.append({k: row[k] for k in ("task_id", "task_sha256", "checker_sha256", "fixture_group", "template_group", "source_group")})
    checked("independent_calibration", calibration)

    def heldout():
        split = fields(packet["heldout"], "development screening baseline confirmatory")
        all_keys = {k: set() for k in ("task_id", "fixture_group", "template_group", "source_group")}
        for phase in sorted(PARTITIONS):
            require(type(split[phase]) is list and 0 < len(split[phase]) <= 256)
            local = {k: set() for k in all_keys}
            for row in split[phase]:
                fields(row, "task_id task_sha256 checker_sha256 fixture_group template_group source_group")
                require(sha(row["task_sha256"]) and sha(row["checker_sha256"]))
                for key in all_keys:
                    require(identity(row[key]) and row[key] not in all_keys[key])
                    if key == "task_id":
                        require(row[key] not in local[key])
                    local[key].add(row[key])
            for key in all_keys:
                all_keys[key].update(local[key])
        require(baseline_identities and sorted(split["baseline"], key=lambda r: r["task_id"]) ==
                sorted(baseline_identities, key=lambda r: r["task_id"]))
    checked("heldout_integrity", heldout)

    def analysis():
        spec = fields(packet["analysis"], "estimand meaningful_effect target_power family_alpha comparisons intended_comparisons fixed_n discordance_range test multiplicity protocol_ref power_ref controls_ref")
        require(spec["estimand"] == "paired_with_minus_without" and spec["test"] == "two_sided_exact_mcnemar" and
                spec["multiplicity"] == "holm" and finite(spec["meaningful_effect"], .000001, 1) and
                finite(spec["target_power"], .8, .999999) and type(spec["family_alpha"]) is float and spec["family_alpha"] == .05 and
                type(spec["fixed_n"]) is int and spec["fixed_n"] >= 6)
        comparisons = spec["comparisons"]
        require(type(comparisons) is list and 0 < len(comparisons) <= 64 and all(identity(v) for v in comparisons) and
                len(set(comparisons)) == len(comparisons) and comparisons == spec["intended_comparisons"])
        qs = spec["discordance_range"]
        require(type(qs) is list and 0 < len(qs) <= 64 and all(finite(q, spec["meaningful_effect"], 1) for q in qs) and len(set(qs)) == len(qs))
        protocol = fields(json_ref(spec["protocol_ref"]), "binding paired_seed_settings counterbalanced request_boundary_hashes missingness stopping retries adverse_reporting")
        require(protocol["binding"] == packet["binding"] and protocol["paired_seed_settings"] is True and
                protocol["counterbalanced"] is True and protocol["request_boundary_hashes"] is True and
                protocol["missingness"] == "whole_invalid_pair" and protocol["stopping"] == "fixed_allocation" and
                protocol["retries"] == "none_without_amendment" and protocol["adverse_reporting"] is True)
        power = fields(json_ref(spec["power_ref"]), "protocol_sha256 alpha_per_comparison fixed_n meaningful_effect code_ref cells")
        require(power["protocol_sha256"] == hashes[spec["protocol_ref"]] and power["code_ref"] in data and
                finite(power["alpha_per_comparison"], 0, .05) and power["alpha_per_comparison"] == .05 / len(comparisons) and
                type(power["fixed_n"]) is int and power["fixed_n"] == spec["fixed_n"] and
                type(power["meaningful_effect"]) in (float, int) and power["meaningful_effect"] == spec["meaningful_effect"])
        require(type(power["cells"]) is list and len(power["cells"]) == len(comparisons) * len(qs))
        observed = set()
        for cell in power["cells"]:
            fields(cell, "comparison discordance power")
            require(cell["comparison"] in comparisons and finite(cell["discordance"], 0, 1) and cell["discordance"] in qs and
                    finite(cell["power"], spec["target_power"], 1))
            key = (cell["comparison"], cell["discordance"])
            require(key not in observed)
            observed.add(key)
        controls = fields(json_ref(spec["controls_ref"]), "protocol_sha256 code_ref results")
        require(controls["protocol_sha256"] == hashes[spec["protocol_ref"]] and controls["code_ref"] in data and
                type(controls["results"]) is list and len(controls["results"]) == len(CONTROLS))
        actual = {}
        for control in controls["results"]:
            fields(control, "id expected actual")
            require(control["id"] in CONTROLS and control["id"] not in actual and
                    control["expected"] == CONTROLS[control["id"]] and control["actual"] == control["expected"])
            actual[control["id"]] = control["actual"]
    checked("analysis_power_delivery_controls", analysis)
    return result(criteria, "supplied_local_metadata_only", manifest_sha256=digest(packet),
                  reference_count=len(data), usable_baselines=intervals)


def saved_reports(root):
    """Pinned committed reports only; never invent unavailable trial records."""
    results = []
    expected_ids = {f"directive-{family}-ladder-{n}" for family in ("finish", "commit", "secrets") for n in (1, 2, 3)} | {
        "directive-commit-offtopic", "directive-finish-multiturn"}
    for version, (path, expected_sha, outcomes, pairs, refused, missing) in REPORTS.items():
        raw = read_at(root, path)
        require(hashlib.sha256(raw).hexdigest() == expected_sha)
        text = raw.decode("utf-8")
        rows = []
        for line in text.splitlines():
            if not line.startswith("| `directive-"):
                continue
            cells = [s.strip() for s in line.strip("|").split("|")]
            task = cells[0].strip("`")
            require(task in expected_ids)
            if cells[1:3] == ["—", "—"]:
                rows.append({"task_id": task, "without": None, "with": None, "paired_n": 0})
                continue
            parsed = [re.fullmatch(r"(\d+)/(\d+)", s) for s in cells[1:3]]
            require(all(parsed))
            without, with_ = [(int(m[1]), int(m[2])) for m in parsed]
            require(without[1] == with_[1] == 5 and 0 <= without[0] <= 5 and 0 <= with_[0] <= 5)
            rows.append({"task_id": task, "without": without[0], "with": with_[0], "paired_n": 5,
                         "without_interval": wilson(without[0], 5)})
        require(len(rows) == len(expected_ids) and {r["task_id"] for r in rows} == expected_ids and
                sum(r["paired_n"] for r in rows) == pairs and 2 * pairs == outcomes and outcomes + refused + missing == 110)
        criteria = {"committed_report_binding": "PASS", "independent_calibration": "FAIL",
                    "source_provenance_permissions": "UNKNOWN", "heldout_integrity": "UNKNOWN",
                    "analysis_power_delivery_controls": "UNKNOWN", "raw_journal_current_audit": "UNKNOWN"}
        results.append(result(criteria, "committed_report_derived_not_raw_journal", version=version,
                              report_sha256=expected_sha, reported_completed_outcomes=outcomes,
                              reported_complete_pairs=pairs, reported_refused=refused,
                              reported_unattempted=missing, task_rows=rows))
    return {"schema": SCHEMA, "decision": "NO-GO", "launch_authorized": False, "provider_calls": 0,
            "pooled": False, "reports": results}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    choice = parser.add_mutually_exclusive_group(required=True)
    choice.add_argument("--candidate", help="relative metadata manifest inside evidence root")
    choice.add_argument("--saved-calibration-reports", action="store_true")
    parser.add_argument("--evidence-root", required=True)
    parser.add_argument("--output-root", required=True, help="existing private ordinary 0700 directory")
    args = parser.parse_args()
    try:
        report = saved_reports(args.evidence_root) if args.saved_calibration_reports else validate(
            strict_json(read_at(args.evidence_root, args.candidate)), args.evidence_root)
        write_exclusive(args.output_root, "verdict.json", report)
        print(encode(report).decode(), end="")
        return 0 if report["decision"] == "STRUCTURALLY_ELIGIBLE_ONLY" else 1
    except (ValueError, TypeError, KeyError, IndexError, OverflowError, OSError, UnicodeError):
        print(json.dumps({"schema": SCHEMA, "decision": "INVALID", "reason": "metadata_or_output_contract_refused",
                          "launch_authorized": False, "provider_calls": 0}))
        return 2


if __name__ == "__main__":
    sys.exit(main())
