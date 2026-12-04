---
status: frozen
mission_id: m-b4e341f6
task_id: t-79422491
freeze_date: 2026-10-12
corrected_date: 2026-10-13
---

# Agent capability matrix (frozen 2026-10-12, corrected 2026-10-13)

**Correction (2026-10-13), two parts:**

1. The claude `stream-json` scope's `ActiveSteering` claim below was
   originally `Unavailable`. A real-account sample (Mission 663, task
   `t-ccb193e2`) showed claude incorporating a mid-turn correction into the
   SAME turn when it arrives before the model has started streaming that
   turn's final text (verified for a correction sent while a tool call is
   still pending). The claim is now `Degraded`, stating both the positive
   and negative condition explicitly; see "The headline finding, corrected"
   below and `internal/agentcapabilities/matrix.go`'s `claudeDeclaration()`
   for the full Detail/Evidence text.
2. A SEPARATE, codex-only bug (an owner report while investigating #1:
   "mid-turn steering isn't working for codex") meant codex's OWN watched,
   steerable `app-server-stdio` scope was unreachable under `AutonomyFull`
   (true full-auto) at `bypassPermissions` mode -- exactly the app's real
   configuration. Fixed in `internal/agents/codexapproval.go` +
   `codexguarded.go`; see "A second bug, found investigating the first"
   below. The `codexAppServerDeclaration` claim's Detail/Evidence were
   updated to state the corrected condition.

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
| antigravity | `agy` (not `antigravity` -- see Limitations) | 1.2.3 |
| gemini (legacy, API key) | `gemini` | 0.59.0 |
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
| claude / stream-json (2.1.281) | S | S | S | **D (corrected 2026-10-13, condition below)** | S / S | S | S | S | S | S |
| codex / exec-json (0.160.0, unwatched) | D | U | S | U | S / S | S | S | U | S | D |
| codex / app-server-stdio (0.160.0, `--approve`) | S | S | S | **S** | S / S | S | S | U | S | D |
| antigravity / stream-json-stdout (agy 1.2.3) | S | U | S | U | U / U | S | U | U | U | U |
| gemini / headless-stream-json (0.59.0, unwatched, legacy) | S | U | S | U | S / S | S | S | U | S | D |
| gemini / acp-stdio (0.59.0, `--approve`, legacy) | S | S | S | **U** | S / S | S | S | U | S | S |
| goose / cli-resume-per-turn (1.51.0) | S | U | S | U | U / U | S | U | U | U | D |

Note (2026-12-03): the `antigravity` rows reflect the 2026-10-12 freeze (`agy
1.2.3`, headless transport only). Workspace-hook approvals, named-profile
`account status`, and the 2026-11-30 canary results are recorded in
`docs/antigravity-adapter-assessment.md` (see its 2026-12-03 update); the grid
has not been re-graded for them.

Full detail (why each cell is what it is, with code citations) lives in
`internal/agentcapabilities/matrix.go`'s per-scope `Claim.Detail` strings and
`Evidence.Reference` fields -- this table is a summary, not the source of
truth.

## The headline finding, corrected (2026-10-13)

The original freeze claimed only one scope in the entire matrix has real
same-turn active steering (codex's watched `app-server-stdio` transport,
`turn/steer`, shipped 2026-10-10, commit `945da091`), and that claude's
persistent stream-json proxy -- despite holding an always-open stdin --
only *queues* a busy-time follow-up as the next turn. **That second half is
wrong, and a real-account sample found it wrong, not a re-reading of the
same prior evidence:**

- `internal/agents/agentproxy.go`'s steering flag is still
  `agent.Name() == "codex" && !opts.Unattended && CodexApprovalEnabled(opts)`
  -- codex-only, by construction, on both its own transports (the unwatched
  one fails the `CodexApprovalEnabled` check) and on gemini's watched ACP
  transport (which has an equally open stdin and even a protocol-level
  `session/cancel`, but no steer wiring at all). This part of the original
  finding stands: codex's `turn/steer` is still the only *explicit, wire-
  level* same-turn correction primitive in this matrix.
- Claude's mid-turn stdin write (`classifyInput`, `internal/agents/chat.go`)
  is forwarded to the provider immediately and unconditionally, before the
  current turn's result returns -- commandem's own code makes no decision
  about whether that lands in the active turn or the next one. **Which one
  happens is decided entirely by claude's own turn state at the moment it
  reads the line, and the two cases are now each independently verified:**
  - If the follow-up arrives *after* the model has already started
    streaming the active turn's final assistant text, it auto-queues as a
    separate next turn (the original 2026-07-05 finding: `TestProbeMidTurnStdin`,
    `COMMANDEM_PROBE_MIDTURN=1`, claude 2.1.165 -- two `result` events, the
    correction answered only in the second). This is what
    `docs/design-codex-steering-investigation.md`'s "Claude comparison" row
    and the `reference_claude_midturn_stdin_autoqueue.md` project memory
    describe, and it still holds for that condition.
  - If the follow-up arrives *before* that streaming starts -- verified for
    the case of a correction sent while a tool call issued by the same turn
    is still awaiting its result -- it lands in that SAME single turn:
    Mission 663 task `t-ccb193e2`'s 2026-10-12/13 real-account sample
    (claude 2.1.281) ran this exact scenario twice (`arm2c_trial1`,
    `arm2c_trial2`) and both trials produced exactly one `result` event
    whose final text *is* the correction, with no second `result` inside a
    120-second post-result observation window (ruling out "it was just a
    fast second turn"). The codex unwatched negative control run in the
    same sample (`arm1c_trial1`) reproduced the classic delayed pattern in
    the identical harness for contrast: `BASELINE` in one `result`, then
    `OVERRIDE` in a distinct, later `result`.
  - `TestClassifyInputAcceptedMidTurn` (`internal/agents/chat_sidecar_test.go`)
    only proves the proxy writes both lines through and emits
    `accepted_mid_turn` -- a delivery receipt, not evidence of which of the
    two conditions above a given write lands in. The original freeze cited
    it (indirectly, via the project memory) as if the *question* were
    settled; it only ever settled the *delivery* half.

So claude's `ActiveSteering` claim is now `Degraded`, not `Unavailable`:
real same-turn correction exists on claude's persistent proxy, but only
under a specific, now-named timing condition -- a materially different
mechanism from codex's explicit `turn/steer` RPC (no turn-id correlation,
no exactly-once guarantee, no failure signal if the timing window is
missed), and the comparative framing in
`docs/design-codex-steering-investigation.md` that treated claude as a
non-steering baseline is noted there as superseded, not deleted.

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

## A second bug, found investigating the first: codex's OWN steering was gated by autonomy tier (2026-10-13)

While confirming claude's corrected claim above, a live owner report --
"mid-turn steering isn't working for codex" -- surfaced a SEPARATE,
codex-only bug in the condition that selects the `app-server-stdio` scope at
all. `CodexApprovalEnabled` (`internal/agents/codexapproval.go`) decides
BOTH "should an approval card ever show" AND "should this session use the
watched, steerable transport" with one boolean, and it used to exclude
`AutonomyFull` (true full-auto, no gate) from the watched transport exactly
the same way it correctly excludes `AutonomyStandard` -- conflating "no
cards" with "no transport", when those are different questions. Reproduced
live (isolated throwaway project + support dir, zero cost -- `hello` fires
before any codex process spawns): `--mode bypassPermissions` with
`COMMANDEM_CHAT_AUTONOMY=full` (the exact app-side config a `commandem.
chatAutonomy=full` UserDefaults value plus any per-project `bypassPermissions`
codex mode produces) advertised `["interrupt"]` only; the identical
invocation with `autonomy=guarded`, or with `--mode default`, advertised
`["interrupt","approvals","steer"]`.

Fix (`internal/agents/codexapproval.go` + `internal/agents/codexguarded.go`,
2026-10-13): `CodexApprovalEnabled` now also admits `AutonomyFull` into the
watched transport (Standard is deliberately left excluded -- it has no
scoped auto-approve path, so turning the transport on for it would add a
wave of brand-new prompts). To keep Full's existing zero-prompt contract
true on the NEW transport, `codexGuardedAllows` (shared with gemini's ACP
approval flow) gained a `fullAuto` branch that silently auto-accepts every
request under `Mode=="bypassPermissions" && Autonomy==AutonomyFull` --
including hard-floor-shaped commands and native sandbox/network expansions,
matching `localtools.go`'s identical, pre-existing `AutonomyFull` fast path
for local models -- while still deferring to an explicit policy "ask" or
"deny" rule first. `TestCodexApprovalModeBoundary` and the new
`TestCodexGuardedAllowsFullAutoApprovesWithoutPrompting`
(`internal/agents/codexapproval_test.go`) pin both halves: Full reaches the
transport, and reaching it adds zero new prompts. `GeminiApprovalEnabled`
has the identical pre-fix formula and was deliberately left unchanged here
(gemini has no `ActiveSteering` capability on either transport regardless,
so this fix's trigger does not apply to it) -- a known, recorded gap, not a
silent inconsistency.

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

## Configured servers (local models)

The vendor matrix above cannot hold the `local` engine: it needs an exact
`vendor_version`, and a local server is configured at runtime. This table is
the deliberate non-vendor companion, scoped by **server kind** (the four
OpenAI-compatible servers commandem probes by default) and, where a claim only
holds for one model family, by **model**. It pins no version. A different
server build or model can differ.

No row was run against a real server of its kind: the fixtures use a generic
OpenAI-compatible fake, so every row reads "no" under "Verified on a real
server". A documentation-only claim is never graded Supported.

The table is generated from `internal/agentcapabilities/configured_server.go`
and pinned by `configured_server_test.go`, which fails when a default endpoint
in `internal/llm` has no row, a cited fixture test is gone, a source anchor
(the reasoning field names, the usage flag, the `qwen3-coder` family) changed,
or this table differs from the generated one.

<!-- configured-servers:begin (generated by internal/agentcapabilities; edit configured_server.go) -->
| Server kind | Default endpoint | Feature | Model | Grade | Basis | Verified on a real server |
|---|---|---|---|---|---|---|
| ollama | `http://localhost:11434/v1` | streaming | any | supported | fixture | no |
| ollama | `http://localhost:11434/v1` | tool_calls | any | degraded | fixture | no |
| ollama | `http://localhost:11434/v1` | text_tool_fallback | qwen3-coder | supported | fixture | no |
| ollama | `http://localhost:11434/v1` | reasoning_stream | any | degraded | documentation | no |
| ollama | `http://localhost:11434/v1` | usage_report | any | degraded | fixture | no |
| LM Studio | `http://localhost:1234/v1` | streaming | any | supported | fixture | no |
| LM Studio | `http://localhost:1234/v1` | tool_calls | any | degraded | fixture | no |
| LM Studio | `http://localhost:1234/v1` | text_tool_fallback | qwen3-coder | supported | fixture | no |
| LM Studio | `http://localhost:1234/v1` | reasoning_stream | any | supported | fixture | no |
| LM Studio | `http://localhost:1234/v1` | usage_report | any | degraded | fixture | no |
| vLLM | `http://localhost:8000/v1` | streaming | any | supported | fixture | no |
| vLLM | `http://localhost:8000/v1` | tool_calls | any | degraded | fixture | no |
| vLLM | `http://localhost:8000/v1` | text_tool_fallback | qwen3-coder | supported | fixture | no |
| vLLM | `http://localhost:8000/v1` | reasoning_stream | any | supported | fixture | no |
| vLLM | `http://localhost:8000/v1` | usage_report | any | degraded | fixture | no |
| llama.cpp | `http://localhost:8080/v1` | streaming | any | supported | fixture | no |
| llama.cpp | `http://localhost:8080/v1` | tool_calls | any | degraded | fixture | no |
| llama.cpp | `http://localhost:8080/v1` | text_tool_fallback | qwen3-coder | supported | fixture | no |
| llama.cpp | `http://localhost:8080/v1` | reasoning_stream | any | supported | fixture | no |
| llama.cpp | `http://localhost:8080/v1` | usage_report | any | degraded | fixture | no |
<!-- configured-servers:end -->

## Limitations (stated, not hidden)

- **`local` and `api:<name>` providers are not frozen** in the vendor matrix (`local` has the configured-server table above; `api:<name>` has none). `Scope.Validate`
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
- **Evidence was fixture-qualified at the original 2026-10-12 freeze, not
  live-account-qualified -- one claim is now the exception.** Per
  `Evidence.validate()`'s own contract, `Documentation` basis can never
  satisfy a `Supported`/`Degraded` claim -- but "Fixture" here means a
  pinned, hermetic `go test` exercising the real adapter code against a
  fake/offline peer (the same "two exact offline peers" pattern
  `internal/agenttransport` used for task t-7a551b4f), not a real vendor
  account/model run. At the original freeze, no claim was `Live` basis,
  consistent with that task's explicit no-provider-spend scope. The
  2026-10-13 correction to claude's `ActiveSteering` claim is the first
  `Live`-basis claim in this matrix: the contract has supported `Live`
  evidence since task t-a4876a19 (`Evidence.validate`'s `Fixture, Live`
  case), this freeze simply had none until a real-account sample (Mission
  663) produced the evidence a hermetic fixture cannot -- actual model
  behavior on a real account, not a fake/offline peer's scripted response.
  Every other claim in this matrix is still Fixture (or Documentation for a
  negative) basis.

## Drift test

`internal/agentcapabilities/matrix_test.go` adds four checks specific to
this freeze (on top of the pre-existing pure-contract tests from
t-a4876a19):

1. `TestFrozenMatrixDeclarationsValidate` -- every frozen `Declaration`
   passes `Validate()`, and no two scopes collide.
2. `TestFrozenMatrixResolvesEveryDeclaredClaim` -- `Resolve` returns exactly
   the frozen claim for every (scope, capability) pair.
3. `TestFrozenMatrixFixtureEvidenceNamesRealTests` -- drift direction one:
   every `Fixture`- or `Live`-backed claim's `Evidence.Reference` names a
   `file.go:TestName` token, and that exact `func TestName(` must still
   exist in that file. A renamed or deleted test fails this immediately.
   Widened to `Live` on 2026-10-13 alongside this freeze's first `Live`
   claim (claude's corrected `ActiveSteering` cell): its Reference cites two
   real go tests (the probe that established the negative/queued condition,
   and the unit test proving the proxy's write-through) even though the
   claim's positive condition is evidenced by a real-account session, not a
   go test -- the same test-name drift protection still applies to whatever
   test names a `Live` Reference happens to cite.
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

**Validated red/green again for the 2026-10-13 correction:** after widening
`TestFrozenMatrixFixtureEvidenceNamesRealTests` to also check `Live`-basis
claims and correcting claude's `ActiveSteering` cell, `TestProbeMidTurnStdin`
(cited in the new claim's Evidence.Reference) was renamed to
`TestProbeMidTurnStdinRenamed` in `internal/agents/probe_midturn_test.go`;
the test failed with `claude/active_steering: Fixture evidence cites
internal/agents/probe_midturn_test.go:TestProbeMidTurnStdin, but no "func
TestProbeMidTurnStdin(" exists in that file`. The rename was reverted
byte-for-byte (confirmed via `git status` showing no diff) and the test
passed again, now verifying 64 citations (62 before the correction).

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
