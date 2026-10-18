---
mission_id: m-7aaf3a41
---

# Supplied-byte Swarm evidence observation

## Trigger and measured boundary

The accepted merge planner rejects duplicate RunIDs and equal-latest receipt
ambiguity only when the caller supplies those records. Source inspection found
`agents.LoadStoreAt` indexes runs by RunID, `RecentReceipts` skips malformed
physical lines and ignores Scanner.Err, and derived reports select one receipt.
Those established readers serve state recovery or display. This unit does not
change them, invoke them on owner data, or claim a newly demonstrated exploit.
`Swarm.LoadReadOnly`, declared template capture, task provenance, BuildPlan,
ObserveBranches and Execute already exist and remain unchanged.

The new public `ObserveEvidenceBytes` consumes only explicitly supplied bytes.
It has no path, Reader, callback, registry, clock, process or gate capability.
It records observations; no result admits a run, authenticates source ownership,
certifies a current head, supplies GateRunnable/DiffKnown, or creates a checkout.
No command registration, public renderer, source materialization or execution
bridge is added. The normal self-healing state-reader contract is unchanged.

## Criteria written first and actual discriminators

B0–B6 were frozen before authoring in the author receipt set. They require an
actual semantic opposite, ordered raw preservation, strict framing/schema/key
handling, inclusive budget controls, immutable ownership, and focused gates.
The deliberately wrong new exported API map-coalesced RunID and skipped bad and
blank receipt frames. Actual unique healthy control PASS; duplicate runs became
one instead of two and physical receipt frames became one instead of three:
two intended leaf failures plus parent, zero setup errors, exit1/1.083s.
Matching implementation passed all four nodes in0.486s. This is discrimination
of the NEW capability, not an Execute regression or old reader exploit.

An expanded run initially had88PASS/one failing leaf plus parent. The test
expected `eof` for a truncated array; encoding/json Token actually reported
`invalid_json`. The original run and test preimage are retained as an invalid
fixture expectation. Only that expectation changed for this finding. The
calibrated expanded suite had90PASS/0FAIL/0SKIP in0.601s. Final package/race and
normal commit outcomes are recorded separately after their actual terminals.

## Raw observations and immutable access

EvidenceBytesRequest has Swarm, Agents and Receipts inputs, each with Provided
and Bytes. Not-provided differs from empty supplied input. Empty supplied JSON
is invalid; an empty supplied receipt log is a valid zero-frame observation.
Bytes supplied while Provided=false are diagnosed and never interpreted.
Bounded inputs become owned immutable strings before interpretation; hashes
cover that snapshot. Result storage and identity maps are private. Source,
row and diagnostic collection getters copy slices; scalar/string getters do
not expose mutable byte/map aliases. No result stores a mutable success packet.
Caller concurrent mutation during the call is not synchronized or supported.
A digest identifies bytes, not their authenticity, source-file extent or age.

Rows retain raw bytes, offsets and ordered identities without joining, filtering,
choosing a latest receipt, normalizing text or collapsing duplicates. Identical
rows, conflicting RunIDs, null/nonobject rows and unrelated projects remain
visible. Missing fields remain absent through Identity(name)'s boolean; present
empty strings remain present. Missing arrays are diagnosed, not fabricated as
file absence; null/wrong-typed arrays are invalid. Array row ranges include the
original JSON value bytes; JSONL frame ranges include LF when present.

JSONL `a\n` has one physical frame, `a\n\n` has two including blank, and the
terminating LF adds no phantom third row. A nonempty tail without LF remains
one explicitly unterminated row even if its JSON parses. No identity is
projected from an unterminated frame. PayloadEnd excludes LF and preserves CR;
CR is permitted as JSON whitespace during parsing, never removed from raw.
Blank JSON-whitespace frames retain a diagnostic; non-JSON Unicode whitespace
is invalid JSON. Malformed middle/tail frames survive as raw diagnosed rows.
Source State=observed describes supplied framing/known schema, not every row's
validity, a file snapshot, accepted completion or a gate verdict. Inspect row
findings too. Invalid sources may retain diagnostic partial frames. Any budget
failure clears every source's row/identity projections request-wide; remaining
raw/diagnostics are not a consistent or admissible semantic snapshot.

## Versions, canonical identities and unknown gates

The pinned observation profile supports Swarm schema0..1 and agents envelope
schema0..2 (private agents writer constant2, as inspected on accepted4967508).
Absent schema is observed historical0; null, noninteger, exponent, fraction,
negative including-0 and integer overflow are invalid. Unsupported future
schemas retain raw bytes/diagnostics without typed rows. Canonical array counts
are still bounded before unsupported projection. This profile cannot rewrite
state or strip future fields. Receipt rows have no invented top-level schema;
the `commandem evidence` export's schema1 is a DIFFERENT envelope.

Canonical fields are Swarm schema_version/id/workers, agents schema_version/runs;
worker id/project/run_id/branch; run run_id/project/swarm_id/swarm_worker/
worktree_branch; receipt run_id/project/swarm_id/swarm_worker/branch. Identity
text is exact and case-preserved. Duplicate decoded object keys anywhere,
including escaped spellings, invalidate JSON interpretation. Critical case
aliases diagnose instead of overriding canonical text. Critical nonstring or
unpaired-surrogate values yield no identity map for that row. Object keys must
have valid scalar string escapes before comparison. Proper surrogate pairs,
ordinary escapes and unknown additive fields remain observable. Raw invalid
UTF-8 is diagnosed. Unknown string values remain uninterpreted raw data;
unknown nested content still consumes all structural budgets.

No full AgentRun/Worker/Receipt/GateResult decode is necessary. In particular
GateResult's contract revision/run id/status and a receipt branch name do not
prove which current OID was graded. Legacy, current, future, unknown or
apparently passed gate payloads stay raw, never head-bound approval. Unknown
fields are retained in the raw source, with no reserialization or RMW path.

## Fixed inspection budgets and limitations

*16MiB per provided source,32MiB per request, checked before any payload copying
 or hashing. Byte overflow retains only lengths/findings, never the payload.
*1MiB per physical receipt frame including LF;256 worker rows;4096 run rows;
 4096 physical receipt frames, counting blank, malformed and duplicate rows.
*JSON container depth128 inclusive (root container depth1);262144 JSON token
 visits request-wide inclusive. Opening/closing delimiters, every object key
 and each string/number/bool/null scalar count once. Unknown nested data counts
 equally. Exact and+1 controls include aggregate tokens across sources.

These are decoder inspection bounds, not limits on legacy writes. Structural
limits are checked during/after bounded token parsing; input byte caps alone
are not hard heap, stack, allocation, total CPU or caller-allocation guarantees.
The token tree and decoded token strings allocate within admitted input/work,
so the decoder does not advertise a32MiB heap ceiling. No generic Reader or
filesystem operation exists: file identity, EOF, FIFO replacement, concurrent
growth and cross-file consistency require a separately granted capture unit.
No atomic snapshot/CAS, gate runnable proof, current-head receipt binding,
source ownership or merge readiness is established here.
