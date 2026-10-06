---
mission_id: m-bf5eb082
---

# Reviewed removal of unused destination configuration

Trigger: Mission 615's destination setup can create saved configuration, but an
owner cannot undo an unused setup through the product. The create-only store
seam deliberately preserves occupied identities. Source evidence is
`CreateCapabilityBinding`, the shared operations records introduced in schema
v4 (currently v6), and the
standalone setup CLI; none provides a digest-reviewed removal boundary.

The bounded mechanism is an exact review of existing **configuration**, not a
content deletion or a generic store-record deletion API. Only the collaboration
capability is eligible. The review captures the selected full binding contract,
its checkpoint and a SHA-256 proof of the exact operations-file bytes. It never
includes the rest of the store's payloads. A fresh authoritative reread under
the existing store lock must reproduce the whole plan and the explicitly
approved digest before one atomic write removes only the selected binding and
its empty checkpoint. The complete retained operations file is read locally
for proof and validation; that file can contain saved draft/conflict/payload
bodies, which never enter the plan or output. No separate native content store,
destination or provider object is opened; credentials are not resolved. None
of those resources is deleted, authenticated or contacted.

## Acceptance written before implementation

- Preview is deterministic and read-only: no lock, migration, quarantine,
  support-directory creation or destination access. It requires schema 1,
  exact binding ID and the actual stored contract digest.
- An allowed target has no pending **or terminal** reviews, operations, inbox,
  receipts, conflicts, tombstones, drafts, merges or Note conflicts. Its
  checkpoint has blank cursors, no deadline and the configuration's timestamp.
  A blank checkpoint touched by a later empty pull does not prove unused.
- An explicit approved plan removes exactly its binding and checkpoint in one
  write. Every other record is preserved. A replay refuses; no cleanup or
  provider/content action is implied.
- Changed binding/account/Profile/credential reference, checkpoint, history or
  unrelated state invalidates the review. Corrupt, unknown-field, duplicate,
  old/future-schema, missing-checkpoint and ambiguous filesystem artifacts
  refuse without replacing/quarantining the saved state or stale temporary
  file. Locks are the existing local cooperative lock, not a hostile-filesystem
  sandbox or inode compare-and-swap claim.
- Package, Cobra and real-binary fixture controls cover the accepted path and
  refusal bytes. Available fake providers make accidental dispatch observable.
  A deliberately disabled stale-state guard must make a refusal control fail,
  then the restored guard must pass. Concurrent applications have one winner.
- Add the actual validated stored `contract_digest` as an optional schema-1
  binding surface field. Legacy consumers remain valid; a UI must not derive
  this proof from incomplete metadata or enable removal without it.

The CLI contract is `sync collaboration --preview-binding-removal REQUEST|-`
and `--apply-binding-removal PLAN|- --approve-digest DIGEST`, with `--json`.
Requests carry `schema_version`, `binding_id`, `contract_digest`. Response
envelopes keep schema 1 and use `binding_removal_plan` / `binding_removal`;
results correlate `binding_id`, `review_digest`, `removed`. Denied previews have
`allowed: false` with fixed denials, disclosures and optional selected
binding/checkpoint. No removal privacy-mode policy is invented here; this is a
local configuration action, not an outbound approval or account verification.

Confidence is restricted to the fixture-backed Go/CLI boundary. Native UI,
installed tools, live provider behavior, used-binding recovery/deactivation and
the broader Mission 615 remain separate work. Initial RED, calibrated mutation,
GREEN and gate outcomes will be recorded below before handoff.

## Observations and calibrated controls

- Initial package RED: the requested removal API did not exist. A first CLI
  fixture draft also used the read-only inspector's signature incorrectly;
  that test-harness error was corrected separately, not blamed on production.
- The first genuine Cobra apply refused an unchanged transported plan because
  `reflect.DeepEqual` treated stored indented and transported compact
  `json.RawMessage` contracts as unequal. Compare all logical plan fields via
  canonical JSON instead; the raw-file state proof remains byte-exact. Package,
  Cobra and real binary then accepted the exact review and refused replay.
- A saved `SCHEMA_VERSION` / `schema_version` alias control was RED: the typed
  decoder accepts case-folded owned keys, which a later write would erase.
  Exact tag spelling and bounded nesting checks now supplement the existing
  duplicate/unknown/trailing-value decoder without modifying opaque map keys.
- A fabricated stored surface `contract_digest` control was RED. Projection
  now verifies the actual stored proof before emitting the optional field;
  this does not derive a proof from partial UI metadata.
- First calibration attempt bypassed just a comparison's `state_digest` and
  remained GREEN: `plan.digest` also binds that proof, so this was an ineffective
  mutation, not evidence that the guard was disabled. Replacing the captured
  state proof with a constant actually disabled freshness and produced the
  expected RED, `stale review removed configuration`, on a formatting-only
  saved-file change. The constant-proof mutation was immediately restored.
- Valid existing authority lifecycle fixtures retain drafts, inbox, receipts,
  capability conflicts, merges and Note conflicts. Fresh reviews refuse each
  retained category without exporting its bodies. Allowed removal preserves
  independent bindings and their complete retained authority history.
- Independent read-only review correctly qualified the read boundary: complete
  operations bytes are read locally, not merely selected configuration bytes.
  Source help/comments and this design now distinguish body-free output from
  local saved-state proof/validation. No extra content store is opened.
- The reviewer also proposed an unrelated receipt ID containing an unpaired
  UTF-16 escape. The real saved-file preview and fresh-plan apply reproduced
  RED: `malformed saved Unicode accepted and unrelated receipt rewritten`.
  Removal's private decoder now rejects malformed surrogate spelling before
  the lossy typed read. Separate literal U+FFFD, escaped-backslash and valid
  surrogate-pair controls still accept and preserve the unrelated record's
  exact decoded value. Existing readers and persistence schemas are unchanged.

Final focused gates after the Unicode correction are GREEN:
`GOMAXPROCS=2 go test -p 2 ./internal/collabsync ./cmd/commandem ./test/e2e`
with the removal/surface selectors and `-count=1` (1.788s / 0.767s / 38.788s),
and the same selectors with `-race -count=3` (16.541s / 2.881s / 13.876s).
The real-binary fixtures put executable fake providers/dispatch tools on PATH
and verify both their availability and the absence of their invocation marker.
Full project gates and landing remain held pending the parent's fresh slot and
independent read-only source review; no installed binary was changed.
