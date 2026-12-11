# Contract resilience (cross-boundary + cross-version)

> Moved verbatim from the root CLAUDE.md (original line ranges: 2667,2723). Unedited.

## Contract resilience (cross-boundary + cross-version)

The Go core and the Swift menubar are built and installed separately (the
app execs `~/go/bin/commandem`), and persisted state files are written by
one binary version and read by another across upgrades. So every JSON
contract has a drift surface. The doctrine, so future changes keep it:

- **State-file evolution is additive-only.** Never rename or repurpose a
  field; add new optional ones. Go's `json.Unmarshal` drops unknown
  fields, so a forward-compatible read is free -- but a read-modify-write
  by an *older* binary would silently strip a newer version's fields. Every
  RMW path therefore enforces a **schema-version ceiling**: it refuses to
  rewrite a file stamped newer than the binary's own `CurrentSchemaVersion`
  (state.json, agents.json, health.json, monitor.json, check_state.json).
  Reads still tolerate a future version; only write-back guards.
- **Corruption is quarantined, never returned as empty and then
  overwritten.** Every state-file READ path now renames a corrupt file to
  `<name>.corrupt` (`store.QuarantineCorrupt`), logs, and self-heals with an
  empty value -- monitor.json, health.json, state.json, agents.json, AND
  check_state.json. (The committee-audit fix unified this: check_state.json
  formerly returned a fatal parse error that crash-looped the KeepAlive
  daemon, and state.json/agents.json reads aborted every status/ack/queue
  until a manual repair; all three now quarantine like the rest.) The
  corrupt bytes survive in `<name>.corrupt` for recovery, so self-heal is
  not a silent wipe. The WRITE-BACK paths still guard separately: the
  schema-version ceiling in mutateState / reloadFromDisk / CheckStore.Save
  refuses to rewrite a file a NEWER binary wrote (a future-schema file
  parses fine -- unknown keys ignored -- so it never reaches the quarantine
  branch, only the ceiling). The rule for any NEW state read: quarantine a
  corrupt file and continue empty; never seed an empty one that silently
  overwrites recoverable bytes. `store.WriteAtomic` (fsync + tmp+rename)
  keeps writes torn-free AND crash-durable; the `.jsonl` readers skip torn
  trailing lines.
- **`chat_copy/<agent>/<session-id>.jsonl` (schema 1)** is the
  Commandem-kept fallback copy of chat history (`internal/chatcopy`; see
  `docs/design-chat-fallback-copy.md`). It follows the rules above: a header
  line stamps the schema and a newer-stamped file is read as empty and never
  rewritten; an unparsable file is renamed to `<name>.corrupt` and read as empty;
  writes use `store.AppendLine` and `store.WriteAtomic` (compaction), folders
  0700, files 0600.
- **`acp_model_cache/<hash>.json` (schema 1)** is the cache of an ACP agent's
  model list (`internal/acpmodelcache`; see `docs/design-acp-model-cache.md`).
  One file per agent + account + CLI version, 12-hour TTL. It follows the rules
  above: a newer-stamped file is read as a miss and never rewritten; an
  unparsable file is renamed to `<name>.corrupt` and read as a miss; writes use
  `store.WriteAtomic`, folder 0700, files 0600. It holds only model ids, display
  labels and the current model id.
- **The wire vocabulary has one source of truth: `contract/vocab.json`.**
  The enum-like strings that cross the boundary -- agent phase, attention
  bucket, check status, monitor status, stream event names -- are typed
  consts Go-side and a typed `WireVocab` Swift-side, both asserted against
  that fixture by a Go test (`cmd/commandem/contract_test.go`) and a Swift
  test (`WireVocabTests`). A rename on either side fails its test. (This
  exists because a real drift shipped: an `awaiting_approval` underscore vs
  the wire's `awaiting-approval` hyphen left a branch silently dead.) Add
  comparison sites via the enums, not raw string literals.
- **READY evidence and review grade.** The `ready.v1` report can carry
  `red_kind` (`behavioral`, `compile_only`, or `none`) and the exact
  `test_command`. A reviewer derives `check_quality` alongside the verifier
  outcome. Only behavioral red can support a verified result. Compile-only
  red is non-discriminating, and missing evidence metadata grades as no check
  when it would otherwise be called verified. Earlier READY reports still
  parse. The report parser accepts the review-grade spellings
  `behavioral_red`, `compile_only_red`, and `no_check` as aliases and emits
  the canonical READY values.
- **Workbench leases.** A lease under `workbenches/<base-slug>/<slot>.json`
  records the holder and reported task of one pool slot. Sub-agents record
  their parent session and their own member ID. The file is private and
  versioned. A corrupt record is quarantined, and a newer schema is refused.
  The separate reservation guards a concurrent take. The lease stores no Git
  result, chat liveness, or derived workbench state.
- **Refusal log.** `<support>/refusals.jsonl` is append-only JSONL
  (`store.AppendLine`, 0600) with `schema_version` 1 on every row: `ts`,
  `source` (`git_shim`, `hook_bypass`, `build_slot`, `bounce`), `rule`, `exe`
  (the executable basename), `project`, `lane`, and `branch` on bounce rows
  only. It never holds argv, paths or message text: values are cut to an
  identifier alphabet. Fields are additive. A reader skips a corrupt line and
  keeps a row from a newer schema; nothing rewrites the file. Logging is
  best-effort: a failed write never changes a refusal's outcome or exit code.
  `commandem refusals [--since D] [--json]` counts rows by source and rule
  under the key `refusals`. `announce --kind bounce --branch B --reason-class C`
  adds the additive `bounce` object to announce JSON and one `bounce` row.
- **Swift decoders degrade, they don't blank.** The snapshot projects array
  decodes lossily (one bad project drops one row, not the sidebar);
  drift-prone numeric panes use tolerant defaults; the silent `try?`
  decoders log via `decodeJSON` so drift is diagnosable in Console.
- **The claude stream-json + PreToolUse hook are external contracts we do
  not control.** `mapClaudeEvent` surfaces an unrecognized event `type`
  once per session (possible CLI upgrade) instead of going silently inert;
  the hook **fails closed** (any error -> deny, always exit 0). Symptom map
  for a future debugger: *chat spins with no deltas/result* => claude
  stream-json drift (extend `TestProbeRateLimitEvent`); *every gated tool
  suddenly denied* => PreToolUse hook-contract drift (re-verify against the
  new claude per the `reference_claude_pretooluse_hook_contract` memory).
  The contract is pinned to a claude version in code comments;
  re-verify on upgrade.

## A broken commandem.toml never blocks a project

Trigger: on 2026-11-18 and 2026-11-19 git conflict markers in a project's
`commandem.toml` made the policy hook refuse every tool call, stalling every
lane. The file holds the project `[policy]` and the roadmap; the roadmap changes
constantly and so conflicts often.

- **Last-known-good policy.** Whenever the project `[policy]` parses, its Deny
  and Ask entries are snapshotted to `<support>/policy_cache/<hash of manifest
  path>.json` (0600, `store.WriteAtomic`, with the source file's SHA-256 and
  mtime). When the file later fails to parse, that snapshot is enforced on top
  of the shipped floor. Shipped defaults are never substituted for owner rules,
  and with no snapshot the refusal stands unchanged. Allow and `unsafe_allow`
  are not carried over, so a fallback can only be stricter than the real file.
- **Never silent.** A fallback is a run-start disclosure line
  (`Effective.Fallbacks`), a one-line stderr note at most once a minute per
  manifest, and a failing `policy_readable` health check naming the cause.
- **Tamper analysis.** The cache sits in the support directory, which an agent
  with ordinary write tools can already write; the same agent can already edit
  the project `[policy]`. The cache adds no capability because a fallback only
  enforces Deny and Ask. A cache file that is group or world writable, not a
  regular file, or not owned by this user is ignored (the refusal stands).
- **Named cause.** `internal/manifestfix` reports "commandem.toml has git
  conflict markers from a merge at lines A-B" (each region) or the TOML line and
  column, in the hook text, `commandem doctor` (`--json` key
  `manifest_problems`) and `commandem health` (`policy_readable`). With a merge
  in progress it suggests `git merge --abort`.
- **Repair.** `commandem roadmap repair <project> --keep-both [--apply]` keeps
  both sides only when each is complete `[[mission]]`/`[[campaign]]` blocks
  inside the roadmap section, with no shared id, and the result must parse.
  Anything else is refused with the reason.
- **Merge driver.** `commandem merge-driver roadmap %O %A %B %P` three-way
  merges via `git merge-file`; two branches that each only appended blocks merge
  cleanly (ordered by id), and any real conflict falls back to git's markers and
  a non-zero exit. It is wired per repository, never globally: `make hooks` and
  `commandem init` write `.gitattributes` (`commandem.toml merge=commandem-roadmap`)
  and the repository's own `merge.commandem-roadmap.driver`;
  `commandem merge-driver install [dir] [--dry-run]` does the same by hand.
  The local driver uses the resolved absolute path of the installer binary,
  so Git can run it even with a minimal `PATH`. `make hooks` builds and uses
  the checkout's `./commandem`. Run the installer again if that binary moves.
  Without the config Git uses its ordinary text merge.
- **Roadmap store.** By default the live roadmap is the in-tree
  `.commandem/roadmap`. Set `commandem prefs roadmap_store <dir>` (or
  `COMMANDEM_ROADMAP_STORE=<dir>`, which is ignored inside an unattended
  agent run or a plugin, so only the owner's saved preference selects the
  store there) and, once `commandem roadmap migrate-store <project> --to <dir>
  --apply` has filled `<dir>/<project>/roadmap`, the readers and writers that go
  through `registry.RoadmapStoreDir` use that directory. The entry is live only
  when its `roadmap.toml` marker exists and its `.store-id` stamp names this
  repository (project key plus resolved main-worktree root), so two repos with
  the same folder name never share ids. Migration takes the roadmap lock before
  its first read, refuses a non-empty destination without a marker (listing
  the leftovers), writes the marker only after the copy verifies, and
  `--remove-in-tree` needs the destination to be the configured store,
  re-reads the source, removes only verified files and only empty directories,
  and refuses (listing them) when files it never copied remain. Files keep
  their names and bytes. Writes use `store.WriteAtomic` under one per-store
  lock with a 60 s timeout. When the store root is itself a git repository,
  any roadmap write that changes a file is committed there after the lock is
  released (`COMMANDEM_ROADMAP_STORE_COMMIT=0` turns that off; a failed commit
  is disclosed and never fails the verb); a store that is a plain folder
  inside another repository is never committed to, and a roadmap write from
  inside the store's own commit hook is refused. The migration record (a sentinel in the
  support directory: recorded store directory plus a hash of the in-tree copy)
  is authoritative: once a project was migrated, a roadmap write is refused,
  with the way out in the message, when the process does not resolve to the
  recorded store (store not configured here, ignored in an agent run or
  plugin, or unreachable) or when the primary checkout's in-tree copy changed
  after the migration (or re-appeared after `--remove-in-tree`). A renamed or
  moved project folder is NOT detected as such: its path differs from the
  recorded one, so it looks like a project that never migrated. A moved folder
  that keeps its name warns that the store entry is stamped for another
  repository. Recovery for both: `commandem roadmap
  migrate-store <project> --to <dir> --restamp [--from-key <old name>]` (dry run
  without `--apply`; refused in agent runs and plugins; the entry's own stamp
  must name the `--from-key` project) re-ties the entry.
  `migrate-store` and `--restamp` run only from the primary
  checkout, never a linked worktree. The write lock follows the recorded
  store, and one write transaction keeps the directory it resolved when it
  took the lock. The `.store-id` stamp is best-effort integrity (it stops
  accidents such as two repos sharing a folder name), not a boundary against a
  writer who owns the store directory. `roadmap_store` is an owner-only
  preference (refused in agent runs, plugins and chat lanes), and the pre-push
  hook asks a pinned install of `commandem` (`~/go/bin`, Homebrew,
  `/usr/local/bin`), never whatever `PATH` finds first.
  The store sits outside every worktree, so the cross-worktree write guard
  does not apply to roadmap writes with a store, and "roadmap changes land
  with the branch" no longer holds.
  The pre-push hook, the `commit-msg` hook, the ticket-stamp
  prepare-commit-msg hook (`internal/health/preparemsg_hook.sh`),
  `scripts/git-hooks/roadmap-guard.sh` and `scripts/land-small.sh` read Mission
  files through the store when one resolves, by the same rules: a pinned
  install of `commandem` (never PATH) answers `roadmap store-path`, the
  `.store-id` stamp must name this repository, the Mission file's own id field
  must equal its name, and a symlink is not a Mission file. Nothing resolving
  means only the in-tree files count, exactly as before. With a store,
  `commit-msg` also refuses a named `Mission:` id found in neither the store nor
  the tree (no store: it never checked ids; pre-push does), the guard takes the
  staged manifest's Campaigns and Missions from the store (its shrink check
  compares only in-tree layouts), `land-small.sh` refuses a carried id found in
  the branch, main or the store, and the ticket stamp reads `now` Missions from
  the store only when the repository has no in-tree `.commandem/roadmap/roadmap.toml`
  (it never starts `commandem` in a normal repo), so for that one reader a
  present in-tree roadmap wins over a configured store, unlike the Go readers,
  where the store wins. `roadmap port` refuses with a store active (there is no in-tree
  roadmap to port into) and `roadmap resolve` says where the roadmap lives; it
  still resolves only in-tree conflicts. Staged-Mission detection in
  `commandem commit` needs no store read: store files are never staged in the
  repository, and a named id is already checked against the store. The
  pre-push hook and `commandem
  commit` accept a `Mission:` id that resolves in the store (the Mission
  file's own id field must match; a line on stderr says the id resolved only
  through the store) or in-tree, and refuse an id found in neither.
  `roadmap migrate`/`unsplit` change the in-tree layout only and refuse while
  a store is active.
- **No broken writes.** `registry.WriteRoadmap` refuses to rewrite an
  unparseable manifest and leaves the original; the pre-commit hook
  `scripts/git-hooks/conflict-markers.sh` blocks staged text files holding
  conflict markers (`COMMANDEM_SKIP_CONFLICT_CHECK=1` to override).

## Fleet usage lane coverage

For `usage --fleet --json`, the existing `lanes_at_limit_status` reports only
`chat_processes.json` readability: `available`, `missing` or `invalid`. A readable
ledger does not establish complete account mapping, fresh quota evidence or a
live chat.

The additive optional `lanes_at_limit_coverage` separately qualifies the join of
recorded chat processes, open tabs and cached account quotas. Its states are
`available`, `missing`, `invalid`, `partial` and `stale`; only `available` means
that the evidence needed for that join is complete and current.

Older producers omit the new field. Missing or unfamiliar coverage means
unknown, with no fallback to the legacy status. Consumers retain known positive
`lanes_at_limit` records with an incomplete-coverage qualifier. An empty list
with unknown coverage does not establish that no chat is on a limited account.
## Announce archive: note records are archived, never deleted

Before a record leaves a live announce store it is appended to
`<support>/announce-archive/` (directory 0700, files 0600): one JSON object per
line, one file per UTC day and kind (`staged-YYYY-MM-DD.jsonl`,
`named-`, `receipts-` and `trace-` likewise). A line is `{archived_at, reason, kind, record}`
where `record` is the store's own bytes and `reason` is `routed`, `expired`,
`pruned` or `rotated`. The staged store holds note text, so staged archives do
too (0600); the receipt store is content-free, so receipt archives are.
If the append fails the record stays live (a cap may be exceeded) and an error
naming kind and id is returned. Code never removes archive lines; a corrupt line
is skipped and counted on read, never rewritten. Hot paths never read the
archive. `announce --history --archived` (additive `archived` and
`archived_skipped` JSON keys, content-free) lists it.

The app (`AnnounceArchive.swift`) writes the same lines before it prunes: named
notes past the 512 history cap (`named`, `pruned`; note text, so 0600), receipts
past 500 (`receipts`, `pruned`; content-free), and delivery traces at 500
(`trace`, `rotated`; oldest completed notes only, so recording continues; active
notes stay live and `noteCapacity` is reported only when the archive write
fails or nothing is completed). A failed append keeps the record live and logs
`commandem-announce: archive <kind> record "<id>" failed ... kept in live store`
once per record. Kinds and reasons are in `contract/vocab.json`
(`announce_archive_kinds`, `announce_archive_reasons`);
`contract/announce-archive-golden.jsonl` is one Swift-written line the Go
reader test decodes.

## Per-input announce observations

`announce --history --json` retains the existing schema_version, receipts,
deferred, waiting_tabs and open_tabs fields. Routing outcomes such as
`delivered`, and their reason values, are unchanged for existing readers.
They describe routing, not provider consumption. Additive `delivery_statuses`
and `delivery_source_status` report the separate observation. Human history
labels now use that observation; a registry match alone never says delivered.
The app's legacy messaging-history label says handed to lane, acceptance
unconfirmed, because that report contains only the older routing receipt.

The trace holds ids, lane addresses, bubble/generation, observation timestamps
and finite stages/reasons. It contains no note text, options or provider error
text. Native writes run on a serial utility queue, outside rendering. Limits
are 500 notes, 16 receivers per note, 8 stages, 64 KiB per file, 1024 queued
updates and 128 active observations per chat. The observation window is 30
seconds. Duplicate acknowledgements do not add stages. No automatic resend is
introduced.

A busy Codex steer can report accepted by agent only after the exact input
acknowledgement and the actual write have both been observed. Those two
observations may race; both are required, in either order. Claude and idle
inputs have no equivalent acknowledgement. A recorded write says delivered,
and a recorded turn start says turn started. Without a write they say
acknowledgement unavailable, with the last exact stage. A successfully
recorded deadline without an ACK on a capable path says not confirmed. Missing deadline evidence or an observer
failure says observation incomplete, never a provider failure. Capacity is
named explicitly; this first slice does not delete old evidence to make room.
Routed legacy project notes say observation unavailable after routing. Their
asynchronous routing lifecycle is a separate coverage unit; dispatch behavior
and frozen routing outcomes are unchanged.

The finite delivery stages, acknowledgement modes and observation reasons are
pinned by both clients against `contract/vocab.json`. Existing outcome codes
remain unchanged. `announce --receipt <id> --json` adds a single-note lifecycle
projection over retained state. The optional `read_at` field requires an
explicit timestamp on a delivered receipt, at or after staging and routing
resolution. The app and provider observation paths currently produce no such
timestamp, including when a Codex steer acknowledgement confirms input
acceptance. Legacy receipts remain readable without it.

The passive Swift Claude model catalog follows the state-file rule with a
unique recovery filename: `claude-models-<account-key>.json.corrupt-<UUID>`. It
preserves invalid bytes before removing the invalid current-schema file, and
refuses if that copy cannot be made. A future-schema file is neither quarantined
nor replaced. This cache is catalog data only, not authentication or approval
state. Cache and catalog validation failures retain the last usable in-memory
choices and produce a quiet menu status rather than silently treating them as a
new successful refresh.

## Observed project-source interruptions

Status JSON and stream snapshots may include additive `source_availability`:
`{"source":"polaris","state":"incomplete","reason":"fanout_deadline"}`
(or `fanout_cancelled`). `polaris` names the existing `sources.polaris` merged
project aggregate, including its augmentations. It does not declare GitHub or
the network offline. Reports come only from the observed aggregate context
error. An absent report means **not reported**, preserving legacy producer
behavior; it never asserts a measured complete source. Exact source/state/
reason vocabulary is pinned in contract/vocab.json and asserted Go and Swift.

An observed interruption preserves the prior project attention baseline and
does not cache partial results. Existing per-project errors remain present
for older consumers; genuine completed per-project failures remain actionable.
Stream recovery publishes even when project rows match the prior healthy
rows, because availability participates in deduplication. An interrupted
initial fetch cannot seed attention; its first unreported live result seeds
silently, matching existing initial-snapshot behavior.

Swift retains accepted polaris rows and project-derived notification/recovery
baselines while a present incomplete or unreadable report is received. Cold
incomplete data is not admitted. The footer names polaris and the first
observed unavailable-since time. Retry, hello and another interruption do not
advance that time. Legacy absence admits fresh input as before, including
genuine project errors and healthy empty sources:{} status. Ack/state failures,
monitor events and independent fleet/review projections retain their meanings.

## Sidebar stream ownership and recovery

The owner observed a reconnecting footer, missing sections and error suggestions
on every row while the registry and a separately invoked CLI stream remained
healthy. Owned native fixtures reproduced two ways the app's reader/requester
could remain pending: a direct child surviving TERM, and a leader exiting while
a descendant retained stdout. Those reproductions establish the lifecycle gaps;
they do not convict the cause of that historical owner incident.

Each launch binds its own attempt identity and native child PID, birth, owner
and parent metadata. Byte liveness is measured off the main actor. When the
reader is blocked delivering its own line on the main actor, silence killing is
deferred and logged as backpressure; that is not proof the child is healthy.
The existing 20-second silence threshold and five-second checks remain.

Stop requests TERM only for the matching child and schedules a fresh identity
check before KILL after two seconds. Unknown or changed identity refuses the
signal and records why. Stop or actual leader exit also schedules reader
retirement after three seconds, including when an inherited writer keeps
producing bytes. Each reader owns and closes its descriptor; only an actual
zero-byte read counts as EOF. Retirement and discarded buffered output have
separate numeric diagnostics. Neither a signal request nor cancellation counts
as closure: the original requester retains ownership until both reader tasks,
the watchdog and the actual child exit have been joined.

These are scheduled deadlines, not hard real-time guarantees under starvation.
An already pending main-actor delivery cannot finish while that actor remains
hung; denied signals or a missing actual exit receipt also leave closure
unresolved. The native check and signal are not an atomic kernel capability.
Stderr is drained with a 4 KiB in-memory tail; persistent `STREAM-ATTEMPT` records
contain attempt identity, categorical reasons and counts, not raw stderr.
For stale rows and source interruption semantics, see the preceding section.

## Account device linking wire contract

Owner decision 2026-11-25: one click on the Mac confirms each new device, no
code. Code pairing is unchanged and still works with linking on or off. The
shapes are generated from `internal/contract/devicelink.go` into
`contract/schema/account_*.v1.json` and `link_*.v1.json`; every body carries
`schema_version` (requests may omit it).

Account service (bearer session from the app or a cookie session with CSRF):

- `POST /v1/devices` registers a device key: `role` (`phone` or `mac`), `name`
  (1 to 40 printable characters), `public_key` (base64url raw Ed25519), and
  `proof`, the signature by that key over
  `commandem-device-register-v1\n<account id>\n<role>\n<name>`. The key is bound
  to the registering session, ten devices per account. The same key again is the
  same device.
- `GET /v1/devices` lists, `DELETE /v1/devices/{id}` removes.
- `POST /v1/devices/{phone id}/assertion` with `{"audience": "<Mac device id>"}`
  returns a five-minute ES256 `assertion` (claims `schema_version`, `use` =
  `commandem-device-link`, `iss`, `sub` account id, `aud` Mac id, `dev`, `thp`
  key thumbprint, `name`, `iat`, `exp`, `jti`). Only the session that registered
  the phone key can ask, and only for a Mac of the same account.
- `GET /v1/device-assertion/jwks` publishes the verification keys.

Mac web surface (unauthenticated by design, inert unless the owner turned
linking on, 403 with one generic message otherwise):

These shapes are `schema_version` 2 (additive over 1: new request fields, a
sealed token instead of a bare one). A version 1 proof or poll is refused.

1. `POST /api/link/challenge` returns `nonce` (single use, about two minutes)
   and `audience` (the Mac's device id). Each source address (an IPv6 address
   counts as its /64) may hold at most 4 outstanding nonces; beyond that the
   Mac answers 429 "too many link challenges from this address".
2. The phone asks the service for an assertion with that `audience`, and
   makes a fresh ephemeral X25519 key pair (`epk` is the public half,
   base64url, kept for this one link).
3. `POST /api/link/request` with `assertion`, `public_key`, `nonce`, `epk` and
   `proof`, the signature by the device key over
   `commandem-link-proof-v2\n<nonce>\n<thumbprint>\n<audience>\n<epk>`. The
   Mac checks the signature against the service keys, issuer, account,
   audience, expiry, key thumbprint and proof, then shows ONE confirm card. It
   returns `request_id` and a `poll_secret`. Because `epk` is signed, a relay
   cannot substitute its own.
4. `POST /api/link/poll` with `poll_secret`, `request_id`, `timestamp` (Unix
   seconds, within 60 s of the Mac's clock) and `signature`, the device key's
   signature over `commandem-link-poll-v2\n<request_id>\n<timestamp>`. The
   secret alone gets `denied`. The answer is `pending`, `allowed`, `denied` or
   `expired`. On `allowed` it carries `sealed_token`, `name`, `scope` and
   `allow_dispatch`, once. `sealed_token` is base64url of the Mac's ephemeral
   X25519 public key (32 bytes), a 12-byte nonce, then AES-256-GCM ciphertext
   of the token. The key is HKDF-SHA256 over the X25519 shared secret with
   info `commandem-link-seal-v2\n<request_id>`; the associated data is the
   request id. Only the holder of the ephemeral private key can open it, so a
   relay between the phone and the Mac sees nothing it can use. The token is
   then an ordinary device token. Scope is `read` unless the owner chose
   dispatch on the card.

Lifetimes: a waiting card lasts 5 minutes; an approved request that is not
polled within 5 minutes of the click lapses. Turning linking off, signing
out, or changing the account, service or Mac id ends every waiting and
approved-but-uncollected request. Cards past their life do not count toward
the cap of 5. Names are NFC-normalized, stripped of control, bidi and
zero-width characters, limited to two stacked combining marks and 40
characters; when changed, the card says so (`name_altered`).

Not covered: the phone cannot yet authenticate the Mac's TLS endpoint on this
path (the Mac's certificate pin is not published through the account service),
so the sealed token is what keeps a LAN relay from taking the credential. An
agent with file access to the support directory can still edit
`link-requests.json`; the same is true of `devices.json` and code pairing.

The thumbprint is the lowercase hex SHA-256 of the raw public key. The Mac's
own setting, account id and Mac device id are in `account-link.json`, requests
in `link-requests.json`, and each allowed link adds a line with
`"kind":"account-link"` to `device-grants.jsonl`.
