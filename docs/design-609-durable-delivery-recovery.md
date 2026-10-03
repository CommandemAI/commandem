---
mission_id: m-db5d3c91
---

# Durable delivery recovery

Mission 609 `m-db5d3c91`, with Mission 608 desktop integration.

## Cause and boundary

Trigger: continue release work without replacing the CLI serving the running
experiment. Evidence: Sync Activity retained the operation, approval, retry
deadline and failure, while `LocalCommentThreadModel.pendingMarkdownPlan`
existed only in memory. Its retry instruction required a sheet that no longer
existed after relaunch. Mechanism: durable delivery evidence was not connected
to a product-owned recovery operation.

Recovery uses the existing Connections capability outbox, review, binding,
lease and receipt. There is no new queue, persistent preview store, preference
payload or background retry loop. A fresh CLI reconstructs a review from the
exact approved operation. The human explicitly chooses the original revision;
later local edits are not included. No native comment is edited or duplicated.

## Contract

`sync collaboration --preview-delivery-retry FILE --json` accepts schema 1,
`operation_id`, optional `privacy_mode`. `-` reads stdin. Preview refuses
Incognito before reading persistent state. Missing/corrupt/newer-schema state
is not created, quarantined or rewritten by preview.

Schema-1 `delivery_retry_plan` discloses destination, account, Profile,
source/revision, operation, original privacy mode/audience, prior attempts,
lease/rate-limit/retry deadline and original preview/approval digests. Redacted
display is bounded to 16,000 Unicode characters **after** redaction. The review
digest binds all full operation values, current binding and throttle evidence,
not just display text. Merely opening recovery never attempts delivery.

`--apply-delivery-retry FILE --approve-digest DIGEST --json` rechecks the exact
artifact and compares its evidence under the **same lock** as the selected
operation's lease claim. Changed attempts, payload, binding, capabilities,
approval or deadline refuse stale authorization. Active leases, future retry
deadlines and binding-level rate limits remain binding. Expired leases recover
only the selected operation. The default eight-attempt ceiling is not lifted.
Terminal operations are inspected through receipts, never resurrected.

Delivery runs through the existing capability adapter seam with the same
operation/idempotency identity and original privacy audit. No enqueue or
SaveBinding occurs. Completion is confirmed only from the durable `done`
result, exact operation/binding/preview/approval identities, and nonempty remote
identity/revision. A network/filesystem failure remains in Sync Activity.
Reapplying an already-completed retry refuses rather than starting another write.

## Desktop

Sync Activity offers **Review original delivery** for nonterminal operations.
The sheet identifies audience, Profile, original revision and deadline; renders
approved fields in a bounded native document; and requires **Retry original
delivery**. It forwards the exact CLI artifact and digest, without deriving
provider policy or persisting content in UserDefaults. CLI errors remain
visible. Failure/mismatched receipts retain review; only an exact successful
receipt closes it and refreshes the shared catalog. Typed decoding rejects
boolean-as-integer schema/attempt values and number-as-boolean creation flags.

Snapshot `00l-delivery-retry-review` covers the sheet and a not-due failure;
`00j-collaboration-recovery` covers its entry point. This is not a window-layout
or live-provider certification claim.

## Supported and deliberately unclaimed

First support is Local Markdown: its exact filesystem namespace, account and
Profile are present in the durable binding. No credential or folder is guessed.
Mapping/capability revisions and original compatible privacy evidence are
required. Legacy operations without privacy audit require a fresh review.

GitHub's historical write request includes `state_dir`, which is not in its
generic durable binding/payload. Reconstructing it from an account label would
invent delivery configuration. These and other providers refuse visibly until
their adapter recovery contract is durable. This slice does not relax the
GitHub private-resource gate, add tracker setup, or certify physical mobile use.

An Obsidian-compatible managed folder remains a Local Markdown namespace.
Historical outbox evidence does not persist the optional original vault marker
check; recovery proves the bound folder, not Obsidian app/plugin/Sync health or
continued `.obsidian` presence. External folder replication is outside
Commandem's privacy boundary and is disclosed.

## Verification and confidence

Core tests cover fresh-process reconstruction, no-write preview, exact approval,
deadline ageing without digest churn, live/expired leases, attempt ceiling,
privacy/audience/capability denial, mutation-under-claim-lock refusal, UTF-8
bounds/redaction, visible real filesystem failure, and unrelated queue isolation.
The isolated actual-CLI e2e seeds a real failed reviewed operation using the
shared runtime, reopens it in a new invocation, applies the approved artifact,
and proves one operation/review/receipt/artifact with unchanged idempotency.

Swift tests cover exact stdin/flag forwarding, operation substitution,
unsupported-provider disclosure, retained review on not-due failure, receipt
identity/state/schema/type negatives and bounded display. An initial old
guidance assertion expected the discarded in-memory-plan wording and failed;
it was updated to require the durable-recovery wording. Additional negative
tests correctly exposed the adapter's permanent invalid-folder classification,
lowercase redaction marker and canonical JSON digest semantics; fixtures were
corrected to assert those contracts and hidden-value substitution, not whitespace.
The full Go gate also required the design's stable Mission front matter, which
was added. No gate was skipped.

Full gates and inspected pixels are recorded in the Mission when verified.
Mission 609 remains current until remaining provider/device acceptance has real
evidence. This design is not a claim that every sync adapter is release-certified.
