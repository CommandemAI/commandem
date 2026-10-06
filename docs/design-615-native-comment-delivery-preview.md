---
mission_ids:
  - m-bf5eb082
---

# Preview a stored Comment for a saved Markdown destination

Status: bounded source accepted on main at
`c840f523d2b4aa91d02bd85915e4c924c8f9c5cf`; installed CLI unchanged.

## Trigger, evidence, mechanism

The source supports exact read-only native Note/Comment capture and reviewed
delivery to a saved push-only Markdown destination. The delivery request still
requires callers to copy a complete Source into JSON. That permits accidental
omission or reconstruction of provenance and metadata. The existing delivery
path explicitly does not verify a supplied Source against native state.

Connect the accepted readers rather than introducing another store or writer.
The unavailable composition is source-proven; no live misdelivery is claimed.

## Bounded change

Add `--preview-native-local-markdown-comment-delivery FILE|-` to
`commandem sync collaboration`. Its schema-1 request contains `binding_id`,
`contract_digest`, `native_source` (the existing exact capture request),
`acknowledged`, and `private_sync_enabled`. Privacy mode has one authority:
`native_source.privacy_mode`. Only local top-level non-tombstone Comments are
eligible; Notes and remote-origin content remain refused by the existing
delivery contract. There is no caller-supplied Source or configuration override.

Validate the selector, schema, binding identity and digest before native reads.
Incognito refuses before either persistent store is read. Capture the exact
current native Comment using the strict, non-recovering reader; pass its owned
Source verbatim to the existing saved delivery reader. Any error returns no
partial capture or plan. Preview never creates locks, migrates/quarantines
state, opens a destination, enqueues, writes content or contacts a provider.

JSON returns the existing `saved_local_markdown_comment_delivery_plan` and
`native_source_capture`. The separate capture proof records one native read;
it is not added to, or represented as authenticated by, the delivery approval.
Plain output omits Comment content and clearly names that temporal boundary.
All failures use fixed, non-echoing messages. Strict bounded input and irrelevant
flag refusal occur before reading input; explicit empty/false flags still count.

The extracted delivery plan can be approved through the existing apply flag.
Apply delivers the approved snapshot, not necessarily the latest native
revision. It does not recheck native state. These two reads are not an atomic
cross-store snapshot, and the capture digests are not signatures. A later
source edit requires a new preview if the operator wants the edited version.
Existing binding claim/retry proof, privacy gates and replay remain unchanged.
No desktop/mobile UI, automatic mirroring, new adapter, provider, background
watch, general freshness guarantee or broad Mission completion is included.

## Criteria written before implementation

1. Real native CRUD plus a real saved push-only binding produces a plan whose
   Source equals the captured native Source, including represented metadata.
   Both stores, directory inventory and destination bytes remain unchanged.
2. Wrong revision, target, artifact kind, missing or corrupt native state,
   mismatched project/binding contract and unsupported shape
   refuse with no partial output or writes. Outbound privacy denials remain
   inspectable blocked plans, never permission to deliver. Incognito refuses even with absent
   stores. Healthy exact selectors succeed as opposite controls.
3. Mutating the returned Source does not mutate the returned plan, and no
   caller-supplied Source is accepted by the strict CLI schema.
4. Actual Cobra and real CLI prove file/stdin inputs, early flag conflicts,
   fixed diagnostics, content-free plain output and capture/plan JSON. Extract
   the actual plan and apply it in an isolated local fixture; exactly one
   managed Comment is delivered without creating/replacing configuration.
5. Prove the original CLI lacks the new flag before wiring it. Existing stale
   native revision controls discriminate rather than merely accepting every
   selector. Run focused normal/race tests, full Go/e2e, vet/build and normal
   commit hooks with installation suppressed. Retain failures and skips.

## Confidence and measured effect

The actual installed baseline refuses the new flag with exit 2 (unknown flag).
The new core, Cobra and real CLI controls pass 200 cases normally and under
race instrumentation. They exercise exact stored revision selection, complete
represented metadata, copy independence, fixed refusals, unchanged state and
destination inventory, privacy denials, and actual extracted-plan delivery.
The delivery control edits the native Comment after preview and proves apply
sends the reviewed older snapshot, not the later edit. Provider tripwires stay
silent. E2E race instruments the harness, not its normally built CLI child.

Two negatives are retained rather than hidden. The first core run stopped in
fixture setup because a disabled-push binding also disabled pull; correcting
only that fixture to a valid pull-only binding delivered the intended refusal.
The first full suite found two existing diagnostic-precedence regressions:
dispatching the new standalone operation first changed which conflicting flag
was named. Moving its dispatch after existing standalone handlers restored
their diagnostics without changing the tests or weakening early refusal.
The unchanged regression controls and new CLI cases then passed 234 cases;
the final combined race selection passed all 293 cases without skips.

The corrected uncached full Go run passes 6,555 named cases, with 20 named
skips, across 133 passing packages and six no-test packages. Every one of its
6,575 case starts has a pass or skip termination. Full vet/build and Linux
amd64 cross-compilation pass on the measured Go 1.27.1 darwin/arm64 host;
this does not certify minimum-toolchain or Linux runtime behavior. Raw runs
and retained negatives are private local verification artifacts.

Validation-before-support-location is source-reviewed, not a dedicated legacy
support-migration fixture claim. No installed-runtime refresh, live provider,
desktop/mobile control, automatic delivery, native apply-currentness or broad
Mission completion is claimed.
