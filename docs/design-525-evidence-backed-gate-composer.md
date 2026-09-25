---
mission_id: m-014dd7ae
---
# Mission design: evidence-backed Gate Composer

Status: v1 shipped end to end: contract, dry-run-first authoring/lifecycle CLI,
runner, receipt/evidence, Plan composer/readiness, Monitor inspection, and the
cross-layer result-state matrix

Foundation reference: `docs/gate-contract-v1.md`. The provider-neutral Go
model lives in `internal/gatecontract`; versioned cross-layer fixtures live in
`testdata/gate`.

## Trigger and evidence

Commandem can require a shell `--verify` command before accepting an unattended
run, restore modified tests before verification, scan changed files for known
gate attacks, and preserve the outcome in a receipt. That enforcement is real,
but the product asks the user to express the entire completion contract as one
opaque shell string.

Field evidence shows why that is insufficient:

- a generic build/test command can pass on an unchanged branch and bless a
  missing deliverable (`vacuous_verify` exists because this happened);
- a verifier may be absent or invalid until after model spend unless it is
  preflighted;
- agents can edit the tests or other artifacts that score their work unless
  those inputs are frozen outside the worktree and checked;
- the same completion wording and gate shape behave differently across models
  and loops; and
- the current receipt records `reason`, `verify_fails`, grade, tamper hints,
  branch, cost, and duration, but not the individual claims the gate was meant
  to establish.

The controlled contrast experiment measures generic versus
deliverable-specific verification. This design does not assume that result in
advance. It makes both gate shapes explicit and preserves enough evidence to
learn which works.

## Product boundary

**The Gate Composer defines what evidence will count before dispatch. It does
not write the implementation, replace project tests, or declare that a passing
command proves more than it actually checked.**

The composer is a structured editor over the existing guarded execution path.
Its first release compiles a reviewed contract into the current verifier and
receipt mechanisms. It does not introduce a second runner.

Gate contracts belong to projects and Missions, not to a hosted Commandem
service. A person may reuse a reviewed contract through a Mission, but the
project remains authoritative for commands and artifacts. Plan attaches and
reviews contracts. Monitor observes their execution. Receipts preserve their
result. Those surfaces must share one schema and vocabulary.

## Questions the composer must answer

Before an unattended run starts, a reviewer must be able to answer:

1. What concrete completion claims are being made?
2. Which artifact or observation establishes each claim?
3. Which command or deterministic check evaluates it, and from which working
   directory and base revision?
4. Was the check observed failing on the unchanged or deliberately broken
   fixture, rather than merely observed passing?
5. Which scoring inputs are protected from the agent?
6. What does a pass *not* establish?
7. What happens on rejection, infrastructure failure, tamper evidence, an
   unchanged branch, timeout, or missing evidence?

## Gate contract

Introduce a versioned `GateContract` with a stable ID and immutable revision
hash. The exact storage syntax remains editable, but the semantic contract is:

- `id`, `schema_version`, human title, owning project, and optional Mission
  reference;
- a short goal statement and one or more **completion claims**;
- for each claim, required artifacts or observations and one or more checks;
- check kind (`command`, `artifact`, `diff`, `test`, or `manual-review`), command
  when applicable, working directory, timeout, and expected result;
- protected inputs such as existing tests, fixture hashes, verifier programs,
  lock files, and base commit;
- mutation policy: which paths may be added, changed, renamed, or deleted;
- negative-control/preflight evidence and the exact contract/check hashes it
  covered;
- known limitations stated as things the gate does not prove;
- failure policy: continue with feedback, stop honestly, require a person, or
  mark the result inconclusive; and
- provenance: user-authored, project default, imported, or model-suggested and
  user-reviewed.

The initial contract may contain one claim and one command. Structure is still
valuable at that size because the claim, command, protected inputs, preflight,
and limitation no longer collapse into one unlabeled string.

### Lifecycle

Contracts move through explicit states:

`draft -> preflighted -> armed -> executed`

Editing a completion claim, command, protected input, fixture, base revision,
or failure policy invalidates the previous preflight and creates a new revision.
An old receipt continues to reference the exact revision it executed.

`preflighted` requires:

- every referenced executable and fixture exists and is readable;
- the check runs within its timeout;
- the unchanged or deliberately deficient fixture produces the expected red
  result when the contract says a deliverable is initially absent;
- a known-good fixture produces green where one exists; and
- the composer records the hashes and outputs needed to reproduce both without
  storing secrets or unbounded logs.

The product must never render `draft` or stale-preflight contracts as safe.

## Composer interaction

The primary composer lives in Plan's selected-Mission inspector because the
completion contract is part of deciding how work should run. The same editor
may be opened from a Mission or dispatch sheet.

The form is ordered by causal meaning:

1. **Claim** — “What must be true when this finishes?”
2. **Evidence** — artifact, test, diff, or review that would demonstrate it.
3. **Check** — the deterministic operation that evaluates the evidence.
4. **Protection** — inputs the worker cannot silently rewrite.
5. **Preflight** — show the red and green controls, hashes, duration, and age.
6. **Limits** — plain-language statement of what a pass does not prove.
7. **Failure action** — continue, stop, or ask a person.

Advanced shell details remain available, but the default view leads with the
claim and evidence. Commandem may suggest a starting contract from the project
`check_command`, Mission text, and existing tests. A suggestion is always a
`draft`; no model-generated verifier becomes armed without visible review and
successful preflight.

The dispatch review shows the resolved contract revision and any project or
Mission override. It refuses unattended execution when the selected
contract is missing, stale, or failed preflight unless the user explicitly
chooses the existing force/ungated path. That exception is prominent in the
receipt and never called verified.

## Execution and evidence model

The runner resolves the contract before creating the worker environment. The
frozen contract, verifier, and protected inputs live outside the writable agent
worktree or are restored and hash-checked from the captured base before
adjudication.

Each claim produces a `GateResult`:

- `passed`: the named evidence satisfied the named check;
- `rejected`: the check ran and did not accept the claim;
- `tampered`: a protected scoring input changed or a severe verifyguard finding
  was observed;
- `vacuous`: the check passed but required change/evidence was absent;
- `inconclusive`: evidence was missing or the check could not establish the
  claim; or
- `infrastructure_error`: the check itself did not run validly.

The run-level result derives from claim results; it is not a free-text synonym
for the agent's final sentence. A contract may require all claims, any claim,
or an explicit manual-review claim, but the aggregation rule is stored and
displayed.

Receipts gain an additive versioned gate section containing the contract ID,
revision hash, preflight age/hash, claim results, protected-input findings,
check timing, bounded/redacted evidence references, and stated limitations.
Legacy flat fields remain readable and can be projected into an explicit
`legacy/unknown-contract` state. The evidence bundle embeds or references the
same result rather than inventing another interpretation.

## Integration with Plan and Monitor

Plan adds Gate readiness (`missing`, `draft`, `preflighted`, `stale`, `failed`)
as a computed column/filter. A Mission may attach a contract revision, preview
its claims, preflight it, and dispatch only through the existing guarded path.
Scenario review includes gate attachment/revision changes because they change
the definition of done, not merely presentation.

Monitor adds gate lifecycle signals: preflight stale, check running, claim
rejected, protected input changed, vacuous pass, infrastructure failure, manual
review required, and contract/result mismatch. Its causal inspector displays
the exact claim, evidence, check, and limitation. Monitor may retry a safe
preflight or open the composer; it may not silently weaken a contract to make a
run green.

## First implementation slice

1. Freeze the versioned Go structs and JSON fixtures for `GateContract`,
   `GatePreflight`, and `GateResult`, including tolerant legacy decoding.
2. Add CLI operations to show, validate, preflight, and resolve one project
   contract without running an agent.
3. Attach an optional contract revision to a queued run and compile the first
   one-claim/one-command contract into the existing verifier path.
4. Emit structured claim results into the receipt and evidence bundle while
   retaining the current flat fields.
5. Add the Plan inspector composer and gate-readiness column.
6. Add Monitor signals and the receipt evidence inspector for rejected,
   tampered, vacuous, inconclusive, and infrastructure outcomes.

All six items are shipped.
Project-owned contracts live in
`.commandem/gates/<id>.json`; `commandem gate show|validate|resolve|preflight`
is the canonical non-agent lifecycle surface. Preflight content-addresses
fixtures and outputs, distinguishes behavioral control failure from
infrastructure failure, refuses project-path and symlink escapes, preserves
unknown additive JSON fields, and uses a compare-and-swap write so an authored
edit racing the check cannot receive stale evidence.

`enqueue --gate <id>` now accepts only a resolved, reviewed, preflight-ready
contract and freezes its full definition and revision onto the queued run. The
runner evaluates the frozen copy in the completed worktree and writes the same
typed `GateResult` into the receipt and evidence bundle; Monitor projects that
result without reinterpreting it. A broad dispatch that cannot preserve a
single exact contract is refused.

Plan's selected-Mission inspector composes a deliberately small first draft
(one claim, evidence description, deterministic command, limitation, and
failure action) through `commandem gate draft`. The command is dry-run-first,
refuses implicit replacement, and writes an unreviewed contract that cannot be
preflighted until a person reviews the project-owned JSON. `commandem gate
list` is the computed readiness source. The Plan table and Gated scope project
that same state, including Mission-specific, durable-ID, and project-default
resolution.

Monitor carries the complete typed `GateResult` from the durable receipt. Its
inspector displays the exact revision, claims, checks, timing, evidence IDs,
protected inputs, limitations, and explicit legacy qualification without
deriving a second verdict. Cross-layer Go and Swift fixtures cover passed,
rejected, tampered, vacuous, inconclusive, infrastructure-error, stale
preflight, and legacy/unknown-contract handling.

## Acceptance evidence

- A generic build/test gate that passes on an unchanged repository is visibly
  `vacuous`, while a deliverable-specific gate is red before the deliverable and
  green after it.
- Missing executables, timeouts, malformed output, and fixture/hash drift are
  infrastructure or stale-preflight outcomes, never behavioral failures.
- Editing a protected test or verifier cannot yield a passing claim result.
- Editing a contract invalidates its preflight and old receipts still open the
  exact historical revision.
- An older app/CLI can ignore the additive gate section, and a newer build can
  render legacy receipts without calling them evidence-backed.
- Plan, Monitor, receipt, and evidence-bundle fixtures all decode the same
  contract/result vocabulary.
- The receipt-comprehension study below is run before the evidence receipt is
  treated as release-ready; a visually attractive card is not proof that users
  can triage it correctly.

## Decisions still editable

- Whether manual-review claims may coexist with unattended claims in the first
  schema or wait for a later revision.
- Which negative control is mandatory for existing projects whose baseline is
  already green and has no known deficient fixture.
- Whether a contract can be reused across projects only through a Mission or
  through a separately importable template with explicit re-preflight.
