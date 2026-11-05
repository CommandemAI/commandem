# Stable lane names and local mailboxes

Mission: m-62902978. Repeated app restarts changed session addresses and caused
assignments sent to the old address to be skipped. The existing lane ledger
already records the project's full persisted tab preference key; a process ID
or provider session address cannot serve as that stable identity.

`commandem announce name set finisher codex@<session-uuid>` binds a new local
name to the unique observed project and full tab key. `announce name ls` exposes
bindings even while offline; `announce --lanes` annotates matching ledger rows.
The ledger is observational: registration does not certify a live recipient.
Names are immutable, globally unique lowercase tokens, up to 48 characters,
using letters, digits and hyphens with a leading letter. Setting the same
binding is idempotent; ambiguous or different bindings are refused.

`commandem announce --to @finisher --yes -- Project "Continue the task"` stores
one local note. A single quoted message can omit the bound project. If supplied,
the project must match exactly. Broadcast and draft flags are incompatible.
Existing provider and exact `provider@UUID` destinations retain their behavior.

The app resolves a named note against its current live chat registry using the
exact project and full preference key. Offline, ambiguous, quota-held, private,
approval-blocked or routing-pending lanes leave it stored at preflight. Delivery targets the
current provider/model; it never opens, reconnects or switches a provider. The
operator turn includes a pointer to `orchestration/lane-rules.md`.
Named input uses the existing steering route when a busy Codex lane supports
live steering. Its complete local pipe write is not sufficient confirmation:
the matching `accepted_mid_turn` adapter event must arrive before its named
receipt can become delivered. A queued or failed steer does not confirm input
into the running turn. The usual eligible/submitted evidence still applies.

Before dispatch, a locked compare-and-swap persists a content-free `uncertain`
record with the attempted recipient. Only the winner may submit the original
in-memory body. A confirmed transport attempt changes that record to
`delivered` if that terminal update also persists. Idle lanes and non-steered
Claude writes retain the local-write confirmation boundary; busy Codex steering
waits for its matching adapter acceptance. A queued or failed steer, failed
write, app exit, changed destination after claim or absent confirmation leaves
it uncertain; it is never automatically replayed. This favors avoiding
duplicate work over silently retrying a possibly accepted turn. The receipt
does not prove a model response, uptake of the instruction or task completion.

Pending notes become ineligible seven days after creation; the next app drain
records expiry and removes their bodies. This does not promise physical deletion
while the app is closed. Message bodies are bounded to
8 KiB, serialized records to 16 KiB, pending notes to 512, total records to 1024,
and names to 128. App drains attempt to prune terminal history to the 512 most
recent records; the total-record cap still applies if pruning is unavailable. History
omits message bodies and reply options. The separate private mailbox avoids an
older app consuming it as an ordinary broadcast or draft. Records and registry
files are owned regular private files. Final-component symlinks, malformed data,
future schemas and unavailable locks refuse rather than permit an unlocked write.
The Go reader rechecks descriptor identity and file metadata; it does not claim
protection against every ancestor-directory replacement.

The verification narrative below records the original queued-next-turn
implementation. It is retained as history and does not certify the later
steering/confirmation source change described above.

Verification separates CLI storage, local transport acknowledgment and provider
execution. The current-main CLI baseline demonstrated two named-routing failures
and a healthy exact-session control. Storage and native qualification results
are recorded separately; no provider turn is needed to test the local protocol.
The native next-turn control initially caught a steering message and missing
turn evidence; the corrected local-pipe sample passed both checks. A separate
filesystem fixture initially supplied a logical path with a symlink ancestor.
Resolving that owned fixture to its physical path restored the positive case
while the symlink and public-directory refusal controls remained unchanged.
