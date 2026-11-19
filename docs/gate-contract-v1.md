# Gate contract protocol v1

Status: frozen foundation for Mission 526. Execution, receipt, Plan, and Monitor
adapters are intentionally subsequent slices.

The normative Go model is `internal/gatecontract`. Cross-layer compatibility
fixtures live in `testdata/gate` and must be consumed by every adapter rather
than re-declared as UI-only types.

Project-owned contracts live under `.commandem/gates/<id>.json`; `default.json`
is selected automatically, as is the only JSON contract in that directory.
`commandem gate show|validate|resolve|preflight <project>` is the canonical CLI
surface. `--file` may select another path inside the project, but traversal or
an external absolute path is refused.

## Envelopes

A contract uses `format: commandem.gate.contract` and `schema_version: 1`. A
result uses `format: commandem.gate.result` and `schema_version: 1`. Preflight
evidence carries its own schema version and always references both a contract
revision and a check-set hash.

Readers ignore unknown additive fields. They may decode a future schema for
display, but v1 code will not calculate hashes or readiness for it. Older
schemas and unknown format discriminators fail explicitly.

## Identity and revision

Contract and claim IDs are stable lowercase identifiers. The contract revision
is `sha256:` plus the lowercase SHA-256 digest of canonical JSON for every
authored contract field, including provenance and review, but excluding the
`revision` and `preflight` fields. Slice order is significant. A check hash
covers the complete authored check; the check-set hash covers the ordered
claim/check pairs.

Editing an authored field makes attached preflight evidence stale. Recomputing
the revision removes preflight evidence when it no longer references the new
revision.

## Required causal boundary

Every completion claim has a statement, at least one named evidence
requirement, and at least one check linked to that evidence. A contract also
states protected inputs, allowed mutation paths, an aggregation rule, a
failure action, provenance, and at least one limitation describing what a pass
does not prove.

Executable checks require a bounded timeout and an expected exit code or test
state. Artifact, diff, and manual-review checks use their corresponding typed
expectation. Control fixtures are content-addressed. A passed preflight is only
coherent when its recorded negative and positive observations equal the
outcomes frozen in the contract.

Real execution (the verifier, `Evaluate`) also sets `COMMANDEM_GATE_CONTROL`,
to `execution`, with an empty `COMMANDEM_GATE_FIXTURE`. A command that must
behave differently under a control therefore branches on a non-empty
`COMMANDEM_GATE_FIXTURE`; a `-n "$COMMANDEM_GATE_CONTROL"` test is rejected by
validation (`ambiguous-control`). `gate preflight --execution` (opt-in; default preflight delivers only the
negative and positive controls and never runs the real command) additionally
runs each controlled check once against the real checkout with no fixture and
records it as `execution` evidence; output reporting a missing path fails
preflight (`execution-missing-input`). A check whose command reads
`COMMANDEM_GATE_FIXTURE` without branching on an empty one is skipped with a
note. The RED or GREEN of that run is not judged. The capstone runbook uses it.
(Mission 1140: a `-n` test sent the real run into the fixture branch
with an empty fixture, so both arms read an empty tree.)

During preflight an executable check receives `COMMANDEM_GATE_CONTROL`
(`negative` or `positive`), `COMMANDEM_GATE_FIXTURE` (the verified local
fixture path), and `COMMANDEM_GATE_CHECK_ID`. Output is secret-redacted,
content-addressed, and capped at 4096 bytes in the contract. Timeouts, missing
commands, unreadable fixtures, and fixture-hash drift are infrastructure
errors; an observed control outcome that differs from the frozen expectation
is a behavioral preflight failure. Preflight updates only the derived
`revision` and `preflight` fields, preserving unknown additive JSON fields.

## Result states

The protocol keeps these states distinct:

- `passed`: the frozen claims and checks passed.
- `rejected`: a behavioral check disproved a claim.
- `tampered`: a protected input changed or disappeared.
- `vacuous`: a check could pass without the claimed behavior.
- `inconclusive`: the available evidence cannot settle the claim.
- `infrastructure-error`: execution did not produce a behavioral result.

Each result retains the exact contract revision, preflight reference,
claim/check identities, evidence references, protected-input findings, and
limitations needed to explain the outcome later.

## Legacy behavior

Flat verifier receipts without a format discriminator decode as
`legacy/unknown-contract`. Known tamper, vacuity, and rejection signals remain
distinct, but an apparent legacy success becomes `inconclusive`: it is never
promoted to an evidence-backed pass because it has no frozen claim or evidence
boundary.

## Compatibility fixtures

- `contract-v1.json`: complete authored contract with its canonical revision.
- `preflight-v1.json`: matching check/control evidence and content hashes.
- `result-v1.json`: claim-level successful result.
- `legacy-receipt.json`: old flat verifier input that must remain explicitly
  legacy and inconclusive.

These are protocol examples, not claims about a live run. Changing their shape
or canonical hashes is a schema migration and requires a new schema version or
an explicitly additive compatibility change.
