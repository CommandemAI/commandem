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
