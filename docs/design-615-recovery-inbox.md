---
mission_id: m-bf5eb082
---

# Read-only Conflict/Retry inbox

Trigger: Mission 615 task 3 asks for causal sync recovery surfaces. Inventory of
the shipped code showed durable recovery operations, but no focused CLI inbox.
This is one bounded slice of that task.

## What already ships

- `internal/collabsync/operations.go` and `capability_operations.go` retain exact
  reviewed outbox payloads, delivery states, attempt counts, deadlines, leases,
  failure codes, remote results, inbox observations and proof digests.
- Destination contracts retain provider, account, Profile, authority and
  direction. Checkpoints track cursors and throttling. `surface.go` projects
  binding health, operations, conflicts and receipts into the general sync
  snapshot. It is an observation of persisted state, not live provider health.
- `delivery_retry.go` already offers reviewed single-operation Local Markdown
  retry, preserving deadlines and identity. Git and WebDAV have their existing
  delivery paths. `authority.go` retains Note conflicts without selecting a
  winner; `note_resolution.go` supports reviewed local resolution.
- `cmd/commandem/collaboration_sync.go` already exposes the general snapshot and
  reviewed retry/resolution preview/apply flags. The existing tests cover those
  boundaries. Sync activity is represented by operation, observation and
  receipt records; an aggregate recovery inbox was absent.

## Added observation

`commandem sync collaboration --inspect-recovery-inbox --json` emits a top-level
object with `schema_version: 1` and a `recovery_inbox` payload. That payload has
its own schema version and always-array `retries` and `conflicts` collections.
`--dry-run` is accepted; inspection already writes nothing. All other explicitly
supplied sync flags, including empty strings and false booleans, are rejected
before reading state. Errors emit `commandem:` on stderr with nonzero exit and
empty stdout.

Mechanism: project validated durable records rather than opening providers,
native content stores or destination folders. `InspectOperationsState` creates
no locks, never quarantines corrupt bytes and migrates old schemas only in
memory. The new `support.InspectionPath` avoids the ordinary macOS locator's
legacy directory rename and reads an existing legacy directory in place when
the current directory is absent. Missing state produces an empty inbox;
invalid or future state produces a fixed diagnostic without echoing identities,
payloads or paths from a malformed file.

The exact inspection flag selects a narrow startup path before abandoned
Incognito session cleanup, dotenv/settings initialization or plugin dispatch.
That path retains only the existing sync command in the Cobra tree and requires
the parsed inspection flag, so using the marker as positional text cannot reach
an unrelated command. Other CLI invocations retain their existing startup.

Only collaboration outbox records in `retry` and pending Note/generic capability
conflicts appear. Entries are ordered by stored timestamp descending, then ID.
Other capabilities, queued/executing/terminal operations and resolved conflicts
are excluded.

Each entry names a fixed trigger and mechanism:

| Record | Trigger | Mechanism | Evidence |
| --- | --- | --- | --- |
| Retry | `delivery_retry_scheduled` | `durable_delivery_retry_schedule` | Retained preview, review, payload and audit digests; attempt count, deadline and failure code |
| Conflict | `conflict_detected` | `retained_revision_conflict` | Referenced inbox payload digest; retained base/local/remote revision tokens |

These mechanism names describe recorded runtime behavior. They do not diagnose
the provider's underlying failure or claim a field-level merge is possible.
The retry's local revision is the exact approved source snapshot, including
saved Comment delivery envelopes. It is not a claim about the current native
head. A retry's remote revision comes only from its own retained result, never
from its local revision, another receipt or a provider guess. Conflicts retain
their own exact revisions and reference the observation by exact event and
binding identity. Generic capability conflicts do not retain an artifact kind;
it remains unknown rather than being inferred from an ID or body.

Missing revision tokens, remote identities and proof digests are named in
`unknown`; their corresponding strings stay empty. Fields specific to retries,
such as attempt count and deadline, are omitted from conflict entries. Targets,
display paths, titles, bodies, credentials, idempotency keys and reviewed field
values never cross this boundary.

## Verification and claim limits

Package and real Cobra-tree tests check exact persisted evidence, saved delivery
envelopes, Note and generic conflicts, stable ordering, missing/corrupt/future
state, legacy migration without persistence, and unchanged bytes/directory
inventory. CLI witnesses also compare modes and modification times across the
support and destination trees, capturing stdout and stderr separately.
An actual `main` subprocess also preserves a legacy support tree and a genuinely
purgeable abandoned session; ordinary cleanup is run afterward as the opposite
control, proving the preservation check would detect startup cleanup.

Discriminating controls exclude valid non-retry states and another capability's
pending records; real reviewed Note resolution removes only the resolved Note
conflict. Invalid state returns an error instead of an empty success, while
invalid flags over corrupt state return usage failure before state inspection.
JSON keys are checked against a content-free allowlist.

Local verification passed:

```sh
go vet ./...
go build ./...
go test ./internal/support -count=1
go test ./internal/collabsync/... -skip '^TestWebDAV' -count=1
go test ./internal/collabsync -run '^TestWebDAVManagedFilesCodec' -count=1
go test ./cmd/commandem -run '^Test.*(Collab|Sync)' -skip '^TestCollaborationWebDAV' -count=1
go test ./cmd/commandem -run '^TestCollaborationWebDAVDeliveryEnvironmentCredentialExactAndBounded$' -count=1
```

The additional anchored WebDAV checks cover the pure codec and credential
tests excluded by the broad socket-safe filters. The remaining WebDAV tests
construct TLS listener fixtures and were not run locally. Formatting and
`git diff --check` passed; no existing tests or dependency files were changed.

No full Sync History UI, bulk retry, repair plan, live provider certification,
automatic resolution, scheduler health diagnosis or current native revision
comparison is claimed. This view authorizes no write or retry. Existing
reviewed recovery APIs remain the action boundary. Socket-binding WebDAV tests
are reserved for the orchestrator's completion gate outside the sandbox.
