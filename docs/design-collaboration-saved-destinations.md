---
mission_id: m-bf5eb082
---

# Saved collaboration destinations

## Trigger and evidence

The owner asked for independent product progress while another lane owns the
Matplotlib preflight. The collaboration catalog already supplies saved binding
metadata. Swift now decodes those identities for delivery inspection, but the
adapters panel still has no inventory of saved destinations. An idle binding
without a delivery is therefore invisible in the app. This is a presentation
gap, not evidence of a missing provider or broken delivery.

## Bounded product contract

Add a read-only Saved destinations section to the existing Collaboration
adapters panel. One bounded native document lists up to 80 catalog entries,
including partially readable records. Selection opens an immutable inspection
captured from the same catalog snapshot. No new command, binding writer,
credential lookup, provider call, retry, watcher or store is introduced.

Show the recorded binding ID, project, provider, account/Profile, container,
direction and authority. Optional content-free record metadata may show the
capability revision, creation/update times and whether a credential reference
is configured. A stored reference does not prove credentials are present,
authentication works or current access is authorized. These are current saved
settings, never historical execution-account receipts.

Missing or incompatible metadata stays explicitly unknown. Missing/empty or
duplicated binding IDs must not select a convenient account or container as
the unique destination. Counts describe recorded catalog entries, not healthy
connections, certified providers, active workers or an authorized audience.
The catalog does not expose audience/retention evidence, so neither is inferred
from the provider, direction or container. Local only remains the authoritative
default, not an inference from an empty list.

Raw identities remain unchanged in the decoder. Rendering escapes controls,
Unicode separators and bidi/format characters before scalar-safe byte bounds.
Keep each displayed value within 2048 UTF-8 bytes and each document within
24 KiB, with explicit clipping/omission disclosure. Local selection links use
opaque, snapshot-local entry keys rather than interpolated provider identities.
Unknown links are consumed without opening an external application.

## Affordance ledger

New: inspect an idle saved destination without locating a delivery first.
Retained: selectable/copyable metadata, the adapter capability browser, privacy
posture, watcher health, reviewed recovery and existing refresh behavior.
No configuration action is advertised by this read-only slice. No composed
per-binding cards or unbounded row tree is added to the scrolled region.

## Acceptance and confidence

Focused native tests must exercise complete/legacy/incompatible records,
duplicate/empty identity, captured inspection stability, local-link rejection,
credential-reference unknown versus false, Unicode field-spoofing controls,
and discriminating per-field/whole-document/80-entry bounds. Retain rendered
panel and complete/unknown/ambiguous inspection fixtures and inspect their
pixels. Run the mandatory full native/snapshot commit gate before landing.

This advances Mission 615's setup/catalog visibility, not its full certification
or editing tasks. Live/private-provider, migration, physical-device and release
gates stay open. Source, installed-artifact and running-process acceptance must
be reported separately; do not replace the research CLI or restart chats.

## Source acceptance, 2026-10-05

Landed as `840d006b`. Final focused native checks passed 28 tests, including
10 new Saved destinations controls, with zero failures/skips. The full
mandatory native/snapshot commit hook passed; its hidden output does not
support an exact full-suite test count. Both retained render catalogs completed
successfully with 225 PNGs each. Implementer and integration owner inspected
the final panel and complete, unknown and ambiguous inspection captures.

The first pixels exposed links that looked like plain bold text. Leading
navigation chevrons and concise selection instructions made inspection
discoverable; final heading/link assertions and fresh captures passed. Independent
review accepted both the contract and this presentation-only correction.

Idle saved entries are now inspectable without delivery history. The bounded
inventory, immutable selected metadata, opaque local links, full-catalog
duplicate detection, explicit unknown credentials/audience/retention, and
unchanged Local only default were retained. No writer, provider call or
background worker was introduced.

Mission 615 Task 13 (`t-02137940`) is complete at source acceptance. Original
Tasks 1-8 remain open for setup/editing, parity and live/device certification.
The installed app and research CLI were not changed by this landing. Installed
or running-process delivery requires a separate coordinated app-only update;
the CLI remains pinned and no experiment or chat was restarted.
