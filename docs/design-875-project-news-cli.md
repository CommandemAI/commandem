---
mission_id: m-5289c6cc
---

# Project news: additive native CLI transport

Mission m-5289c6cc, prerequisite to native feed task t-b2f8ea24. This unit adds
no native controller/view, local HTTP server, credentials or new wire model.

## Trigger, evidence and mechanism

The project-news API already supplied a versioned bounded snapshot, and its
selected generated Swift types qualified independently. The native shell uses
the CLI, however. The current real `activity news-target --json --limit 5`
correctly returned its documented legacy events/count envelope, without news
snapshot/freshness/coverage metadata. That additive transport absence was
observed after actual exact-target1/foreign0 delivery; the same synthetic
fixture's authenticated news API and legacy envelope healthy controls passed.
This was not a bug in legacy activity, an unknown-new-flag error or a missing
new type masquerading as a semantic baseline.

The new explicit mode is:

```
commandem activity ExactName --news-json
commandem activity ExactName --news-json --limit 30
```

It requires one exact registered name (no fuzzy/path alias resolution), rejects
ambiguous canonical registrations, and defaults to5. An explicitly changed
limit, including30, is honored within1...50. Explicitly combining --json and
--news-json, even --json=false, refuses rather than choosing an envelope.
Without --news-json the existing pattern resolution, JSON/text shape, default30,
workspace/fleet behavior and options remain unchanged.

`project_news.go` holds ONE synchronous collection/projection/error service
used by the HTTP wrapper and CLI. HTTP still owns authentication, query syntax,
status and headers. The CLI emits the same existing contract.ProjectNewsResponse
or safe failure projection, exiting1 on failure; no handwritten wire model or
new schema vocabulary exists. The shared output callback runs before admission
release, so an unfinished write remains owned after collection completes.
A failed stdout write exits1; no transactional/atomic writer guarantee follows.
The inherited unreachable-in-normal-shape marshal/cap fallback remains a fixed
small unavailable text response, never a raw source error.

## Retained bounds and claim limits

Exact selection precedes the bounded activity reader. Existing retained-source
budgets, duplicate order, compact1MiB response/error cap, snapshot equality token
and older:not_supported semantics remain unchanged. No partial successful rows
are returned for collection errors. The process-wide guard remains max4 and
one per canonical project AFTER registry load, held through actual synchronous
collection and caller output, including cancellation. A separate CLI process
has its own guard: this is not app-global admission, a registry-I/O ceiling,
a hard filesystem deadline, descendant supervision or native capture proof.
No client privacy string grants any authority.

## Finite qualification and limits

The first matching run passed17 named checks in the real-CLI/API group
(including its aggregate identity), then stopped because
a directly instantiated Cobra test command had no context (ParseFlags does not
run Cobra's Execute initialization). That run remains INVALID for whole-sample
acceptance. Only two test helper SetContext calls changed; production was not
given a nil-context fallback.

The corrected finite sample passed97 named checks with no failures or skips:
actual new CLI/API projection equality apart from observed clock fields,
legacy compatibility, exact-name/argument/limit/refusal cases, empty versus
source error, duplicate registration, existing API authentication/query/cancel
and response/error ceilings. Two real synchronous writer markers and four
shared-global gather markers were delivered and joined. The writer-lifetime
observer reports busy while production output is blocked; a private deliberate
early-release opposite admits the duplicate, with distinct-project and
post-closure healthy controls. All owned groups closed naturally with exact
source pins. A subsequent identity audit found that two refusal subtest names
included fresh temporary directory strings. Their semantic assertions passed,
but the normal/race identity requirement failed. Only stable semantic test
names replaced those labels; the original failed audit is retained.

Final affected CLI checks passed111 normally and the SAME111 identities under
the race detector; the complete activity package passed39 normally and the
SAME39 race identities. Focused real-CLI/design E2E passed10, root help passed2,
and affected vet/build passed. Actual CLI generation reproduced the committed
Markdown bytes, with only activity description/new-flag rows changed. All89
existing schema/TS/Kotlin/C#/Swift generated artifacts and the prior selected
Swift nine source pins stayed exact. No full repository or native/app claim
follows.

Native process byte/lifetime caps, app-global coalescing, generated Swift module
linkage, stable snapshot controller, full Roadmap/glance insertion and viewed
screenshots remain separate work. The UI task stays open.

Durable local receipts: orchestration evidence codex-project-feed-20261018,
NEWS_CLI_PREREGISTRATION.md, news-cli-current-source-baseline,
news-cli-finite-matching (INVALID), news-cli-finite-matching-context and the
frozen source manifests. No provider/browser/network was used by these tests.
