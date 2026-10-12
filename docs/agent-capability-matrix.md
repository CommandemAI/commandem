---
status: frozen
mission_id: m-b4e341f6
task_id: t-79422491
freeze_date: 2026-10-12
---

# Agent capability matrix (frozen 2026-10-12)

Mission 753, task t-79422491: "Freeze a vendor-version capability matrix for
streaming/approval/cancel/steer/history/resume/Profiles/privacy/usage."

This is the human-readable mirror of the machine-readable data in
`internal/agentcapabilities/matrix.go` (`FrozenMatrix()`), which uses the
pure `Declaration`/`Scope`/`Claim`/`Evidence` contract shipped by the prior
bounded unit (task t-a4876a19, `docs/design-753-capability-contract.md`).
`internal/agentcapabilities/matrix_test.go` asserts this data against the
real routing source so the declaration and the implementation cannot
silently diverge (see "Drift test" below). Nothing here changes runtime
routing, policy, or the shipped `providerparity` catalog -- it is data plus a
regression gate, exactly what t-a4876a19's design doc scoped t-79422491 to
produce.

## How to read this

- **Level**: `Supported` / `Degraded` / `Unavailable` / `Unknown`
  (`providerparity.Level`, reused verbatim rather than inventing a second
  vocabulary).
- **Scope**: engine + exact installed CLI version + transport + protocol
  version, as pinned on 2026-10-12. A CLI upgrade invalidates the scope by
  design (`Scope.Validate` refuses "latest"/"unknown"/any unpinned
  placeholder) -- re-verify and re-freeze on upgrade, per the project's
  "external contract, re-verify on CLI upgrade" doctrine (CLAUDE.md,
  multi-agent chat proxy section).
- **Evidence**: every `Supported`/`Degraded` claim cites a real, hermetic
  `go test` run (zero network, zero provider spend) that exercises the exact
  adapter code path, by test name. `Unavailable` claims cite either the same
  kind of fixture (when an existing test names the negative outcome) or a
  direct source-code citation (`file.go`, no vendor doc). Raw test logs
  (PASS/FAIL + test names only, no transcript content) are retained at
  `/private/tmp/commandem-753-matrix-evidence.uETkxR/*.log`, chmod 600.

## Installed CLI versions at freeze time (read-only `--version`, no spend)

| Agent | CLI | Installed version |
| --- | --- | --- |
| claude | `claude` | 2.1.281 |
| codex | `codex` | codex-cli 0.160.0 |
| gemini | `gemini` | 0.59.0 |
| antigravity | `agy` (not `antigravity` -- see Limitations) | 1.2.3 |
| goose | `goose` | 1.51.0 (identity-verified as Block's agent, see Limitations) |

## The matrix

Seven scopes: claude has one transport (a persistent stream-json proxy);
codex and gemini each have two (an unwatched resume-per-turn transport used
by default/plan/full-auto/unattended calls, and a watched transport reached
via `chat --approve`); antigravity and goose have one each (resume-per-turn,
no watched/approval transport exists for either).

Legend: S = Supported, D = Degraded, U = Unavailable.

| Scope | Streaming | Approvals | Cancel | Steer | History (list/view) | Resume | Profiles | Incognito | Strict privacy | Usage |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| claude / stream-json (2.1.281) | S | S | S | **U** | S / S | S | S | S | S | S |
| codex / exec-json (0.160.0, unwatched) | D | U | S | U | S / S | S | S | U | S | D |
| codex / app-server-stdio (0.160.0, `--approve`) | S | S | S | **S** | S / S | S | S | U | S | D |
| gemini / headless-stream-json (0.59.0, unwatched) | S | U | S | U | S / S | S | S | U | S | D |
| gemini / acp-stdio (0.59.0, `--approve`) | S | S | S | **U** | S / S | S | S | U | S | S |
| antigravity / stream-json-stdout (agy 1.2.3) | S | U | S | U | U / U | S | U | U | U | U |
| goose / cli-resume-per-turn (1.51.0) | S | U | S | U | U / U | S | U | U | U | D |

Full detail (why each cell is what it is, with code citations) lives in
`internal/agentcapabilities/matrix.go`'s per-scope `Claim.Detail` strings and
`Evidence.Reference` fields -- this table is a summary, not the source of
truth.

## The headline finding this freeze surfaces

**Only one scope in the entire matrix has real same-turn active steering:
codex's watched `app-server-stdio` transport (`turn/steer`, shipped
2026-10-10, commit `945da091`).** Every other scope -- including claude's
persistent stream-json proxy, which one might assume could steer since it
holds an always-open stdin -- only *queues* a busy-time follow-up as the next
turn. This is a real, code-verified asymmetry, not an oversight:

- `internal/agents/agentproxy.go`'s steering flag is
  `agent.Name() == "codex" && !opts.Unattended && CodexApprovalEnabled(opts)`
  -- codex-only, by construction, on both its own transports (the unwatched
  one fails the `CodexApprovalEnabled` check) and on gemini's watched ACP
  transport (which has an equally open stdin and even a protocol-level
  `session/cancel`, but no steer wiring at all).
- Claude's mid-turn stdin write is forwarded to the provider before the
  current turn's result returns, but it lands as the model's *next* turn,
  not inside the active one. This matches the project's own prior research
  (`docs/design-codex-steering-investigation.md`'s "Claude comparison" row
  and the `reference_claude_midturn_stdin_autoqueue.md` project memory) --
  re-verified here as part of freezing the matrix, not re-litigated.

A second, smaller but real asymmetry: **gemini's watched ACP transport has a
strictly better usage meter than its own unwatched transport** (mid-turn
`usage_update` against the live context window, vs. token counts only at the
very end of the turn) -- the opposite pattern from history/resume/approvals,
where the watched transport is a strict superset of the unwatched one with
one exception (steering, which neither gets). Streaming also differs
*within* one engine: codex's unwatched `exec --json` transport emits whole
message bodies per step (no token-level delta event exists on that
transport), while its watched `app-server` transport streams true token
deltas -- Degraded vs. Supported for the identical engine depending only on
which transport reached it.

## Capabilities out of scope for this freeze

The task names streaming/approval/cancel/steer/history/resume/Profiles/
privacy/usage. This freeze declares exactly those nine, mapped onto
`agentcapabilities`' existing 16-entry vocabulary as `Streaming`,
`Approvals`, `Cancellation`, `ActiveSteering`, `HistoryList` + `HistoryView`,
`NativeResume`, `NamedProfiles`, `Incognito` + `StrictPrivacy`, and
`UsageReport`. Deliberately **not** declared here: `Launch`, `Images`,
`Trace`, `Replay`, `ExternalArchiveView`. The last four already have
separate, reused grades in `providerparity.Baseline()` for
claude/codex/gemini/local; re-grading them under a second schema would be
exactly the "reopening or relabeling" `docs/design-agent-portability.md`
says the agent-portability plan must not do. `Launch` (can the engine be
spawned at all) is implicit in every other claim existing for a scope and
was not separately worth a claim here.

## Limitations (stated, not hidden)

- **`local` and `api:<name>` providers are not frozen.** `Scope.Validate`
  requires an exact, pinned `vendor_version`; both are server/model-
  configurable at runtime with no fixed vendor release to pin. Forcing a
  placeholder value (`"unknown"`, `"default"`, ...) through would be exactly
  the version-placeholder case the contract refuses by design -- confirmed by
  this freeze's own drift test (`TestFrozenMatrixAnchorsMatchRoutingSource`'s
  sibling, `TestScopeRejectsMissingWildcardAndUnpinnedVersions`, already
  shipped in `contract_test.go`). Their confinement/guardrail mechanics
  (`internal/agents/localconformance.go`, `localagent.go`) are real and
  tested, but they are not a *vendor* capability matrix the way the other
  seven scopes are.
- **antigravity's CLI binary is `agy`, not `antigravity`.** The engine name
  stays `"antigravity"` (matching `LookupTurnAgent`'s routing id throughout
  `internal/agents`); `vendor_version` is read from the installed
  `agy --version`.
- **goose's "not installed" adapter comment is stale for this environment.**
  `internal/agents/agentproxy.go`'s `gooseAgent` doc comment was written
  "DOCS-GROUNDED + UNVERIFIED... goose is not installed in this
  environment." This freeze's environment *does* have goose 1.51.0 on PATH,
  and `GooseVersionIsBlock` (the identity check guarding against
  `pressly/goose`, an unrelated database-migration tool sharing the binary
  name) passes against it (a bare `1.51.0`, not a `"goose version vX"`
  banner). No live `goose run` turn was exercised in this freeze -- only the
  read-only `--version` check, per this task's no-provider-spend scope --
  so the Supported/Degraded grades above rest on the adapter's own hermetic
  fixture tests (`TestGooseCommandShape`, `TestGooseMapEventFixture`), not a
  real model turn.
- **Named-Profile nuance is collapsed to one `profile: "default"` scope per
  engine.** `providerparity.Baseline()` already splits several surfaces into
  separate default-Profile and named-Profile grades (e.g. claude's
  `UsageReport` is `Supported` default / `Degraded` named). This freeze
  reuses the *default*-Profile grade uniformly rather than doubling every
  scope into a default/named pair; a named-Profile-specific capability
  freeze is future work, not a gap in this one (noted, not silently
  dropped).
- **Evidence is fixture-qualified, not live-account-qualified.** Per
  `Evidence.validate()`'s own contract, `Documentation` basis can never
  satisfy a `Supported`/`Degraded` claim -- but "Fixture" here means a
  pinned, hermetic `go test` exercising the real adapter code against a
  fake/offline peer (the same "two exact offline peers" pattern
  `internal/agenttransport` used for task t-7a551b4f), not a real vendor
  account/model run. No claim in this freeze is `Live` basis. That is
  consistent with this task's explicit no-provider-spend scope, and it is
  the reason `Scope.Platform`/`Scope.Profile` pin "what was tested" rather
  than implying "what a specific paid account will do."

## Drift test

`internal/agentcapabilities/matrix_test.go` adds four checks specific to
this freeze (on top of the pre-existing pure-contract tests from
t-a4876a19):

1. `TestFrozenMatrixDeclarationsValidate` -- every frozen `Declaration`
   passes `Validate()`, and no two scopes collide.
2. `TestFrozenMatrixResolvesEveryDeclaredClaim` -- `Resolve` returns exactly
   the frozen claim for every (scope, capability) pair.
3. `TestFrozenMatrixFixtureEvidenceNamesRealTests` -- drift direction one:
   every `Fixture`-backed claim's `Evidence.Reference` names a
   `file.go:TestName` token, and that exact `func TestName(` must still
   exist in that file. A renamed or deleted test fails this immediately.
4. `TestFrozenMatrixAnchorsMatchRoutingSource` -- drift direction two: a
   short table of hand-picked, EXACT source literals (the codex-only
   steering predicate, the watched-interactive predicate, antigravity's
   hardcoded `reported := false`, the antigravity Profile refusal string,
   privacygate's `agentaccount.Supports` gate, incognito's default-refusal
   branch, and providerparity's closed four-provider list) must still be
   present verbatim in the named source file. If the routing predicate a
   claim describes changes shape, this fails.
5. `TestFrozenMatrixCoversExactlyTheTaskNamedCapabilities` -- every scope
   declares exactly the nine task-named capabilities, no silent addition or
   removal.
6. `TestFrozenMatrixSupportedOrDegradedClaimsAreQualified` -- re-asserts the
   qualification rule over the real data (belt-and-suspenders on top of
   `Validate()`).

**Validated red/green in this freeze session** (not merely written, actually
exercised): `TestFrozenMatrixAnchorsMatchRoutingSource` was run against a
simulated drift (`agentproxy.go`'s steering predicate rewritten to
`(agent.Name() == "codex" || agent.Name() == "gemini") && ...`) and failed
with an explicit message naming the broken anchor; the source was then
restored byte-for-byte (`diff` confirmed) and the test passed again.
Separately, `TestFrozenMatrixFixtureEvidenceNamesRealTests` was run against a
simulated test rename (`TestCodexSteeringAcceptedInActiveTurn` ->
`...Renamed`) and failed naming the exact missing function; the rename was
reverted and the test passed again. Both directions of "the matrix and the
code it describes cannot silently diverge" are proven to actually fire, not
just asserted to exist.

## Explicitly deferred (next Mission 753 tasks, not done here)

Per the owning task's scope and `docs/design-753-capability-contract.md`'s
own closing line ("Tasks t-79422491 and t-7575f3e8 receive this bounded
foundation, not a completed vendor matrix or runtime capability
promotion"):

- **t-fb73f1f3** -- qualify pinned fake transports and extract only
  mechanics two fixtures actually share (building on
  `internal/agenttransport`, t-7a551b4f); Gemini ACP's egress/sandbox rules
  stay provider-owned.
- **t-7575f3e8** -- extend the capability/external-archive declarations
  deliberately and wire them into a runtime catalog that fails closed on an
  unavailable/unknown operation. This freeze is data a future consumer can
  `Resolve`/`Require` against; nothing in `internal/agents` reads
  `FrozenMatrix()` yet, and that is intentional -- promoting it into runtime
  routing is t-7575f3e8's job, not this one's.
- **t-62d97dac** -- prove request delivery and negative identity/permission/
  protocol controls, plus regression gates, for OTHER engines as they are
  added (OpenCode, Copilot CLI, Grok Build, Muse Code -- none installed or
  adapted yet; see `docs/design-agent-portability.md`'s engine table).
- **Mission 754 (OpenCode)** and the other `docs/design-agent-portability.md`
  queued Missions (755 Copilot, 756 Grok Build, 757 Muse Code, 758 Windsurf,
  759 Cursor) are untouched by this freeze.
