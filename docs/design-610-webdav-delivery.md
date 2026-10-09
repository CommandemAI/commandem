---
mission_id: m-2fc6d03d
---

# Reviewed WebDAV delivery

## Trigger and mechanism

The owner requested continued Go product work after the file and Git units.
At parent `f683d2ac`, the managed WebDAV adapter passes bounded conformance,
but has no executable caller, saved factory, or durable delivery CLI. Its
constructor depends on a caller-supplied credential resolver and private
revision directory. The existing common capability runtime already owns
review approvals, outbox retries and paginated inbox recording.

This unit connects that adapter to the existing runtime with an exact saved
collection, Profile and credential reference. A private revision sidecar is
derived from the operations store and binding contract. Secrets are resolved
only for actual HTTP requests; CLI credentials come from the explicitly named
environment variable containing a strict username/password JSON object.
Profile remains a logical identity, not certified account isolation.

## Criteria written before implementation

1. Preview validates exact schema, identity, collection, source and privacy
   without credentials, HTTP, operations locks or persistent writes. Plans
   bind all selected destination and source bytes. Wrong approvals, modified
   plans, Incognito, denied privacy and invalid saved contracts refuse before
   creating state, resolving credentials or sending HTTP.
2. Apply consumes only the exact plan approval through the existing capability
   runtime. A real local HTTPS DAV fixture records one accepted conditional
   PUT, portable metadata/body preservation, content-free receipts and exact
   replay. Completed replay and retry do not need credentials or HTTP.
3. A failed/offline request remains in the one durable shared outbox. Reopening
   the store and retrying the same approved operation delivers at most once,
   including a lost response after remote acceptance. Changed requests cannot
   reuse delivery identity or switch collection/Profile/credential scope.
4. Saved Pull reconstructs only the strict provider contract and records typed
   inbox observations through the existing runtime. Repeat polling deduplicates
   and does not grant a remote write baseline or import native content.
5. Existing acknowledged-ETag stale-write and separate-state refusal controls
   remain intact. This unit does not bind an observed ETag into the review or
   certify arbitrary stale reviews, Note ancestry, remote ACLs or Nextcloud.
6. Credential input refuses malformed, duplicate, unknown and case-alias keys,
   oversized values and invalid environment references. Secrets never appear
   in plans, persistent state, normal output or errors. Incompatible CLI flags,
   including explicitly empty/false values, refuse before reading input/state.
7. Sidecar paths stay private and scoped to the exact binding contract; observed
   symlinks, public directories and foreign state refuse without rewriting them.
   No second queue, dependency change, watcher, native source or catalog edit.
8. Focused normal/race tests and independent adversarial review precede one full
   Go test run, vet/build, normal dry-run hooks and immediate land. Record the
   bounded task and causal evidence without closing original Task 4 or Task 7.

The actual controls must discriminate successful delivery from approval,
privacy, stale-baseline and credential refusals. Preserve every failed run.
Only local HTTPS fixtures run here; live services, installation, publication,
provider login and remote credentials are outside this unit.

## Verification

Focused core normal/race controls each pass 50 cases; CLI normal/race controls
each pass 241 cases, with zero failures or skips. The existing standalone
routing controls also pass unchanged. Independent full source and test review
is clear for criteria 1 through 7 within their stated boundaries.

The uncached full Go suite passes 8,445 test events with 20 explicit skips and
zero failures; vet and build pass. Full raw SHA256:
`27a0d38a641e18b79b443a54bd7aed1f77f5fd62c520bf710f007af4666746b3`.
Private evidence is retained under `commandem-webdav-delivery.KF2Wgk`, with
focused logs under `commandem-webdav-core-focused-*` and
`commandem-610-webdav-cli-*-final.log`. Skipped live/provider/browser checks are
not certification evidence. Normal hooks and land remain the acceptance gates.

A separate private source binary completes an actual local HTTPS conditional
create, exact Markdown body and typed inbox metadata checks, wrong-approval
no-I/O refusal, completed replay/retry after removal of the credential value,
and repeated Pull counts 1 then 0. No installed binary or live provider runs.
Its initial fixture stopped with `webdav_request_failed`; the corrected local
fixture explicitly selects its private CA override in the child and passes.
The original transport cause was not logged, so it is not a product failure
attribution. No global trust setting or production source changes for that test.

Retained implementation negatives include an unused test import, a real
first-delivery refusal caused by JSON indentation changing raw contract/payload
comparisons, a positional outbox assertion that ignored ID sorting, and a
public-directory control accidentally made private by its inherited umask.
The serialization correction uses strict typed contract/payload comparisons;
an actual pretty-print roundtrip with attachment size `2^53 + 1` passes while
an adjacent-integer tamper refuses. The two fixture corrections retain all
production permission and scope guards.

Completed replay confidence covers valid accepted operation records. Crafted
completed records without a provider result, malicious same-user state rewrite
and concurrent physical path replacement are not certified by this unit.
Original Mission 610 Task 4 and broad live certification remain open.

## Executable workflow

The standalone CLI uses the existing `sync collaboration` boundary:

```sh
commandem sync collaboration --preview-webdav-delivery request.json --json
commandem sync collaboration --apply-webdav-delivery plan.json --approve-digest PLAN_DIGEST --json
commandem sync collaboration --retry-webdav-delivery OPERATION_ID --json
commandem sync collaboration --pull-webdav-binding BINDING_ID --json
```

The request selects schema version 1, binding ID, logical account/Profile,
canonical existing HTTPS collection URL ending in `/`, a non-secret
`credential_reference`, complete `source`, `operation`, privacy mode and explicit
acknowledgement. The reference names one uppercase environment variable whose
value is a strict object with exactly `username` and `password` strings. Use a
private credential environment; do not put those strings in requests, plans,
shell history, roadmap comments or committed files. No environment value is
read by preview. Environment resolution does not verify that credentials really
belong to the selected logical account/Profile.

Preview JSON is private review material containing the source. Save that exact
plan and approve its outer `digest`; a preview or privacy-review digest cannot
substitute for the plan approval. Apply creates or reuses the exact binding and
retains the approved operation in the common outbox. Retry takes the saved
operation ID, retains its original payload and scope, and respects existing
lease, retry and rate-limit deadlines. Terminal failures require inspection and
a new appropriate review; the command does not reset them or force delivery.

Pull records bounded typed inbox observations and deduplicates repeated scans.
It does not write native Notes/Comments, advance acknowledged write baselines,
poll continuously, register a catalog adapter or create a server collection.
An existing file without the adapter's own acknowledged baseline cannot be
replaced. Attachment references travel as metadata; attachment files do not.

An observed server ETag is not part of the review approval. Concurrent retargeting
during shared Pull, arbitrary delayed local reviews, server ACL certification,
live Nextcloud, collection discovery and conflict-copy UI remain outside this
bounded unit. The original adapter's field, size, ledger and polling limits
remain in force.
