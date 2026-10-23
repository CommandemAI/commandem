---
mission_id: m-2823edae
---

# Matrix capture inspection

## Trigger and evidence

The capture-only product unit records immutable prepared, reviewed and delivered
opportunities, but its recorder intentionally drops observations on refusal,
contention, cancellation or process exit. A successful preview, review or
delivery command is consequently not evidence that its observation was retained.
The owner needs to inspect that capture mechanism without invoking learning,
scanning sessions, repairing its store or changing its state.

The source contract is `internal/matrixlearning/opportunity.go`: its three event
kinds are prepared, reviewed and delivered, its target is
`opportunity_selected_delivered_v1`, and PreparedAt is a declared cutoff rather
than proof of UI exposure. `cmd/commandem/matrix_learning_capture.go` binds
review/delivery to retained preparation and uses an output-first best-effort
recorder. See [the capture contract](matrix-learning-opportunity-capture.md).
These mechanisms establish the need for an observational status surface; they
do not establish inaccurate ranking or a missing usefulness label.

## Approved change and command boundary

The approved slice adds the standalone read-only command:

```sh
commandem sessions --capture-status --json
commandem sessions --capture-status Project --json
```

It reports retained capture evidence. It does not run a fitter, collect labels,
refresh the graph, discover provider sessions, invoke native providers, promote
a model or infer training readiness. It is separate from `--learning-status`.
For a recognized selected capture invocation beginning with `sessions`, a
pure classifier and dedicated parser run before ordinary startup. Incompatible
options and extra arguments are refused before inspection; a leading global
`--all-workspaces` is likewise refused without normalizing it into an inspection.
An explicit false value, a malformed capture boolean, a flag token used as
another option's operand, or a token after `--` is not capture selection. Those
arguments retain ordinary startup and parsing; the no-write inspection claim
does not cover malformed boolean invocations. Ordinary `sessions --help`
without capture selection remains unchanged. Selected inspection accepts only
its optional project and `--json`.

The capture-status branch must precede graph construction, transcript inventory,
provider/Profile lookup and ordinary session dispatch. State paths resolve
through `support.InspectionPath`, including any optional project inventory read.
That resolver inspects the legacy support location in place; unlike
`support.Path`, it does not consume or perform the support-directory migration.

## Read-only store inspection

The inspector reads only an already-existing capture directory. It creates no
root, `.lock`, temporary record, quarantine entry or replacement file. It performs
no cleanup or repair. The approved synchronization permits a read-only open of
an existing admitted `.lock` file and a nonblocking shared flock. It never
creates a missing lock, takes an exclusive writer lock or waits for a writer. It must not call the existing
`Store.locked` or `Store.readEvent` paths: those paths can create a lock file or
quarantine a corrupt owned record.

Directory and record admission retain the capture store's private ownership,
regular-file and final-component no-follow requirements. A symlink, FIFO,
hardlink, wrong owner or wrong mode is not a valid record. Reads are bounded by
record count, per-record bytes and aggregate work; cancellation and context
checks do not promise to interrupt every filesystem syscall. Unsupported
platforms remain categorical refusals, not an empty healthy result.

The output distinguishes a missing store, an admitted empty store, validated
envelopes, incomplete inspection and unsafe or unavailable state. The `complete`
field means the bounded namespace was fully inspected; it is not a health
verdict. An available, complete inspection can still report nonzero
`invalid_records`, `unsafe_entries` or `pending_entries`, so callers must retain
those categorical counts instead of presenting available as healthy. Partial records,
unknown schemas, oversized records, extra fields, bad digests and changed
observations cannot silently become valid envelope counts. This inspection
validates individual typed event envelopes only; it does not admit a linked
training dataset or claim that all referenced stages are present. Existing `.pending-*` entries remain untouched and are reported
as incomplete or capacity-relevant evidence rather than accepted events.

A cooperating writer holding the existing lock exclusively produces a bounded
busy result when the inspector cannot take its nonblocking shared lock. The
persistent existence of `.lock` does not itself prove contention. A missing lock
produces an explicitly uncoordinated snapshot: the inspector may report admitted
observations but cannot certify a cooperating-writer transaction. Detected
changes remain categorical partial/unavailable evidence according to the final
schema. A shared lock coordinates cooperating writers, not hostile namespace
mutation, and cannot certify that arbitrary external writers were idle. Ordinary filesystem
metadata updates caused by reads are outside the application's no-write claim.

## Count scope and project participation

Retained event counts are explicitly global to the inspected capture store.
They are neither project-filtered counts nor a census of ordinary product use.
The existing hash-only envelopes do not provide a safe reverse lookup from a
bare project name to all its historical events. A project argument adds only a
current recorder-participation check for that resolved project.

Current project admission still requires the authoritative project manifest's
literal `[matrix] participate=true` and the existing selector precedence,
including the Cardem exclusion. Unknown or malformed configuration is not
silently treated as opt-in. The inspection writes no preference and reads no
unrelated project's manifest merely to pronounce that project enabled.

The count scope is global to this capture store, not a claim that every retained
record belongs to projects that remain opted in today. Project participation
and global store counts are separate output facts. A
project being enabled does not prove a prior multi-project opportunity was
eligible or retained. A project being disabled does not erase or relabel old
evidence. Neither fact certifies the privacy or retention of historical source
sessions. With no project argument the inspector makes no per-project admission
claim.

## Meaning of the evidence

Prepared counts describe retained preparation; reviewed counts describe retained
effective selection; delivered counts describe retained sealed-delivery evidence.
These are individually validated envelope counts, not a complete-chain count
or a certified linked dataset. The inspector does not validate cross-record
referential integrity. Independent records remain distinct observations even
when transition or payload bytes match. Counts, if partial, carry that
qualification directly in the output.

None of these counts is an exposure denominator, a usefulness score, a
relatedness label, a verified task outcome or readiness to fit or activate a
model. Prepared does not mean shown, selected does not mean useful, and missing
or unselected observations do not become negatives. The recorder's bounded
best-effort policy means the inspection cannot measure its production capture
rate without a separately validated denominator.

## Validation and confidence

The preregistered acceptance must first exercise the real standalone Cobra
command on unchanged production source and retain its expected missing-surface
failure. After implementation it must exercise synthetic prepared/reviewed/delivered
envelopes and contrasting missing, empty, incomplete, unsafe, capacity and
changed-state cases. An opposite must fail if the inspector falsely accepts a
corrupt envelope. Unlinked but individually valid envelopes must retain the
explicit envelope-only qualification rather than imply chain admission. The real command must reject incompatible options before
session/provider work, and a selected-project case must distinguish explicit
opt-in from absent, malformed or excluded configuration while counts remain
global.

Read-only checks compare content, names, modes and support-location placement
before and after inspection, including corrupt records and a missing support
directory. No lock creation, exclusive lock, migration, quarantine or cleanup is permitted.
An existing exclusive writer lock must give a nonblocking busy result; an
existing shared reader is compatible. Missing-lock inspection must remain
explicitly uncoordinated and must not create `.lock`. Synthetic
hostile-final-component controls qualify that boundary; they do not certify
arbitrary ancestor containment or an adversarial concurrent namespace.

The evidence packet `codex-matrix-capture-inspection-20261023` retains two
original missing-flag failures and the healthy research-help opposite. Actual
binary controls then convicted three ordinary-startup mutations (legacy
preferences migration, abandoned incognito deletion and legacy support rename).
A separate leading-global-switch control reproduced a normalization path into
startup and was repaired by strict refusal. The first private matching run also
retained an incorrect new expectation that global exclusion overrides explicit
project participation; only that test was corrected to the existing precedence.
Final normal and race runs have exactly the same 274 test IDs and status tuples: 272 PASS and two explicit unsupported-platform skips each. Fifteen actual binary/reference/design checks pass, including preservation and ordinary-startup opposites. Scoped vet and private build pass; Windows AMD64 and Linux ARM64 are compile-only checks, not runtime certification. Source pins and normal commit gates are recorded in the packet's READY receipt. No installed delivery or production corpus observation is
claimed. Original Mission 592 learning, feedback, research and transfer tasks
remain open.

## Future owner-gated work

An explicit delivered-bridge outcome join is a separate proposal, blocked on its
own owner approval. Existing `bridgefeedback` ratings are useful/distracting/stale;
existing `relationshipfeedback` judgments are related/unrelated/unsure. They are
independent of one another and of the sampled `sessiongraph` training corpus.
The current app supplies whole-bridge content ratings, while candidate-specific
ratings require the CLI. A whole-bridge rating cannot be spread across its
constituent source pairs as if each had been judged.

A future outcome join would need exact opportunity, payload, manifest and
candidate bindings, retained pre-outcome features, explicit scope and correct
last-appended re-rating semantics. It would also need an approved privacy and
participation policy. This inspection implements none of that proposal, no new
label producer and no candidate fitter. UI exposure acknowledgments and online
ship/rollback evaluation likewise remain separate work.
