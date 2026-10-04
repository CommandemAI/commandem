---
mission_id: m-8feb9153
---

# Campaign discovery -> explicit binding -> shared runtime

Trigger: account-aware discovery offered Campaign destinations, but the choice
ended at an in-memory validation function. Evidence: `CampaignMapping` had no
bridge into the shared Planning binding contract. Change: prepare one exact
Milestone or Projects v2 selection as the existing `--save-binding` request.
No new store, queue, transport, provider permission or automatic runner exists.

## Workflow

1. Use `sync planning --discover-github PROJECT --github-repository OWNER/REPO
   --github-login LOGIN --connection-account ACCOUNT --connection-profile PROFILE
   --json` to collect account-bound read evidence. This is a provider read,
   unlike the two local steps below; run it only for an intended repository.
2. Supply `sync planning --prepare-github-campaign FILE --json` with schema 1,
   that exact `discovery`, `mapping` (durable `campaign_id`, selected
   `destination_kind`, `remote_id`, `evidence_revision`), `local_project`,
   `binding_id`, optional credential Profile identity and privacy mode. `-` reads stdin.
3. Inspect the returned `campaign_binding` object. Submit precisely that object
   to the existing `sync planning --save-binding - --json` only when you intend
   to persist the local binding. Repeating it retains one binding identity.

Prepare checks the exact registered project and a currently present durable
Campaign, never a title or row number. It rejects changed discovery bytes,
unoffered destinations, unsupported read evidence, foreign credential Profiles,
future schemas and Incognito. Local-only deliberately creates no external
binding; it is not an implicit removal of any existing binding.
This metadata-only preparation accepts neither secret values nor credential
references. Delivery authentication belongs to the existing connection setup
and live certification gate, not this local selection step.

The generated binding retains the Campaign/remote identity, repository,
account/Profile and capability revision in the shared Connections contract.
It is import-only metadata with no advertised mutations or writable fields.
Its pull flag is configuration, not evidence that a pull worker is active.
Private synchronization is unsupported until separately certified; read access
does not certify private audience preservation or write permission.

## Evidence and limitations

Deterministic tests prepare and replay-save through the real shared runtime,
check one binding/no outbox, and reject outbound projection. Real-CLI e2e uses
fictional discovery and a fresh local Campaign to prove stdin preparation,
no-write preview, explicit shared save/replay, missing Campaign and wrong target
refusal. It does not contact GitHub.

Discovery is an observation, not signed authentication or a permanent grant.
Its hash binds snapshot bytes, not current permissions. Save-binding remains
the existing explicit low-level setup operation; it does not re-read the local
Campaign or refresh GitHub after preparation. Recheck before saving if either
changed. Concrete worker activation, stale/concurrent remote editing, field
mapping and private-repository live round-trip certification remain open in
Mission 617. Do not retire the existing issue/checklist path from this evidence.

## Authored Campaign preview (local-only slice)

Trigger: accelerate the remaining real-source Planning seams without spending
provider quota or colliding with experiments. Evidence: `--preview-mission`
loads an authored Mission, while Campaigns previously had only an import-only
destination binding preparation. The common planner already supports Campaigns;
the missing mechanism is the authored-source adapter, not another sync engine.

`sync planning --preview-campaign FILE --json` accepts schema 1, an exact
registered `local_project`, a durable `campaign_id` (`c-xxxxxxxx`), `binding`,
`capabilities`, and `operation`. `-` reads stdin. Optional
`expected_source_revision` must equal the freshly read authored Campaign hash;
otherwise reopen the preview. It is not a provider revision or authorization.

The adapter projects title, Why as description, authored status, due and design.
It invents neither a Project parent id nor a roll-up status or recursive Mission
export. Campaign comments are explicitly omitted because collaboration owns
their thread semantics. A content-free omission count/reason is returned; the
full authored Campaign tuple, including comments, binds the source revision.
Consequently an omitted comment edit invalidates a previously reviewed source.
Comments are not shown or merged into the description. Provider field losses
remain the existing common planner's responsibility and stay visible.

Acceptance criteria, written before validation:

- Valid source preview is byte-stable and digest-identical to `--preview` for
  that same projected object; only the selected Campaign is included.
- Unknown/ordinal/title ids, fuzzy projects, duplicate identities, malformed
  manifests, wrong binding owners and unavailable capabilities are refused.
- Source edits, including omitted comment content/timestamps, alter the revision
  and preview digest; supplying the old revision refuses with clean stdout.
- Flags are Planning-only, empty input and combined operation flags refuse.
- Real isolated CLI calls leave the authored manifest and shared operations
  bytes unchanged and never call provider executables.
- Pure preview is not privacy/send approval. Existing shared privacy review
  still rejects Incognito, local-only, and unauthorized audience widening;
  no Incognito override or new privacy policy is introduced here.

Limitations: caller-supplied capability evidence is not a fresh remote probe;
there is no live Campaign write, worker activation, apply-time reread, private
repository certification, or child Mission export. The optional expected hash
binds only this local read. A concurrent subsequent edit requires a new source
read/review before any send; the shared runtime binds supplied reviewed bytes
but does not re-read the authored Campaign. This does not close Mission 617.

Validation: the focused source/CLI tests, existing Mission regression tests,
Planning package race suite, CLI race tests, real isolated Campaign/Mission/
binding e2e tests, existing golden/surface tests, build, vet and diff checks
pass. Valid output matches the common planner digest; invalid ids, stale
comment edits, duplicate ids, corrupt source and conflicting modes refuse.
Roadmap/operations bytes stay unchanged, and Incognito/local-only review is
denied by the existing privacy function. These are local controls, not live
provider permission or delivery evidence. Full-tree integration and handbook
source freshness are owned by the coordinating parent after landing.

Instrument correction: the first e2e draft reused a provider tripwire whose
marker came from an environment variable, but the isolated CLI harness passes
only HOME/PATH. That draft could not prove the marker worked. The final test
embeds a fixture-private marker path, invokes the fake provider as a positive
control, proves it records/refuses, clears that fixture marker, then verifies
all preview calls leave it absent. No real provider or model is invoked.

## Authored Mission comment review (local-only slice)

Trigger: Mission review must disclose deferred authored state and detect source
edits before reuse, as Campaign review already does. Evidence: RED tests showed
Mission comments had no omission and text, timestamp, order, addition and removal
all preserved the source revision and common preview digest. The source revision
envelope bound projected fields and Tasks but excluded the authored thread.

The Mission projector now returns a content-free `mission_comments` omission
with its count and hashes the omitted thread text and timestamps in authored
order. It emits neither thread contents nor timestamps in the response and
does not merge them into the Planning description. Comment synchronization
continues to belong to the collaboration capability. An empty thread adds no
hash-envelope field, preserving revisions for previously reviewed sources
without comments.

`sync planning --preview-mission FILE --json` now accepts optional
`expected_source_revision`, using the same rule as Campaign preview: it must
equal the freshly projected source revision or the request fails before common
preview. Existing callers can omit it. A matching revision produces the same
common digest and byte-stable response; the hash is not a send approval or a
provider capability check.

Acceptance criteria:

- Each of text, timestamp, order, addition and removal invalidates the source
  revision and common digest without changing projected fields or writes.
- Comment contents/timestamps stay out of JSON and text; the omission count and
  collaboration ownership reason remain visible.
- Matching revision replays unchanged. A stale or invalid revision fails, and
  the real CLI leaves stdout empty on refusal.
- Real isolated CLI previews leave authored manifest and pre-existing corrupt
  operations bytes unchanged, never quarantine them and never call a provider.
  The provider tripwire must record and refuse an explicit positive control.

This is a source read/review seam only. No apply-time source reread, remote
comment identity, attachment mapping, live private-repository round trip,
worker activation or retirement of the legacy Issue/checklist path is claimed.
Mission 617 Tasks 3-6 remain open.

## Desktop preview inspection (local-only)

Trigger: the owner asked for visible product progress. Evidence: Planning Sync
rendered only writes/coercions/losses counts; the Swift reader discarded remote
object identity, representation, container field and private-resource evidence.
The authored Mission/Campaign omission envelope was also inaccessible there.

Affordance ledger: existing Binding/Health/Conflict/Receipt sections and adapter
entry remain. Preview summaries gain an Inspect link, rendered as one bounded
document rather than new live rows. A read-only review sheet shows source and
target identity, account/Profile, representation, field values, relations,
coercions, losses, capability evidence and digest. Open preview imports one local
schema-1 CLI preview JSON (at most 2 MiB) without saving, applying or calling any
provider. Authored omissions are displayed only when their source identity,
kind and revision match that preview. A snapshot without source evidence says
omissions are unknown, not zero. Imported bytes are not freshness/permission
proofs or an approval. No send control exists.

The inspector is one selectable attributed document, with 4,096-byte UTF-8
field and 80-item section limits and a 64-KiB document budget. Every
display truncation is explicit and directs the user to the original JSON;
inspection of a clipped document is never presented as a complete review.
File reads/decoding run outside the main thread and error messages do not echo
file paths or payloads. Compatibility previews may omit the additive fields;
the inspector labels those missing rather than guessing a target or posture.

Acceptance: preserve supplied target/representation/privacy metadata; display
all four projection lists and content-free omissions; refuse foreign/stale or
ambiguous source evidence; retain old-schema-1 compatibility; bound file/read
and rendering work; preserve file bytes and create no operations; inspect
normal and blocked/omission snapshots at actual sheet sizes. Whole-Mission
live private delivery and concurrency certification remain open.

Validation so far: 12 focused native tests pass, including non-mutating file
inspection, stale/foreign source rejection, byte-budget and giant-combining-
character controls. Normal and blocked/omission 700-by-840 inspector captures
and the 720-by-720 Planning panel were inspected: mapped values, exact target,
loss reason and source omissions remain legible, with no toolbar clipping.
An intermediate incremental build mixed the previous character-budget module
with newly renamed byte-budget test fields because the correction was made
during compilation; it failed compilation and was rerun against stable sources.
That failed run is not a test pass. The additional ambiguous-source regression
then passed the mandatory full native/snapshot commit gate with the other
controls. The inspector landed as `d94c3daf`; independent read-only review found
no substantive blockers. This closes the bounded desktop-inspection task, not
the Mission's remaining live delivery or concurrency requirements.

Validation: all acceptance criteria pass through focused domain/CLI tests and
real isolated Mission/Campaign e2e (4.499s). Full e2e passes (43.687s), focused
source/CLI race checks pass, and full vet/native Go build/diff checks pass.
The first full Go run failed only the unchanged randomized
`TestHoneypotInputsNeverEnterTheRepo`: generated answer `2` matched the planted
source's `!= 2` through its `= 2` substring check. The isolated test and one
cached full-suite retry pass; the first failure is retained here and no verifier
or research code was changed. No provider, installed artifact or study mutation
was performed by this slice.
