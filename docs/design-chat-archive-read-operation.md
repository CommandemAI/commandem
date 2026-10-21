---
mission_id: m-73663058
---

# Host-owned archive-read operation + authenticated HTTP adapter

Mission m-73663058, task t-3d318d58. Bounded prerequisite: the accepted
host composition (`chatarchivehost.Resolver`/`Session`, see
design-chat-archive-policy-composition.md) can authorize and read one
exact session, but nothing yet composed that into a single per-request
call an HTTP (or any other) adapter can make, and no HTTP route existed at
all. This unit adds exactly those two things and nothing else: task
t-d860e66d (stable archive pagination contracts + lazy CLIENT scrolling)
remains open and untouched -- no Swift/web client code changes here.

## Mechanism

`internal/chatarchiveoperation.Operation` composes
`chatarchivepolicy.New` + `chatarchivehost.New` + `(*Resolver).Resolve` +
`(*Session).ReadPage` into one `ReadPage(ctx, PageRequest)` call. It adds
no new authority: `PrincipalToken` is the caller's ALREADY-authenticated
credential (the HTTP bearer token that already passed the adapter's own
auth gate), hashed here only to SELECT a configured grant by its recorded
principal digest -- never to authenticate a transport, exactly as
`chatarchivepolicy.Principal`'s doc comment requires. `Operation` holds no
mutable state across calls: every `ReadPage` freshly builds the
policy/host resolvers and re-resolves authorization, so a revoked/expired/
repointed grant is denied on the very next call.

`cmd/commandem/web_chat_archive.go` adds `GET /api/session/archive`
through the existing `webRoutes` table (`cmd/commandem/web.go`), beside
(not replacing) `GET /api/session`. It is a plain GET, so it is read-only
by construction under the existing per-device dispatch-scope gate
(`webRoute.requiresDispatchScope`) and needed no new gating logic --
confirmed by `TestWebDispatchScopeCoversEveryMutatingRoute` picking it up
automatically. The wire body is `contract.ChatArchivePage`, a MIRROR (not
alias) of `chatarchive.Page`/`Message`/`Detail`/`Work` -- the same
"mirror, not alias" call `contract.ChatEvent` already made for
`agents.ChatEvent`, for the same reason: `internal/contract` deliberately
does not import a package with its own heavy dependency/qualification
discipline. `cmd/commandem/contract_chatarchive_test.go` is the drift
guard (reflection-based field parity in both directions, reusing
`contract_chatevent_test.go`'s `jsonFields` helper).

## Deliberately NOT built here (matches the task boundary)

- **No grant issuer.** `chatArchivePolicyParent`/`chatArchiveStateParent`
  (in `web_chat_archive.go`) name the two owner-private host directories
  the chain requires to already exist; neither this adapter nor the
  operation beneath it creates them, or `PolicyParent`'s
  `archive-browse-policy.json` grant file -- "No route-side MkdirAll,
  generic namespace fallback or grant issuer is added"
  (design-chat-archive-policy-composition.md) applies here unchanged.
  Until a separate provisioning step exists, every real call resolves to
  the same categorical `"host_unavailable"` refusal an unconfigured host
  already returns -- verified by
  `TestOperationUnconfiguredHostIsCategoricalBlocked` and
  `TestHandleSessionArchiveUnconfiguredHostIsBlocked`.
- **No client paging.** No Swift/iOS/web code touched; t-d860e66d stays
  open.
- **No new privacy/codec surface.** `Provider` is hardcoded `"claude"`,
  the only codec `internal/chatarchive` supports today.

## Privacy controls carried through unchanged

Every outcome below the HTTP-parameter level (unknown/expired/revoked
grant, wrong project/profile/session, a stale/tampered/foreign cursor, an
out-of-range limit) returns HTTP 200 with the library's own structured,
content-free `"blocked"`/reason_code page -- never a distinct HTTP status,
so the wire cannot leak WHICH check failed via status code (the existing
"categorical zero-result refusal" contract `chatarchivehost.blocked` and
`chatarchive.Failure` already establish). Only a missing required query
parameter or an unparseable `?limit=` -- this adapter's own mistake, not a
privacy-relevant domain outcome -- is a real 400. Path confinement,
redaction, and incognito/privacy-mode exclusion are enforced entirely by
the existing chain (`chatarchive.Scope.TrustedPrivacy`/`RequestedPrivacy`
both required `"standard"`; path traversal in a session id is rejected by
`chatarchivepolicy.validSession`/`chatarchive.validSession` before any I/O);
this unit adds no new privacy logic and no new path-handling code of its
own.

## Validation

- `internal/chatarchiveoperation`: 8 top-level tests (unit, real
  filesystem fixtures mirroring `chatarchivehost`'s own fixture shape),
  including the four negative controls named in the task -- another
  project's session id (`TestOperationOtherProjectsSessionIDIsNotAuthorized`),
  traversal selectors (`TestOperationTraversalSelectorsAreRejected`), a
  bad/foreign cursor (`TestOperationBadCursorIsRejected`), and an
  oversized page (`TestOperationOversizedPageIsRejected`) -- plus a
  revoked-grant control and the unconfigured-host/missing-field paths.
  `go test ./internal/chatarchiveoperation/... -race`: PASS, no
  failures/skips.
- `cmd/commandem`: `web_chat_archive_test.go` drives the real
  `webServer.ServeHTTP` (no mocked handler) through a real grant fixture:
  delivers an exact page + a real continuation, blocks on an unconfigured
  host, 400s on each missing required parameter and a malformed `?limit=`,
  blocks (not leaks) a cross-session request, and 401s with no/wrong
  bearer token. `TestWebDispatchScopeCoversEveryMutatingRoute` (existing,
  unmodified) picked up the new route automatically and passed.
  `contract_chatarchive_test.go`'s reflection parity test passes in both
  directions.
- `internal/contract`: `TestContractSchemasInSync`, `TestContractCSharpInSync`
  pass for the new `chat_session_archive` payload after regenerating via
  `make generate-contract-schema generate-contract-ts
  generate-contract-kotlin generate-contract-cs
  generate-contract-swift-news`; `contract/schema/chat_session_archive.v1.json`
  and `windows/Commandem.Contract/Generated/ChatSessionArchive.g.cs` are
  committed (TS/Kotlin outputs under `contract/gen/` are gitignored,
  generated on demand, matching every other payload).

No full `go test ./...` was run from this workbench (machine load; the
coordinator runs the full suite at push, per lane rules). Focused package
tests above plus `go build ./cmd/commandem/...`, `go vet` over the three
touched packages, and `gofmt -l` (clean) are what this unit's own claim
rests on.
