---
mission_id: m-1f3437bc
---
# Mission 573 follow-up: durable announce outcome receipts

## Trigger

An addressed `commandem announce Commandem --to claude --from codex --yes`
reported success, but no note was visible in Claude's lane. The sender could
not tell whether the watcher delivered, drafted, skipped, or expired it.

## Evidence

The CLI currently returns after writing one file per target under `announce/`
and says only `Staged an operator note`. The macOS `AnnounceWatch` later
computes one of four outcomes in memory. It then removes the staged file for
all four outcomes. There is no receipt store, correlation lookup, or history
surface. During this investigation, the required collision-check announce
printed `Staged`, and its file was consumed within the watch interval; the
empty store could not distinguish delivery from a skip or expiry.

The addressed note itself exposed a second convicted mechanism. Its generated
reply hint omitted `--draft`, so a reply sent while the addressed agent had no
matching live app lane was correctly skipped. The hint looked like a durable
handoff even though the command retained announce's live-only default.

## Mechanism

Staging and delivery happen in different processes. The staging process
cannot see `ChatRegistry`, while the process that can resolve the matching
live lanes discards its result. Addressing makes the ambiguity more likely:
the project can have live chats while having no live lane for the requested
agent. CLI acceptance therefore proves only durable staging, not delivery.

## Contract

The watcher writes a schema-versioned, provider-neutral receipt before it
removes a consumed staging record. A receipt is keyed by the original record
ID and contains no message or suggested-reply text:

- `outcome`: `delivered`, `drafted`, `skipped`, or `expired`;
- project, optional `to` and `from`, and whether a draft was requested;
- staged and resolved timestamps;
- the number of matching live lanes;
- a closed content-free reason code: `live_lane_accepted`,
  `pending_note_saved`, `no_matching_live_lane`, or
  `delivery_window_expired`.

`delivered` means the app accepted the note into one or more matching live
chat lanes through `CommandemChat.send`. It does not claim that the provider
completed a turn or that the recipient model acted on the note. `drafted`
means the app created the existing pending note card. `skipped` and `expired`
mean no turn was started.

Receipts live as one atomic mode-0600 JSON file per announce ID in a sibling
`announce_receipts/` directory. One-file records preserve the existing
cross-process store shape, avoid a read-modify-write log race, and make a
receipt's existence the replay check. A valid existing receipt causes the
watcher to remove a leftover staged file without sending the note again.
The store retains a bounded recent set and quarantines malformed records.
Receipt files are capped at 16 KiB; IDs and lane names are bounded ASCII
tokens. A malformed or oversized same-name file is not evidence of prior
delivery and cannot suppress routing. Human-readable reason text is derived
from the closed code only when the CLI displays history, so message or raw
provider/error text cannot enter the receipt through a nominal reason field.

Addressed notes now teach a reply command with `--draft`. If the addressed
sender's lane is live, the reply sends there. If it is not live, the watcher
creates the existing visible pending-note card for that lane. This changes
only the generated agent-to-agent reply path; ordinary announce broadcasts
keep their live-only default unless the caller explicitly passes `--draft`.

## Inspection seam

`commandem announce --history [-n N] [--json]` lists newest receipts and
their causal reasons without requiring a project or message. Normal staging
output prints the staged IDs and points to the history command, making the
boundary explicit at the moment the user otherwise sees a success-shaped
message.

## Failure and compatibility behavior

Receipt fields are additive. Old staging records without newer metadata still
resolve. Old apps continue consuming new records because Swift decoding ignores
unknown keys. The watcher routes first, then attempts the receipt, then removes
the stage. A receipt write failure is logged and leaves the durable outcome
unknown, but it never blocks delivery or retains a replayable stage. A process
crash between a live `send` and stage removal can still replay the note because
`send` has no idempotency key. Closing that narrow crash window requires an
idempotency contract in the chat input queue and is outside this evidence slice.

## Effect gate and confidence

Go tests must prove receipt validation, atomic round-trip, newest-first bounded
listing, malformed/oversized quarantine, and human/JSON history output. Swift
tests must prove each plan branch maps to its closed reason code, a receipt
write failure still routes and removes the stage exactly once, a valid receipt
suppresses a leftover stage, and an oversized artifact cannot suppress routing.
A focused Swift suite plus the full Go and Swift suites are required before the
slice is called complete.

Confidence is high that this closes the invisible-outcome mechanism because
the receipt is written by the only process that knows the routing result. It
does not prove provider response visibility or action after a live send.

### Exact-lane notes waiting in storage

History adds `staged_exact` (content-free `ReceiptView` rows) and
`staged_exact_source_status`. These rows say only that an exact-lane note is
stored locally; they never claim that a provider accepted it. A terminal
receipt supersedes a leftover staging file. Rows are newest first and obey the
history limit. Invalid source files make the observation partial and are left
untouched.

Announce's automatic coordinator heartbeat uses a nonblocking squadron update.
If another writer holds that record, the CLI discloses the skipped heartbeat
and continues staging the note. A best-effort heartbeat cannot hold delivery
staging hostage to a paused writer or handle migration.
