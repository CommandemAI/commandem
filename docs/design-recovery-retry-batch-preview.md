---
mission_id: m-bf5eb082
---

# Selected retry batch preview

Trigger: Mission 615 task 3 calls for dry-run repair and bulk retry. Evidence:
the retained inbox exposes operation identities and original proof digests,
but the existing individual delivery-review engine is not joined to a bounded
selection. A scheduled retry alone does not establish that its original review
can still be reconstructed or that its effective deadline has elapsed.

Mechanism: selection is currently disconnected from the review engine and its
binding checkpoint. This slice connects them through one no-lock operations
snapshot. It adds inspection only; bulk delivery remains separate work.

## Contract written before implementation

`sync collaboration --preview-recovery-retries FILE --dry-run --json` accepts
schema 1, optional standard/strict privacy mode, a bounded list of selections
and a limit. Each selection carries exact `operation_id`, `binding_id`,
`local_revision`, `preview_digest`, `review_digest` and `payload_digest`
copied from the inbox. No provider or directory is inferred. Incognito refuses
before persistent state is inspected.

At most 1,000 selections are accepted; the selected prefix defaults to 20 and
cannot exceed 100. All request identities, proof formats and duplicates are
validated before reading state. Proofs preserve the recorded bare-hex or
`sha256:`-prefixed form and are compared byte-for-byte, without normalization. Remaining selections are explicitly counted.
One validated operations snapshot supplies every selected result. Selections
that are missing, no longer pending or stale are distinguished from a review
that the existing engine refuses. Unsupported or invalid original evidence
does not become a new approval.

A reconstructable review reports only content-free identity/revision/proof
metadata, attempts, effective not-before time and a deadline observation at
the reported timestamp. The deadline is the existing engine's maximum of
retry, lease and binding throttle; its elapsed state never certifies delivery
readiness, destination health or authorization. No bodies, destination paths,
credentials, full contracts, review artifacts or fresh retry-approval digests are emitted.
Opening an individual fresh review remains required before any apply.

The CLI requires true dry-run and JSON flags and refuses every other changed
sync flag, including explicit empty/false values, before stdin or state access.
The real entry point bypasses normal session cleanup, support migration and
plugin dispatch, including invalid mode invocations. Flag text in unrelated
messages must remain text. Errors do not echo request or stored content.

## Acceptance criteria and negative controls

1. A real approved operation failed transiently through the shared runtime is
   reconstructable; effective throttle and retry deadlines are preserved.
   Exact selected identity and proof bytes must be observed in the result.
2. Altered selected proof must report stale evidence, an exhausted operation
   must refuse review, and a queued/terminal operation must not be treated as
   a retained pending retry. A compiling guard-omission mutant must fail the
   stale-evidence assertion; a gate never seen red is insufficient.
3. Requests are strictly decoded and bounded; duplicate/invalid/Incognito
   inputs refuse before persistent inspection. Every irrelevant real flag is
   refused before private stdin; missing/corrupt/future stores remain intact.
4. Actual CLI invocations preserve complete home bytes, inventory, permissions
   and modification times. A seeded abandoned-session directory survives the
   preview; ordinary startup must purge that same directory as the opposite
   control. A forbidden-provider tripwire must be demonstrated red and remain
   untouched by preview. Legacy support state is inspected without migration.
5. No private body, path, credential or contract can appear in JSON or errors.
   Bounded-prefix and omitted-count behavior must be exact.
6. Full unfiltered `go test ./cmd/commandem` and `go test ./test/e2e`, affected
   core tests and normal commit gates must pass before immediate workbench land.

## Confidence boundary

This is a dry-run selection diagnostic, not bulk apply, conflict resolution,
remote repair, live provider certification or a background retry schedule.
Evidence can change after the snapshot; the existing individual review/apply
engine retains its fresh proof, lease and lock checks. No experiment, provider
quota, actual user retry, app restart or installation is required for validation.

## Verification record

Focused core, CLI and actual-binary controls passed. Criterion 1 is witnessed
by operations prepared, approved, leased and failed through the real shared
runtime. Core comparison to the individual review proves the binding throttle
wins over the earlier retry time and deadline equality is elapsed. Actual CLI
output preserves the exact selected proof and revision bytes, attempts and
the individual engine's deadline; its observation time falls between process
launch and return. Destination creation remains absent.

Criterion 2 passed all stale binding/revision/preview/review/payload, missing,
queued, terminal, exhausted and original-audit controls. Removing the binding
and proof checks from the compiling selector made both stale-binding and
stale-payload assertions fail with `review_available`; restoring exact source
bytes returned both to green. The first mutant removed every proof condition
and did not compile because the decoded payload became unused. That compile
failure is recorded, not counted as a discriminating result.

Criterion 3 passed strict malformed/unknown/duplicate/wrong-case/Unicode/type/
oversized JSON controls, every real irrelevant changed flag, required mode
flags and the full-request bounds before persistent access. Incognito with a
corrupt store refused by privacy cause rather than reading the corrupt state.
Criterion 4 passed the complete home inventory/bytes/mode/mtime comparison,
legacy support no-migration and corrupt/future no-quarantine checks. The
provider tripwire correctly exited 99 and wrote its witness before preview;
preview left it absent. The abandoned-session marker survived preview and was
removed by the ordinary startup control. Criterion 5 passed content canaries
and exact prefix/omission assertions.

Initial failures are retained in the local validation logs. The first core
compile assumed the legacy outbox exposed approval proof; the fixture was
corrected to select actual capability proof fields. The first format check
assumed bare digests and rejected real `sha256:` evidence; both existing
canonical formats are now accepted without normalizing selected values. A
privacy-negative fixture removed the operation audit without its paired review
audit and was rejected by store validation; it now removes both together to
reach the intended review refusal. A migrated legacy operation's identity is
read from the migrated snapshot rather than guessed from its original ID. A
content-leak assertion matched the fixed prose word “destination” and was
narrowed to the JSON field; no private path was emitted.

The first actual-binary negative reused a decoded response whose omitted
`not_before` pointer remained populated by Go's decoder. A fresh response per
observation reaches the intended unknown-deadline assertion. The first full
CLI and e2e runs caught a refusal-cause regression for the native Comment
standalone reader. Explicit empty conflicting mode flags now reach that
reader's existing strict pre-input refusal. The new flag's help uses the
ordinary string type label, allowing the real help-inventory control to deliver
an empty string rather than misread the backticked stdin dash as a boolean.
Focused regression checks passed after these corrections.

Criterion 6's full unfiltered final CLI and e2e gates passed (83.576s and
119.156s). The affected core gate passed (`internal/collabsync`, 91.293s, plus
all four Planning packages). Upstream d80b9625 changed only licensing prose
and its roadmap record; the workbench was fast-forwarded with every owned
source/test byte verified after restoring the exact owned stash. The merged
roadmap is validated by the normal commit guard. The normal commit/land
receipts are reported on the Commandem board with the landed SHA. No live
provider, installation or app restart was used.
