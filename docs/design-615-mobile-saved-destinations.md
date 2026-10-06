---
mission_id: m-bf5eb082
---

# Read saved collaboration destinations from mobile

## Trigger, evidence and mechanism

Mission 615 requires native mobile parity, but the phone currently offers
Local Comments without a collaboration catalog or saved-destination screen.
The desktop already consumes a public versioned `CollaborationSyncContract`
library. Its Go producer is content-free and reads saved operations through
`InspectOperationsState`, which upgrades legacy snapshots only in memory and
never creates, rewrites or quarantines collaboration state.

The missing read transport is the immediate blocker. Add authenticated
`GET /api/collaboration` inside the existing web auth and per-IP rate gates.
Reuse the existing `collaborationSyncResponse` envelope, validated
`LoadCollaborationSurfaceWithWatchHealth` producer and schema-1 contract action.
It is the global catalog, not an inferred project-specific or mutation API.
The phone can select exact project reference bytes from this captured read.

## Bounded backend contract

Success returns the same existing content-free global envelope as
`commandem sync collaboration --json`. The handler does not launch a CLI,
provider, model, watcher or subprocess. It does not call store Load/update,
create a lock, migrate durable bytes, quarantine corruption or open
destination content. Watcher metadata is read through the existing separate
health store; its failure stays the existing degraded evidence.

The response uses `Cache-Control: no-store`. Loader or contract validation
failure returns only HTTP 500 and `{"error":"collaboration catalog unavailable"}`.
No private path or state parser detail becomes an HTTP diagnostic. Missing
saved state returns the existing valid empty catalog, not a fake configured
destination. Unsupported methods remain the existing authenticated 404;
unauthorized peers are refused before this handler. Query text cannot select
configuration operations, mutate defaults or retarget the request.

## Acceptance criteria written before source

- Real `ServeHTTP` calls require a valid existing bearer identity. Missing and
  incorrect tokens return 401; authorized POST returns 404 and cannot invoke
  a mutation. Existing rate and security headers still apply.
- The catalog's no-write guarantee covers collaboration operations and
  watcher metadata, not every inherited authentication recovery path.
  Malformed paired-device state must show the existing auth refusal and
  `devices.json` quarantine while collaboration/watch bytes stay unchanged.
- A populated captured endpoint response equals the existing validated loader
  envelope, including exact binding identity and explicit privacy posture.
  Synthetic queued content and non-secret credential references must be
  absent from output, while source/revision and saved configuration metadata
  remain available. No new DTO or provider-specific policy is introduced.
- Missing, current, legacy, corrupt and future saved-state fixtures preserve
  complete tree bytes, permissions and modification times across reads.
  Corrupt/future state returns a fixed no-store error with no partial catalog;
  legacy migration is in memory only; missing state creates no store/lock.
- A separate corrupt watcher-health fixture degrades health through the
  existing producer without erasing the valid catalog or changing bytes.
- Discriminating controls must demonstrate that absent auth routing, a
  changed envelope or use of a mutating store read fails these checks. Any
  control-delivery or draft failure is retained and corrected, not reported
  as a passing gate.

## Native consumer and ownership

The next visible feature is Project detail → Saved destinations → immutable
metadata inspection, with Refresh/Retry, stale, empty and disconnected states.
The separate mobile lane owns the shared-contract import, thin existing HTTP
client seam, exact project selection, demo fixtures and value presentation.
It must preserve duplicate/unknown identities and invalidate late results on
Mac-profile changes. Saved settings are not proof of provider authorization,
current audience or historical execution. Mac file paths are metadata, not
phone file-open actions.

This backend partition owns only a new handler, focused tests, one existing
GET route and this design. Root owns review, serialized gates, bounded Mission
records and acceptance. Mobile editing, setup, removal, recovery, device
certification, provider round trips, installation and deployment remain open.
There is no existing paired-device destination-removal HTTP contract, and
desktop CLI flags alone do not establish mobile mutation authority.

## Focused implementation evidence

Real authenticated `ServeHTTP` controls pass for static and paired-device
bearers, rate-before-loader ordering, unsupported methods, exact existing
envelope parity, content omission and missing/current/legacy/corrupt/future
state preservation. A separate corrupt watcher-health read preserves the
catalog and carries the producer's fixed degraded reason. Eight named test
groups and four state subcases pass without skips.

Independent full-file review found an inherited auth exception before the
catalog handler: `deviceAuther.reloadLocked` calls `loadDevices`, whose
malformed-JSON recovery quarantines `devices.json`. Healthy/missing auth tree
controls do not establish unconditional whole-request no-write behavior.
A direct corrupt-device fixture shows HTTP 401 and byte-preserving auth
quarantine; every collaboration/watch entry remains exact. This slice neither
changes that existing authentication recovery nor certifies it as read-only.

The first populated fixture incorrectly put a Note title on a Comment. The
existing validator refused it. Correcting the fixture to an actual Note
delivered title, body and attachment-name canaries; it did not change the
production read handler or weaken the omission checks.

Three private Go overlays compiled through the real package and proved the
instrument can reject distinct faults. Moving the route ahead of auth failed
on an unauthorized HTTP 200. Substituting the bindings action failed exact
contract-envelope comparison. Introducing the mutating store `Load` failed
tree witnesses for lock/parent creation and legacy rewrite, and exposed
corrupt quarantine plus an invalid HTTP 200 fallback. The unchanged original
source then passed the same complete focused suite. These controls mutate
only private test copies and temporary synthetic state, not registered
workbench source or owner data.

Claim boundary: this is an authenticated read transport for existing saved
metadata. It is not a new provider credential or audience check, mobile
mutation authority, device certificate, server deployment, inventory-size
benchmark or timing guarantee. Existing producer capability/open-work
declarations remain unchanged. Full Go integration, native consumer tests,
review and release acceptance remain separately coordinated gates.
