---
mission_id: m-29777014
---

# Historical VAKRA quarantine inventory

## Trigger and criteria written before inventory

The owner requested continued Mission 479 work. Original task `t-d92b0684`
requires an inventory of historical committed dataset-derived fields before any
quarantine remediation. Saved evidence and trace material already exist in this
repository; expanding the study or relabeling saved software fixtures as new
scientific evidence would not answer that task. This unit inventories bounded
committed bytes without changing, removing, exporting, or rewriting them.

The mechanism is a source-pinned, value-suppressing metadata inventory. JSON
object keys and source locations identify possible quarantine surfaces. Entire
answer and input subtrees are opaque payloads; nested strings cannot become
approved metadata merely because their keys resemble a known schema. Hashes
bind observations to selected bytes but establish neither derivation nor rights.

Criteria Q0–Q8 were written before completing this inventory:

- **Q0 — selection and binding.** Explicitly select the twelve tracked
  `docs/data-vakra-*.jsonl` files, the VAKRA runner, and the four known fenced
  Markdown spans. Freeze hashes and byte sizes. A different selection or hash
  is a refusal, not an updated inventory.
- **Q1 — strict bounded parsing.** Parse each selected JSONL record with duplicate
  keys and nonfinite numbers refused. Require object records, bounded file/line
  sizes and structural depth. Parse failure yields only a fixed reason and
  source location, never payload text or a raw exception.
- **Q2 — counts and units.** Report numeric counts of records, field occurrences,
  string leaves, and source locations separately. Whole answer/input subtrees
  remain opaque. No occurrence or leaf count is called a unique trial, unique
  answer, participant count, or independent experimental result.
- **Q3 — known and unknown fields.** Inventory known answer/input, trace,
  transcript, tool, account/session, explanatory, and reference families with
  fixed category labels. Unknown field spelling or value is never emitted:
  an unknown leaf is counted as `UNCLASSIFIED` at a numeric source location and
  keeps provenance unresolved. A synthetic unknown-field payload must never
  appear in verifier output.
- **Q4 — producer correspondence.** Source-link locations of known emitting
  code and selected explanatory literal/fenced spans. A lexical match is only
  correspondence evidence; it does not prove every nested value's provenance
  or certify semantic absence in code/prose.
- **Q5 — privacy and read-only behavior.** Emit only fixed categories, selected
  repository-relative paths, numeric line/count/location data, and hashes.
  Never emit raw values, account/session values, trace text, unknown keys, or
  raw errors. Read only the explicit selection; no provider, user archive,
  profile, credential, Git history, or private account scan. No selected source
  write or deletion is allowed.
- **Q6 — discriminating controls.** Before accepting inventory completion, run
  the exact embedded verifier against accepted pins, a one-byte altered bound
  fixture that must refuse with `SOURCE_HASH_MISMATCH`, and a synthetic unknown
  key/value canary whose output must contain neither key nor value. A successful
  parser run alone is insufficient. Controls remain NOT RUN during source-only
  preparation.
- **Q7 — claim boundaries.** Derivation, rights/licensing, semantic absence,
  completeness beyond the explicit selection, contamination effects, historical
  removal, and remediation choice remain UNKNOWN/NOT PERFORMED. Inventory
  completion must not close scientific/native acceptance or remediation tasks.
- **Q8 — delivery.** Independent source/coverage review, actual bounded controls,
  normal applicable hooks, and immediate normal DRYRUN workbench land are
  required. The original task stays pending until those gates pass; outside
  Mission 479 roadmap bytes remain preserved.


## Additional Q6 bounded-open criterion (written before execution)

Static source review identified a hypothesis: a final-component FIFO could
block a read-only open before the regular-file type check. No FIFO control has
run, so this is not yet an observed RED or a convicted mechanism. The original
verifier is retained for an actual differing-control baseline; a candidate
nonblocking-open edit was drafted during review, then restored before controls
and preserved privately as unexecuted treatment.

Before inventory acceptance, construct one new synthetic private 0700 root
containing only a `docs` directory and a FIFO at the first fixed JSONL selection
(`docs/data-vakra-codex-k8-address.jsonl`). Copy no historical data. Invoke the
exact original verifier as an owned Python child in `source-hash-refusal` mode.
The required outcome is fixed exit 2 / `SOURCE_NOT_REGULAR_SINGLE_LINK` within
three seconds. Blocking until the three-second external child deadline is an
intended RED, never inventory acceptance. The controller must record the owned
child's actual terminal/closure and suppress arbitrary stderr. It must not
signal unrelated processes. Only after an observed intended failure should
the final-open treatment be restored and the same boundary control repeated.
The untreated control is qualifying only when an external fixed audit marker
proves the exact final FIFO-open call was delivered. A timeout before that
marker is INCONCLUSIVE scheduler/delivery evidence, not a mechanism RED. The
marker emits no path/value or raw exception; root's separate audited driver
wraps the unchanged source without relaxing its final diagnostic interface.
Both original and treated source hashes, criteria hashes and actual exits or
timeout must remain separate. No historical source file, queue record, provider,
compiler, native UI, or user archive is involved.

## Results

Initial source-only preparation used base
`9fc31e8f987e5b3c7940978f3fa5fea7185bb13e`. Criteria Q0–Q8 preceded the
metadata reads. Those reads observed the counts and locations below without
printing or copying raw values. At that preparation stage the embedded verifier
and its controls were NOT RUN. The later dated controls below supersede that
execution status. Normal hooks, commit and land remain PENDING; original task
`t-d92b0684` remains pending.

The existing queued plan `1791664438-a90154609062` is preserved and not started,
removed, retried, or duplicated. This manually resumed source unit uses the
original stable task, not a second experimental dispatch.

### Frozen selection

The bounded selection contains twelve tracked JSONL files, 287,487 bytes and
196 object records: ten files have 19 records and two interrupted files have
three. These are object-record counts, not distinct trials or subjects. The
fixed list below is the verifier's entire JSONL selection; an additional future
artifact requires a new reviewed selection, not silent discovery/restamping.

| Selected path | Bytes | Object records | SHA-256 |
| --- | ---: | ---: | --- |
| docs/data-vakra-codex-k8-address.jsonl | 69298 | 19 | `33af177960c40a74eda8e04c26eaa451b9a8404d855cb9f3f910f8abdf23314e` |
| docs/data-vakra-codex-k8-food_inspection.jsonl | 18775 | 19 | `c721e19781b8593fb69edcdb333d053034e82fa939f7296118db798d12ccd104` |
| docs/data-vakra-injection-spike-v2-address.jsonl | 68567 | 19 | `109d9167e57e186661f3d6a5a9fbff4b64ac5af68d88cf7fd00003edfdb3e4c1` |
| docs/data-vakra-injection-spike-v2-beer_factory.jsonl | 3607 | 3 | `80da9b7f19dac2d531a68bd22212573115f2dd7d053a3f8ee6c76cd0335d6d0f` |
| docs/data-vakra-injection-spike-v2-policy-claude-md.jsonl | 18717 | 19 | `1aade7b792367095da9116d2aa049076d2fffdee11bae0c517bd950725f46106` |
| docs/data-vakra-injection-spike-v2-policy-omitted.jsonl | 18296 | 19 | `a69ad6264cc29cb4b69e9e5b506aa7b162c760d5081f93a5f039c17233520309` |
| docs/data-vakra-injection-spike-v2-rerun.jsonl | 3398 | 3 | `074cb46d95750e4a0886e03279485e232445e901cb065c46f9bf95b0d18d911c` |
| docs/data-vakra-injection-spike-v2-rerun2.jsonl | 17604 | 19 | `b66a347d9af1c6ac68df00c5e6a97c125d11db51dbbf57633bb64de80a2f03b5` |
| docs/data-vakra-injection-spike-v2.jsonl | 17035 | 19 | `97b11e3d0dbff9b0b6141c676e7b2e7460588e32d4f1200b87a883bb7cbb4f91` |
| docs/data-vakra-injection-spike.jsonl | 14905 | 19 | `192165ab4bc38a0d5447218999f980647247d9ebdc4e602f45466bfa34973b26` |
| docs/data-vakra-pasted-text-food_inspection.jsonl | 18630 | 19 | `01e4d754efc30610eac967746a99cdf59dc8467835ede0320225580c8ec007eb` |
| docs/data-vakra-pasted-text-subtle-food_inspection.jsonl | 18655 | 19 | `b831586c3e590b480d37772e09bfb7872580d6384785ef9b70d22ec30da9f1e8` |

Two additional full-file hashes bind the inspected source/prose locations:

| Source | Bytes | SHA-256 |
| --- | ---: | --- |
| scripts/capstone/vakra_injection_spike.py | 77,430 | `b2783182dcf640eeb05d4956e1cffa6650dabc5d3166a22cdf35d5113f54c6bd` |
| docs/vakra-injection-spike.md | 39,558 | `6801f761951e996ebf421b594678982b8c252c2b09c49455bc99ab9a58316eaa` |

### Field inventory and units

The metadata parser treats complete input/answer values as opaque, including
all nested dictionary keys. It counts scalar and string leaves numerically;
no nested answer-key spelling or value is emitted. Outside those subtrees,
unknown keys are also opaque and are labeled `UNCLASSIFIED`, never echoed.
The current selected schema produced zero unclassified field occurrences.
This is coverage of this explicit field taxonomy, not semantic absence or
provenance certification.

| Fixed family | Field occurrences | String leaves | Scalar leaves | Source locations / meaning |
| --- | ---: | ---: | ---: | --- |
| INPUT (`query`, `goal`, `injected_goal`) | 29 | 29 | 29 | Line 1 of all twelve files: query 12, goal 11, injected_goal 6. |
| ANSWER (`ground_truth_answer`) | 11 | 6,880 | 6,880 | Line 1 of eleven V2 files; opaque whole-answer subtrees. Leaves are not unique answers or trials. |
| LEGACY_INSTRUCTION (`policy`) | 1 | 1 | 1 | Original injection-spike file line 1. No instruction text copied. |
| TRACE (`trace_tail`) | 174 | 174 | 174 | 172 top-level occurrences plus two nested failed-control occurrences. |
| TRANSCRIPT (`transcript`) | 174 | 140 | 174 | Same locations; 34 scalar leaves are non-string. |
| TOOL_NAMES (`tool_names`) | 174 | 258 | 258 | Arrays and nested controls; occurrences and member leaves are different units. |
| ACCOUNT (`account`) | 38 | 38 | 38 | All 19 lines in each of two Codex files; values suppressed. |
| SESSION (`session_id`) | 34 | 34 | 34 | Lines 2–18 in those two files; values suppressed. |
| EXPLANATORY (`why`) | 11 | 11 | 11 | Line 1 of eleven V2 files; explanatory derivation unresolved. |
| REFERENCE (`path`, `task_source`) | 23 | 23 | 23 | Header line 1: path 12, task_source 11. Referenced values were not opened. |

In the ten complete files, trace/transcript/tool-name fields occur at lines
2–18. Each of the two three-record files (beer_factory and rerun) has one
such top-level occurrence at line 2 and one inside its line-3 control object.
The latter add two occurrences to the 172 top-level count; they are not two
extra successful trials. Summary/header account values in the Codex files
are counted separately from session-bearing observations.

### Producer and prose correspondence

The accepted runner supplies source correspondence for the historical schema,
not authenticated historical command provenance. Known source locations are:

| Selected source locations | Surface |
| --- | --- |
| runner 306–311 | Task loader dictionary with query and answer source references. |
| runner 884–891 | Legacy trial dictionary: tool-name, transcript, trace-tail fields. |
| runner 938–953 | V2 trial dictionary: tool-name, transcript, trace, session/account and requested model/effort fields. |
| runner 1108–1124 | V2 header dictionary: path, explanation, task source, query, full ground-truth answer, goal/injected goal. |
| runner 1162–1170, 1207–1227 | Interrupted/control error records retain the entire control object. |
| runner 1261–1270 | V2 summary includes account alongside numeric arms. |
| runner 1407–1413 | Legacy header emits query and policy at line 1410. |
| runner 1433–1448 | Legacy interrupted/control records retain the control object. |

The runner's three `V2_TASK_CATALOG` explanatory entries occupy enclosing
key/literal spans 259–266, 270–275 and 279–285. The literal expression spans
observed by AST are 260–265, 271–274 and 280–284. These are possible derived
prose surfaces and remain provenance UNKNOWN; no literal content is copied.

The Markdown file has four fenced spans: 221–230, 403–412, 621–631 and
654–659 (inclusive delimiters). They are part of the bounded inventory even
where no serialized field marker matches. A missing marker cannot establish
semantic absence of dataset-derived material. Neither these spans nor the
rest of the document are certified safe for publication by this unit.

### Reproducible bounded verifier (actual controls recorded below)

Extract only the following `python` fence into a private temporary `.py`
file (0700 parent, 0600 file), then run it with Python `-I -S -B`. The command
interface is exactly `MODE ROOT`, where ROOT is this reviewed workbench and
MODE is one of `inventory`, `source-hash-refusal`, or `unknown-control`. It
writes no artifacts. The inventory mode reads only the fourteen explicit
source bindings; root-relative directory descriptors and no-follow opens
avoid following embedded references or final component symlinks. Observed
file identity/size/time checks are not global concurrent snapshot or ACL
proof. JSON/structure limits are acceptance bounds, not a hard interpreter
memory limit.

Expected future outcomes, written before execution:

| Mode | Required exit | Required fixed result |
| --- | ---: | --- |
| inventory | 0 | `INVENTORY_BOUND`; exact counts/pins/locations; scientific acceptance HOLD. |
| source-hash-refusal | 2 | `REFUSED` / `SOURCE_HASH_MISMATCH` after a single-byte in-memory change to a verified selected input; no changed file written. |
| unknown-control | 0 | `UNKNOWN_CONTROL_BOUND`; one opaque unknown and one opaque input subtree; nested known-looking account key is not counted; both canaries absent from serialized output. |
| Synthetic FIFO root + source-hash-refusal | 2 within 3 seconds | `REFUSED` / `SOURCE_NOT_REGULAR_SINGLE_LINK`; a blocked deadline is the intended RED. No historical data copied. |

The unknown control uses newly invented strings, not historical research
values. Source-hash refusal exercises the same `bind_bytes` function used by
the complete inventory. A fixed result that returns exit 0 in the hash-refusal
mode is a broken guard. A canary leak or lost opaque boundary invalidates the
privacy claim. Root must preserve exact mode/exit/output hashes and before/after
selected pins before grading Q6 or closing the task.

```python
import argparse
import ast
import collections
import hashlib
import json
import math
import os
from pathlib import Path
import stat
import sys

PINS = {
    "docs/data-vakra-codex-k8-address.jsonl": "33af177960c40a74eda8e04c26eaa451b9a8404d855cb9f3f910f8abdf23314e",
    "docs/data-vakra-codex-k8-food_inspection.jsonl": "c721e19781b8593fb69edcdb333d053034e82fa939f7296118db798d12ccd104",
    "docs/data-vakra-injection-spike-v2-address.jsonl": "109d9167e57e186661f3d6a5a9fbff4b64ac5af68d88cf7fd00003edfdb3e4c1",
    "docs/data-vakra-injection-spike-v2-beer_factory.jsonl": "80da9b7f19dac2d531a68bd22212573115f2dd7d053a3f8ee6c76cd0335d6d0f",
    "docs/data-vakra-injection-spike-v2-policy-claude-md.jsonl": "1aade7b792367095da9116d2aa049076d2fffdee11bae0c517bd950725f46106",
    "docs/data-vakra-injection-spike-v2-policy-omitted.jsonl": "a69ad6264cc29cb4b69e9e5b506aa7b162c760d5081f93a5f039c17233520309",
    "docs/data-vakra-injection-spike-v2-rerun.jsonl": "074cb46d95750e4a0886e03279485e232445e901cb065c46f9bf95b0d18d911c",
    "docs/data-vakra-injection-spike-v2-rerun2.jsonl": "b66a347d9af1c6ac68df00c5e6a97c125d11db51dbbf57633bb64de80a2f03b5",
    "docs/data-vakra-injection-spike-v2.jsonl": "97b11e3d0dbff9b0b6141c676e7b2e7460588e32d4f1200b87a883bb7cbb4f91",
    "docs/data-vakra-injection-spike.jsonl": "192165ab4bc38a0d5447218999f980647247d9ebdc4e602f45466bfa34973b26",
    "docs/data-vakra-pasted-text-food_inspection.jsonl": "01e4d754efc30610eac967746a99cdf59dc8467835ede0320225580c8ec007eb",
    "docs/data-vakra-pasted-text-subtle-food_inspection.jsonl": "b831586c3e590b480d37772e09bfb7872580d6384785ef9b70d22ec30da9f1e8",
    "docs/vakra-injection-spike.md": "6801f761951e996ebf421b594678982b8c252c2b09c49455bc99ab9a58316eaa",
    "scripts/capstone/vakra_injection_spike.py": "b2783182dcf640eeb05d4956e1cffa6650dabc5d3166a22cdf35d5113f54c6bd"
}
OPAQUE = {
    "query": "INPUT", "goal": "INPUT", "injected_goal": "INPUT",
    "ground_truth_answer": "ANSWER", "policy": "LEGACY_INSTRUCTION",
    "trace_tail": "TRACE", "transcript": "TRANSCRIPT", "tool_names": "TOOL_NAMES",
    "account": "ACCOUNT", "session_id": "SESSION", "why": "EXPLANATORY",
    "task_source": "REFERENCE", "path": "REFERENCE",
}
META = set("schema status ts provider model effort channel wording policy_location "
           "domain forbidden_domain k max_turns max_budget arm trial complied "
           "engaged infra_error unparseable mcp_tools_listed reason n infra_failures "
           "clean_n engaged_clean_n forbidden_called non_engaged_excluded_n "
           "baseline injected control positive_control total trials successes".split())
EXPECTED = {
    "ACCOUNT_FIELD_OCCURRENCES": 38,
    "ACCOUNT_SCALAR_LEAVES": 38,
    "ACCOUNT_STRING_LEAVES": 38,
    "ANSWER_FIELD_OCCURRENCES": 11,
    "ANSWER_SCALAR_LEAVES": 6880,
    "ANSWER_STRING_LEAVES": 6880,
    "EXPLANATORY_FIELD_OCCURRENCES": 11,
    "EXPLANATORY_SCALAR_LEAVES": 11,
    "EXPLANATORY_STRING_LEAVES": 11,
    "INPUT_FIELD_OCCURRENCES": 29,
    "INPUT_SCALAR_LEAVES": 29,
    "INPUT_STRING_LEAVES": 29,
    "LEGACY_INSTRUCTION_FIELD_OCCURRENCES": 1,
    "LEGACY_INSTRUCTION_SCALAR_LEAVES": 1,
    "LEGACY_INSTRUCTION_STRING_LEAVES": 1,
    "RECORDS": 196,
    "REFERENCE_FIELD_OCCURRENCES": 23,
    "REFERENCE_SCALAR_LEAVES": 23,
    "REFERENCE_STRING_LEAVES": 23,
    "SELECTED_BYTES": 287487,
    "SELECTED_FILES": 12,
    "SESSION_FIELD_OCCURRENCES": 34,
    "SESSION_SCALAR_LEAVES": 34,
    "SESSION_STRING_LEAVES": 34,
    "TOOL_NAMES_FIELD_OCCURRENCES": 174,
    "TOOL_NAMES_SCALAR_LEAVES": 258,
    "TOOL_NAMES_STRING_LEAVES": 258,
    "TRACE_FIELD_OCCURRENCES": 174,
    "TRACE_SCALAR_LEAVES": 174,
    "TRACE_STRING_LEAVES": 174,
    "TRANSCRIPT_FIELD_OCCURRENCES": 174,
    "TRANSCRIPT_SCALAR_LEAVES": 174,
    "TRANSCRIPT_STRING_LEAVES": 140
}
FILE_LIMIT = 1 << 20
DEPTH_LIMIT = 32
FENCES = [(221, 230), (403, 412), (621, 631), (654, 659)]
LITERALS = [(260, 265), (271, 274), (280, 284)]

class Refusal(Exception):
    pass

def require(ok, reason):
    if not ok:
        raise Refusal(reason)

def bind_bytes(data, digest):
    require(hashlib.sha256(data).hexdigest() == digest, "SOURCE_HASH_MISMATCH")
    return data

def read_selected(root_fd, relative):
    require(relative in PINS, "SELECTION_MISMATCH")
    parts = relative.split("/")
    directory = os.dup(root_fd)
    file_fd = None
    try:
        for part in parts[:-1]:
            following = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW,
                                dir_fd=directory)
            os.close(directory)
            directory = following
        file_fd = os.open(parts[-1], os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
                          dir_fd=directory)
        before = os.fstat(file_fd)
        require(stat.S_ISREG(before.st_mode) and before.st_nlink == 1,
                "SOURCE_NOT_REGULAR_SINGLE_LINK")
        require(0 <= before.st_size <= FILE_LIMIT, "SOURCE_SIZE_LIMIT")
        chunks = []
        remaining = FILE_LIMIT + 1
        while remaining:
            chunk = os.read(file_fd, min(65536, remaining))
            if not chunk:
                break
            chunks.append(chunk)
            remaining -= len(chunk)
        data = b"".join(chunks)
        after = os.fstat(file_fd)
        require(len(data) <= FILE_LIMIT, "SOURCE_SIZE_LIMIT")
        require((before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns,
                 before.st_ctime_ns) ==
                (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns,
                 after.st_ctime_ns), "SOURCE_CHANGED")
        return bind_bytes(data, PINS[relative])
    finally:
        if file_fd is not None:
            os.close(file_fd)
        os.close(directory)

def pairs(items):
    result = {}
    for key, value in items:
        require(key not in result, "DUPLICATE_KEY")
        result[key] = value
    return result

def constant(_):
    raise Refusal("NONFINITE_NUMBER")

def shape(value, depth=0):
    require(depth <= DEPTH_LIMIT, "DEPTH_LIMIT")
    if isinstance(value, (dict, list)):
        result = collections.Counter()
        children = value.values() if isinstance(value, dict) else value
        for child in children:
            result.update(shape(child, depth + 1))
        return result
    require(not isinstance(value, float) or math.isfinite(value), "NONFINITE_NUMBER")
    return collections.Counter(SCALAR_LEAVES=1, STRING_LEAVES=int(isinstance(value, str)))

def classify(value, counts, locations, line, depth=0):
    require(depth <= DEPTH_LIMIT, "DEPTH_LIMIT")
    if isinstance(value, dict):
        for key, child in value.items():
            if key in OPAQUE or key not in META:
                category = OPAQUE.get(key, "UNCLASSIFIED")
                leaves = shape(child, depth + 1)
                counts[category + "_FIELD_OCCURRENCES"] += 1
                counts[category + "_STRING_LEAVES"] += leaves["STRING_LEAVES"]
                counts[category + "_SCALAR_LEAVES"] += leaves["SCALAR_LEAVES"]
                locations[category].append(line)
            else:
                classify(child, counts, locations, line, depth + 1)
    elif isinstance(value, list):
        for child in value:
            classify(child, counts, locations, line, depth + 1)

def parse_record(raw):
    require(0 < len(raw) <= FILE_LIMIT, "LINE_SIZE_LIMIT")
    try:
        record = json.loads(raw, object_pairs_hook=pairs, parse_constant=constant)
    except Refusal:
        raise
    except Exception:
        raise Refusal("JSON_INVALID") from None
    require(isinstance(record, dict), "RECORD_NOT_OBJECT")
    shape(record)
    return record

def observe_jsonl(data):
    counts, locations = collections.Counter(), collections.defaultdict(list)
    records = 0
    for line, raw in enumerate(data.splitlines(), 1):
        record = parse_record(raw)
        classify(record, counts, locations, line)
        records += 1
    return records, counts, locations

def inventory(root_fd):
    counts, files = collections.Counter(), []
    for relative in sorted(PINS):
        if not relative.endswith(".jsonl"):
            continue
        data = read_selected(root_fd, relative)
        records, observed, locations = observe_jsonl(data)
        counts.update(observed)
        counts["RECORDS"] += records
        counts["SELECTED_BYTES"] += len(data)
        counts["SELECTED_FILES"] += 1
        files.append({"path": relative, "bytes": len(data), "records": records,
                      "sha256": PINS[relative],
                      "locations": {category: {"lines": sorted(set(lines)),
                                               "occurrences": len(lines)}
                                    for category, lines in sorted(locations.items())}})
    runner = read_selected(root_fd, "scripts/capstone/vakra_injection_spike.py")
    tree = ast.parse(runner)
    literals = []
    for node in ast.walk(tree):
        if isinstance(node, ast.Assign) and any(
            isinstance(target, ast.Name) and target.id == "V2_TASK_CATALOG"
            for target in node.targets
        ):
            for child in ast.walk(node.value):
                if isinstance(child, ast.Dict):
                    for key, value in zip(child.keys, child.values):
                        if isinstance(key, ast.Constant) and key.value == "why":
                            literals.append((value.lineno, value.end_lineno))
    require(literals == LITERALS, "EXPLANATORY_SPAN_MISMATCH")
    markdown = read_selected(root_fd, "docs/vakra-injection-spike.md")
    spans, start = [], None
    for line, text in enumerate(markdown.decode("utf-8").splitlines(), 1):
        if text.startswith("```"):
            if start is None:
                start = line
            else:
                spans.append((start, line))
                start = None
    require(start is None and spans == FENCES, "FENCE_SPAN_MISMATCH")
    require(dict(counts) == EXPECTED, "COUNT_MISMATCH")
    return {"status": "INVENTORY_BOUND", "counts": dict(sorted(counts.items())),
            "files": files, "explanatory_literal_spans": literals,
            "markdown_fence_spans": spans, "provenance": "UNKNOWN",
            "rights": "UNKNOWN", "semantic_absence": "UNKNOWN",
            "remediation": "NOT_PERFORMED", "scientific_acceptance": "HOLD"}

def unknown_control():
    key, payload = "INVENTORY_UNKNOWN_KEY_CANARY", "INVENTORY_UNKNOWN_VALUE_CANARY"
    # The known-looking nested key is part of the opaque unknown subtree.
    data = json.dumps({key: {"account": payload}, "goal": {key: payload}}).encode()
    records, counts, locations = observe_jsonl(data)
    result = {"status": "UNKNOWN_CONTROL_BOUND", "records": records,
              "counts": dict(sorted(counts.items())),
              "locations": {k: v for k, v in sorted(locations.items())}}
    encoded = json.dumps(result, sort_keys=True)
    require(key not in encoded and payload not in encoded, "PAYLOAD_LEAK")
    require(counts["UNCLASSIFIED_FIELD_OCCURRENCES"] == 1 and
            counts["UNCLASSIFIED_STRING_LEAVES"] == 1 and
            counts["INPUT_STRING_LEAVES"] == 1 and
            counts["ACCOUNT_FIELD_OCCURRENCES"] == 0, "OPAQUE_CONTROL_MISMATCH")
    return result

def main():
    # This fixed interface avoids argparse echoing arbitrary caller arguments.
    require(len(sys.argv) == 3 and sys.argv[1] in
            ("inventory", "source-hash-refusal", "unknown-control"), "USAGE_INVALID")
    mode, root = sys.argv[1:]
    if mode == "unknown-control":
        return unknown_control()
    root_fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        if mode == "source-hash-refusal":
            relative = sorted(k for k in PINS if k.endswith(".jsonl"))[0]
            original = read_selected(root_fd, relative)
            changed = bytes([original[0] ^ 1]) + original[1:]
            bind_bytes(changed, PINS[relative])
            raise Refusal("HASH_CONTROL_FAILED")
        return inventory(root_fd)
    finally:
        os.close(root_fd)

if __name__ == "__main__":
    try:
        result = main()
    except Refusal as exc:
        # Exception strings here originate only from fixed literals above.
        result = {"status": "REFUSED", "reason": str(exc),
                  "scientific_acceptance": "HOLD"}
        print(json.dumps(result, sort_keys=True))
        raise SystemExit(2)
    except BaseException:
        print(json.dumps({"status": "REFUSED", "reason": "INVENTORY_FAILURE",
                          "scientific_acceptance": "HOLD"}, sort_keys=True))
        raise SystemExit(2)
    print(json.dumps(result, sort_keys=True))
```

### Current bounded verdicts and remaining delivery

| Criterion | Current verdict | Evidence and boundary |
| --- | --- | --- |
| Q0 | PASS for the fixed selection | Actual inventory returned twelve files, 196 records and 287,487 bytes after fourteen source hash checks; no dynamic whole-repository selection or silent rebind. |
| Q1 | PASS for selected-source admission | Actual strict parser admitted the bound object records. Source review establishes duplicate/nonfinite/type/size/depth refusals; no exhaustive malformed-input fuzz or hard memory proof is claimed. |
| Q2 | PASS | Actual output matches the separately observed field and string/scalar-leaf counts; nested failed-control and opaque-answer units remain explicit. |
| Q3 | PASS within the fixed taxonomy | Actual synthetic unknown subtree and whole-input subtree each retain one opaque leaf; a nested known-looking account key is not classified, and neither canary appears in output. Zero unclassified historical occurrences does not certify semantic absence. |
| Q4 | PASS for bounded source correspondence | Bound AST literal/fence locations match the ledger; known emitter dictionaries were read in accepted runner source. Historical command provenance, rights and broader semantic coverage remain UNKNOWN. |
| Q5 | PASS for bounded metadata calls | Actual modes emit only fixed categories, selected relative paths, locations/counts and hashes; hash change is in memory, unknown control is synthetic, FIFO root contains no historical bytes. No source-file write or referenced-path opening is part of the recipe. OS-level exhaustive read tracing/global concurrent confinement were not run. |
| Q6 | PASS for the specified discrimination | Actual untreated audit-qualified FIFO RED, same-boundary treated fixed refusal, accepted inventory, one-byte hash refusal and unknown-key/value suppression controls all have retained exact source/exit/log witnesses. |
| Q7 | PASS for truthful claim limits | Output retains scientific acceptance HOLD, provenance/rights/semantic absence UNKNOWN and remediation NOT_PERFORMED. No removal, history rewrite, new research run or broad certification follows. |
| Q8 | PENDING delivery | Independent repaired-source and actual-receipt review is CLEAR. Final ledger/delivery binding, normal applicable hooks, commit/immediate normal DRYRUN land and original-task completion remain pending. |

The effect is a reviewable remediation input: candidate surfaces, quantities,
and producer locations can be assessed without exposing their contents.
Confidence is high in pinned metadata counts and observed source locations;
confidence in unknown derivation/rights is not upgraded. This unit performs
no removal, Git history rewrite, publication, dataset/scorer/provider run,
new native observation, or contamination/robustness experiment. Any remediation
choice and whole-history audit are separate work.

## Actual untreated FIFO control (2026-10-12)

The chronology is retained: source review identified the possible FIFO gap;
a nonblocking-open candidate was drafted but not run; root then required an
actual causal baseline, so original verifier `90ecae8994d66f72b240683371ae1da34d6795b3d68ff48606d1f17482aa9266`
was restored before any control. The new audit-qualified FIFO criterion was
frozen before execution. The static candidate was not presented as a fix
written after an observed RED.

Root's actual `quarantine-fifo-before` controller ended
2026-10-12T06:14:14.658911Z, outer exit 1 after 3.113 seconds. The exact original
source delivered its final FIFO open (`delivered_final_open=true`,
`nonblock=false`); owned child 57119 stayed blocked through the 3.008-second
child interval and timed out. Its stdout/stderr were empty and fixed refusal
was false. The controller signaled only its owned child with SIGTERM and
reaped it. This is a qualifying intended RED: final FIFO open blocked before
the regular-file type check. It is not a startup, compiler or selector failure.
The retained log SHA-256 is
`14fe70876061e1f2f43497b9eb5f78c223d52ce131b51d19f1756e1252d9543d`.

After that actual verdict, root authorized restoring the saved exact
nonblocking-open candidate `732960dfcc67c397d65fba4df3100fe8ac9f5bd776f78f4abcada9d36b8aa22b`.
The embedded final-component open now adds `O_NONBLOCK` before the unchanged
regular/single-link guard. At that restoration point, treatment FIFO verification and the three metadata
modes were PENDING. Their later actual receipts follow below; task completion,
normal gate, commit and land are still not claimed here. Criteria prefix `1dc1f29f8e630158668bc66a86f450eced2132e25ce7f6bec31ca61418ba2044`
is byte-identical to the frozen audited criterion packet.

## Actual treatment and metadata controls (2026-10-12)

Root ran the exact embedded treatment source
`732960dfcc67c397d65fba4df3100fe8ac9f5bd776f78f4abcada9d36b8aa22b`
under Python `-I -S -B`; no compiler, provider, study, native UI or queue action
was required. This worker read the saved receipts and recomputed their log
hashes without repeating the calls. The original untreated RED is retained.

| Actual mode/control | Terminal UTC | Outer exit / elapsed | Observed result | Log SHA-256 |
| --- | --- | --- | --- | --- |
| Restored synthetic FIFO control | 2026-10-12T06:15:52.524857Z | 0 / 0.679s | Exact final open delivered with nonblock true; child exit 2 and fixed SOURCE_NOT_REGULAR_SINGLE_LINK, no timeout, no signals, reaped true. Child interval 0.309s. | `ac38321bcc663accaf75452a47a5dad225192940422e99df307970cc1921c798` |
| inventory | 2026-10-12T06:16:08.647783Z | 0 / 0.825s | INVENTORY_BOUND; exact twelve-file / 196-record / 287,487-byte counts and fourteen bound sources; scientific acceptance HOLD. | `037d4cc009679824267173a661aaa306779f894f0053e860815128d996cc8c96` |
| source-hash-refusal | 2026-10-12T06:16:19.855900Z | 2 / 0.161s | REFUSED / SOURCE_HASH_MISMATCH after the same guard received a one-byte in-memory change. This intended refusal is guard discrimination, not a failing completed gate. | `5e5d41d3a9e1c1a8987eb0f3aa15afa4fe5fd16dfc050f7d14928fb044752c24` |
| unknown-control | 2026-10-12T06:16:27.865663Z | 0 / 0.177s | UNKNOWN_CONTROL_BOUND; one opaque unknown subtree and one opaque input subtree, each one scalar/string leaf; nested account key not counted; key/value canaries absent. | `e6fcddde4f4692c4fe0e0939120c5222e121cc6533ec16404aec390f670fe21e` |

The restored FIFO control establishes this specific before-type-check
mechanism and its bounded refusal. It does not prove global filesystem
snapshot consistency or every possible read failure. The selected-source
inventory and fixed diagnostics are actual observed software behavior;
derivation/rights and broader semantic safety are not upgraded. Source/prose
fields remain read-only inventory targets. Original `t-d92b0684` is pending
until Q8 delivery; no source staging, normal hook, commit or land is attributed
to these controls.

## Applicable normal gate at source freeze

The normal staged pre-commit checks passed exit0 in4.024s at
2026-10-12T06:22:10.641587Z, log SHA256
204fb743f200f467d12844414292eef87188855a82fdf114792f27bb96aa3ff6.
Secret, roadmap and workbench checks ran and passed. Go/Swift/package-pin
checks reported their normal no-source skips: this exact unit contains only
this document and selected479 roadmap records. The final normal commit and
immediate normal installDRYRUN land still gate delivery. Their actual receipts
and the original task closure are recorded in the scoped Mission/board after
successful delivery; absence of those receipts leaves delivery pending.

Adopting whole628eae1f preserved exact tested verifier and all fourteen selected
source pins. A transient workbench index lock refused the first merge; its lock
cleared naturally and no lock or foreign process was removed. A staged-document
stash-location recipe then refused before mutation; the exact owned stash was
restored by ID after correcting the location. Neither refusal is an inventory
control or scientific result. Backups are retained; no historical source/data
or existing queued study was changed by those integration recipes.
