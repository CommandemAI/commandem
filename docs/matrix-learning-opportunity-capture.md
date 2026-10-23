---
mission_id: m-2823edae
---

# Matrix product opportunity capture

## Trigger and evidence

The owner expected Matrix to learn from ordinary use. The October 23 source
audit found real preview, review and delivered-manifest paths, but no producer
connecting them to a frozen product learning opportunity. A synthetic fixture
drove the actual Cobra commands on unchanged production source: all three
commands succeeded, while exactly three `CONNECTED_CAPTURE_MISSING` assertions
failed. The default-no-opt-in opposite passed. This establishes a missing
connection, not evidence that the existing scorer is inaccurate.

Coordinator607 approved this capture-only slice, with two explicit additions:
recording requires per-project opt-in, and preview, review and delivery output
must each precede a bounded, best-effort recorder. The earlier proposal for automatic fitting is
not implemented here.

## The recorded contract

`internal/matrixlearning` has a distinct version-1 product contract,
`opportunity_selected_delivered_v1`. It is not a research relatedness row, a
gold judgment, a serving model, or a usefulness rating. Three closed envelopes
retain separate facts:

* **Prepared:** the requesting source identity/revision, prospective destination
  route, candidate identities/revisions, graph/index and participation digests,
  declared opportunity cutoff, and available feature observations.
* **Reviewed:** the effective selected entries in the rendered manifest draft,
  prepared digest and payload/review digests. Budget-pruned checkbox requests
  are not selected entries. Start clean has no selected payload.
* **Delivered:** the existing writer's sealed manifest and actual destination
  namespace/session digest, effective delivered candidates and sealed write
  time, bound to the already-retained preparation and review.

The future destination never replaces the requesting source feature anchor.
Missing preparation or review is not reconstructed after the outcome. Exact
retries are idempotent; changed evidence at the same anchor conflicts. A
current-source candidate may legitimately be selected and delivered, but that
does not turn a self-pair into a relatedness label. Unselected candidates are
not negatives. Prepared does not mean shown to a human, and reviewed does not
mean delivered.

Features have a new product revision and explicit unknown values. Recorded
file/mission overlap describes the frozen graph, not proof a file was read or
edited. Unknown models and unavailable time proximity stay unknown. A branch
or shared-file display weight is never semantic similarity. Only an exact
similarity edge contributes that component; a learned edge uses its recorded
deterministic baseline, with an omitted/zero historical baseline treated as
ambiguous. The candidate's recorded score provenance is separate from a
certified effective serving-backend claim.

## Opt-in, privacy and storage

This new recorder is off on a fresh installation. Each involved project's
authoritative `commandem.toml` must contain literal `[matrix] participate=true`.
The existing copied participation resolver still supplies selector precedence
and the Cardem exclusion. This additional recorder gate does not change
Matrix's existing default participation, graph visibility, memory sharing, or
the owner-approved research policy. No settings are written or enabled by this
change. Unknown, malformed or unresolved configuration refuses recording;
static groups are supported, while selected smart groups are not guessed.

The existing standard-privacy and durable-retention floor is checked before
any recorder configuration reads, directory creation or locks. Strict,
incognito, ephemeral and unknown request policies create no recorder artifacts
or per-identity skip events. Request privacy is not certification of historical
source-session retention. Only already-resolved indexed evidence is used; no
extra transcript scan, prompt copy or provider call is added.

Under the support directory, `matrix_learning_v1` contains private, immutable
typed records. Identity fields retain opaque SHA-256 digests, not raw project,
Profile/session names, prompts, titles, paths or payload text. Digests are
linkable local metadata, not encryption or a claim of anonymity.

The store admits private owned regular files using descriptor-relative,
non-following opens on Darwin/Linux, refuses unsupported platforms, and uses
a nonblocking exclusive lock. Records are at most 1 MiB, with at most 256
records and 32 quarantine entries. Capacity refuses new captures without
evicting evidence. Full JSON/schema/digest validation precedes use. A partial,
corrupt or incompatible owned regular record is quarantined without accepting
a parsed prefix; unsafe symlinks/FIFOs/hardlinks are refused rather than moved
as if owned evidence. Cooperating-writer locks and final-component checks do
not certify arbitrary ancestor containment or hostile concurrent namespace
changes. An interrupted publication can leave a `.pending-*` file. Such files
count toward capacity and can cause later captures to be refused; this unit does
not automatically recover or remove them. Synthetic partial-record and cleanup
controls are not certification of actual process-crash or power-loss recovery.

## Output-first responsiveness and failure behavior

For each normal preview, review and delivery command, its result crosses stdout
before recorder work starts. One shared in-process slot admits at most one
recorder goroutine across all three stages; its caller waits approximately
20 ms, then cancels and returns the original result. A busy recorder starts no
second worker. A missing, locked, corrupt or unavailable store never changes the
normal command result, resends a request, raises a privacy approval, or activates
a model.

Preparation is bound to immutable copies of the already-resolved index and
command inputs. Recording after output does not reload graph features after
selection, substitute a future destination for the source anchor, or backfill a
missing preparation or review from a later delivered result. Retention is checked
before configuration reads, and opt-in admission precedes event-store writes.

Cancellation checkpoints and byte/count bounds do not interrupt arbitrary
regular-filesystem syscalls or `fsync`. A stalled worker can outlive its caller
until it returns or the process exits; while occupied, later observations are
dropped. An observation can be lost on process exit or a slow disk. The 20 ms
caller allowance is a best-effort responsiveness policy for all three stages,
not a guarantee that recording completes, nor a measured production latency
bound. There is no synchronous one-second preparation/review recording path in
the approved shipping design.

## Qualification and limits

The preregistered private evidence packet is
`codex-matrix-opportunity-capture-20261023`. It retains the original three
semantic failures, the healthy default-off opposite, and subsequent invalid
or failed runs. Matching checks exercise real preview/review/deliver calls,
late feature changes, duplicate delivery, failed seals, clean start, absent
anchors, opted-out/stale configuration, content canaries, slow/locked storage,
exact byte/count boundaries and partial-record quarantine. Synthetic controls
prove the recording mechanism; they do not measure real suggestion quality.

No fitting, scheduler, message-passing GNN, online exposure denominator,
automatic promotion, provider call, real corpus run or serving change is part
of this unit. A later fitter must be distinct, local, explicitly opt-in,
resource-bounded and off the request/startup path. Serving activation still
requires its separate owner decision and online evaluation. Mission 592 and
its original training, feedback, research and transfer tasks remain open.

Affected race run `acceptance-r4` lost the review observation in the real-command
healthy stream; `acceptance-r5` lost the delivered observation. Both runs retain
their `CONNECTED_CAPTURE_MISSING` failures, and neither emitted a data-race
report. The exact exhausted I/O step is unknown. These are failed capture
qualification runs, not proof of a data race or successful observation. An
intermediate synchronous one-second preparation/review budget draft was rejected
and is not shipping.

Healthy contract fixtures under race instrumentation use a separately labeled,
generous one-second test-only I/O allowance to check identity and event binding.
They do not certify complete recording under the production 20 ms default.
Separate default-budget slow/locked command controls must exercise output-first
behavior for each stage and the single shared slot without replacing that
default. No assertion or resulting pass means that every ordinary-use event is
retained on a loaded machine or after a real crash.
