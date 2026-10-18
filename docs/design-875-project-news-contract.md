---
mission_id: m-5289c6cc
---

# Project news v1: a bounded recent snapshot

Mission m-5289c6cc, task t-366d4df4. Trigger: the owner wants a compact
scrollable project-news area above Roadmap. The first prerequisite already
convicted and corrected mixed-project activity and global-source starvation.
This unit adds its shared read-only transport seam; no client view is included.

## Evidence and mechanism

Before treatment, a map-decoding test compiled against whole main c0f237ae
and drove real webServer.ServeHTTP. Authenticated /api/project/news returned
404 while the same server's existing project handler returned the exact
synthetic cached project200; missing/bad-token requests returned401. Two local
receipt rows and exact source bytes were supplied under private state. No
missing contract type or compile error was counted as the runtime RED.

The new route calls GatherProject with one exact registered name. A versioned
Go-first projection supplies only id/kind/project/ts/title/ok/url. Details and
local comments stay outside this compact payload, though the existing reader
still admits comments and may conservatively refuse comment-heavy results.
No raw source error, local path, Git stderr or private task/comment text is
copied into an error response. Generated schema, TypeScript, Kotlin and C#
share the same Go contract; Swift generation remains separate unfinished work.

## Contract and coverage

GET /api/project/news?name=<exact-canonical-name>&limit=5. Limit defaults5,
maximum50; missing/duplicate/unknown query fields, invalid limits and pretend
before/cursor paging fail400. Unknown exact project fails404; no fuzzy prefix,
case-folded resolution or per-project ACL is invented. Existing authenticated
read scope applies, including paired read tokens. Other endpoints and legacy
activity CLI/Home payloads are unchanged.

ProjectNewsResponse (project_news.v1.json) includes canonical project, opaque
snapshot_id, observed_from/observed_at, refresh_ms15000, count, limit,
git_commit_limit10, coverage=recent_retained_snapshot, older=not_supported
and nonnull events. Times bracket the admitted activity read, not an atomic
cross-source snapshot. Count means returned rows only. Retained stores may
already have lost older data; Git reads at most10 nonmerge commits. A short
response never proves end-of-history. There is no has_more, cursor, full-history
count, server cache, ETag/304 or live-update SLA.

Snapshot equality hashes ordered projected rows and coverage, excluding
observation times. Repeated legacy IDs survive: those IDs are source labels,
not guaranteed unique keys. The intended first view freezes its displayed
snapshot, stages a changed snapshot behind "Updates available" and uses
(snapshot_id,array-index) within that frozen display. This does not approve
cross-refresh merging, stable provenance or history pagination. Those need
separate source-identity/checkpoint design and mounted view controls.

ProjectNewsUnavailable is a separate generated error payload. Source refusal,
cancellation, unavailable registry, response admission and busy reads never
return an empty successful snapshot or partial rows. Handler responses are
no-store; existing authentication middleware behavior is unchanged. Error
project identity may be empty when unresolved or conservatively too large to
encode. Fixed codes/messages remain available without leaking a prefix.

## Admission and resource limits

The default mutex/map guard is process-wide across server instances: at most
four admitted activity reads and one per canonical registered project name.
It keys resolved names, never raw query strings or directory paths. Distinct
registered names remain distinct store identities even if their working_dir
matches. Initialization only allocates a map/mutex; it reads no files,
registry, authentication, provider or environment state.

Admission begins AFTER query parsing and registry.Load. It bounds admitted
activity reads and handler writes, not concurrent registry scans, whole-HTTP
memory/work, filesystem latency or total response time. Synchronous ownership
and deferred release keep a slot until the actual read and handler close,
even when the caller has cancelled; there is no async wrapper that releases
capacity while an orphaned read continues. The activity library's finite
store/record/capture budgets remain unchanged. These limits do not certify
hard filesystem deadlines or descendant process supervision.

Success and unavailable bodies are compact-encoded and checked against1MiB
before headers. Independent source review found an early draft error path
could emit1,049,338bytes from JSON-escaped canonical identity despite the
1,048,576byte success ceiling. The real default writer control failed first.
The correction conservatively reserves fixed framing and worst-case6x JSON
escaping before encoding an identity, then checks the final body. Early
identity omission does not claim measured oversize; it avoids allocating an
unbounded escaped field merely to reject it. No partial JSON prefix is sent.

## Validation and limits

Criteria/pins/receipts are retained in orchestration evidence
codex-project-feed-20261018. The first finite matching sample passed11 test
identities with zero failures/skips. It exercised the real route's200 success,
existing200/auth401 opposites, exact scope/private-field projection, real
malformed-store503 and healthy missing-store200[], malformed/unsupported query
refusals, paired read scope, repeated IDs/order/equality, both response ceilings
and process-wide4 across two servers. Four actual gather-entry markers proved
admission delivery; cancellation retained capacity until explicit read release
and joined closure. A separate below-global-capacity test required same-project
503 while another project entered/returned200, discriminating the per-project
predicate independently of the global ceiling.

Final focused gates passed104 complete contract identities normally and under
the race detector,70 command identities normally and under race, and9 actual
CLI/design identities. Each normal/race pair retained the exact same identities.
The command set includes existing authentication/device-scope and actual
approvals--explain early-startup isolation controls. Affected vet and an actual
command build passed. Every phase completed naturally, source pins stayed
exact and its owned process group was absent afterward.

Go1.27.2 generated schemas/C#; cached json-schema-to-typescript15.0.3 and
quicktype23.0.170 generated TS/Kotlin offline with private HOME/config/logs.
All76 preexisting indexed schema/client/C# artifacts remain byte-exact. The
official offline drift gate passed31 indexed TS/Kotlin artifacts, including
the four new files. A separate private new-schema control passed healthy
comparison, detected exactly the expected new TS/Kotlin differences after a
required qualification field was inserted, and passed exact restoration.
Canonical schemas/artifacts never changed during that experiment. This
qualifies the cached toolchains on this host; transitive npm dependencies are
not newly repository-lockfile-pinned, and C# runtime/native UI was not run.

Normal hooks and integration remain pending until their own receipts. No
provider/network/browser call, paid spend, native UI, VM or full repository
suite is part of this unit. The parent Mission remains open for native
Roadmap layout, reading position/drafts/selection, visibility-bound polling,
older history, new-item application and screenshots. Existing recorded-data
read authority does not establish per-pane Incognito/Strict writer behavior.
