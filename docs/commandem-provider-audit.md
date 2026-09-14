# Commandem provider architecture audit

Date: 2026-09-12. Scope: the architecture and delivery paths relevant to adding
Codex alongside Claude, including review of the uncommitted implementation.
This is not an exhaustive review of every subsystem or a security certification.

Trigger: the owner questioned whether the initial model-selector patch reflected
how Commandem actually works. The audit confirms that it did not go far enough.
The provider implementation phase has been reopened; the earlier completion
claim covered compilation and narrow tests, not a working provider lifecycle.

## Architecture to preserve

Commandem is the layer above coding agents: it coordinates projects, execution,
policy, and attention. The vendor CLI owns the model and its tool loop.

| Boundary | Existing owner | Implication for Codex work |
| --- | --- | --- |
| Project contract and index | `commandem.toml`/legacy `polaris.toml`, `internal/registry`, `internal/support` | Resolve project and global settings consistently; the desktop is not the only client. |
| Observation and attention | `internal/sources` -> `internal/snapshot` -> `internal/rules` -> `commandem stream` | Adding a chat picker does not add provider activity or usage coverage everywhere. |
| Interactive agent dispatch | `internal/agentcli`, `internal/actions`, `cmd/commandem/verbs.go` | Native CLI registry and provider precedence already exist. |
| Persistent Claude chat | `internal/agents/chat.go`, `cmd/commandem/chat.go` | Emits the lifecycle events the desktop was built around. |
| Codex/Gemini/Goose chat | `internal/agents/agentproxy.go` | Runs a subprocess per turn and translates only part of that lifecycle. |
| One-shot AI queries | `internal/llm` | A different provider abstraction: `openai` prefers Codex CLI and can use an API fallback. Its `--model` vocabulary is not the chat model-ID vocabulary. |
| Local model selection | `cmd/commandem/model.go` | Configures a local OpenAI-compatible server; it is not the coding-agent model picker. |
| Desktop chat lifetime | `ChatRegistry`, `ProjectViewState`, `CommandemChat`, `ChatPaneView` | Preferences, running session ownership, and displayed identity need to agree. |
| History/search | `CommandemSessions`, `cmd/commandem/sessions.go`, `chatsearch.go`, `internal/sessiongraph`, `internal/sources/codex` | Cross-provider search/graphs already exist; ordinary history/resume is still Claude-oriented. |
| Usage | `cmd/commandem/usage.go`, `internal/anthropicusage`, `CommandemUsage` | Aggregate consumption and quota are Claude-specific. Turn tokens are a different measurement. |
| Product identity | `AgentIdentityPrefs`, `CommanderSummon`, `internal/persona` | The configurable Commander name is distinct from engine attribution and model identity. |
| Shipping | `Makefile`, `menubar/build.sh`, `scripts/git-hooks/post-commit` | Two installed artifacts must agree: the Swift app and the Go executable it launches. |

Some comments and documentation lag the code: for example, `agentcli` still
claims in-app chat is Claude-bound although turn-agent adapters exist. The old
file counts and some Polaris names also remain. This audit used implementations
and probes to resolve those inconsistencies rather than treating every comment
as a current guarantee.

## Findings, in priority order

### 1. Model switching can strand the next Codex message (P1)

**Follow-up: fixed locally, installation pending.** The turn proxy now emits
`ready` before reading input and publishes discovered session IDs as `session`
events. Both are needed: readiness releases the queued message, and the session
event lets the desktop resume the existing conversation when changing models.
A real-pipe Go regression reproduced the pre-fix deadlock. The desktop/Go
integration test uses the built CLI and a fixture Codex executable to verify
first turn -> stop -> model change -> resume -> exactly one queued delivery,
including the model argument and retained thread ID. Run it with
`make menubar-chat-test`. The fixed build passes 41 focused Swift tests and the
relevant Go adapter tests, including a race-enabled run. Provider-switch
ownership, history across app launches, and the other findings below remain open.


[Composer submission](../menubar/Sources/CommandemMenuBar/ChatComposerViews.swift), [desktop event handling](../menubar/Sources/CommandemMenuBar/CommandemChat.swift), [turn proxy](../internal/agents/agentproxy.go).

**Evidence:** `ChatComposerViews.submit` sets `pendingResend` and restarts after
a model change. `CommandemChat.handle` drains that queue only on `ready`.
`ChatViaAgent` emits `hello` and then reads stdin; it never emits `ready`.
A local Swift probe confirms that processing the Codex hello leaves the pending
message intact. A Go probe confirms that proxy startup emits only hello.

**Effect:** the newly exposed Codex model switch can wait for an event the proxy
will never produce, while the proxy waits for the message the UI has queued.

**Origin/confidence:** existing protocol mismatch newly exposed by my patch;
the two ends were reproduced locally. No authenticated model call was needed.

**Required change:** define and implement the common ready/session/result
contract, then test an actual model-change -> restart -> delivery sequence.
Argument-shape tests alone cannot establish this behavior.

### 2. Provider switches can reuse another provider's session ID (P1)

**Follow-up:** shared pane/model restarts now check provider ownership and explicit
picks; provider changes restore their own saved conversation. See the auto-resume
follow-up for validation and remaining history/action scope.

[Conversation restart](../menubar/Sources/CommandemMenuBar/CommandemChatPane.swift), [preference state](../menubar/Sources/CommandemMenuBar/ChatPrefs.swift).

**Evidence:** the `.task(id: chatKey)` restart in `CommandemChatPane.swift`
unconditionally prefers `chat.sessionID` over `effectiveResume`. The key changes
for provider changes as well as mode/autonomy changes. There is no provider
ownership comparison at the point where that ID is reused. Setting the picker
to `.fresh` in my patch does not override the preferred live ID.

**Effect:** switching a live Claude chat to Codex can send Claude's session ID to
Codex, and the reverse direction has the same problem. The UI can also relabel
outgoing messages from the newly selected provider before the restart completes.

**Origin/confidence:** pre-existing restart logic; confirmed by source tracing
and comparison with HEAD. The precise vendor response to a foreign ID was not
probed against an account.

**Required change:** track session ownership explicitly. Preserve a live ID only
for a compatible restart of the same conversation and provider. Test both
provider-switch directions and explicit New/History selections.

### 3. Desktop selection and CLI routing disagree (P1)

**Follow-up:** desktop Claude selection now passes `--agent claude` explicitly.
Inherited default synchronization and backend-reported attribution remain open.

[Desktop launch](../menubar/Sources/CommandemMenuBar/CommandemChat.swift), [CLI precedence](../cmd/commandem/chat.go), [preference synchronization](../menubar/Sources/CommandemMenuBar/PrefsSync.swift).

**Evidence:** `CommandemChat.launchArguments` omits `--agent` when Claude is
selected. `cmdChat` resolves an omitted flag through project `agent`, then
`settings.toml` agent, then Claude. `ChatAgentPrefs` instead reads desktop
UserDefaults. `PrefsSync` does not reconcile the default chat agent with the
CLI's `agent` preference. The Swift argv probe reproduces the omitted flag.

**Effect:** a desktop selector and its labels can say Claude while the CLI
launches Codex. A Claude model alias can then reach the wrong backend. Changing
labels based only on the selected preference does not prove engine identity.

**Origin/confidence:** pre-existing, still present after my patch. The exact
precedence and argv mismatch are verified; it is a plausible explanation for
confusing identity, not proof of which backend produced the owner's earlier reply.

**Required change:** explicitly route every concrete desktop selection, including
Claude. Define how inherited project/global defaults appear in the UI, and show
actual provider/model metadata from the backend when available.

### 4. Advertised actions exceed the Codex adapter's capabilities (P1/P2)

[Command menu](../menubar/Sources/CommandemMenuBar/ChatComposerClusters.swift), [turn input decoding](../internal/agents/agentproxy.go).

**Evidence:** the shared command menu exposes image attachment, compact, and fork.
The turn proxy decodes only `text`. Its command interface has no image argument.
An image-only JSON input produced zero turns and no error in a local Go probe.
The desktop's fork flag is only emitted for Claude; compact is sent as the text
`/compact`. Commander summons are rewritten to a Claude subagent instruction
without checking the provider.

**Effect:** attached content can disappear silently; other actions suggest
semantics that this adapter does not implement. Ordinary text reaching a model
is not equivalent to a vendor control command.

**Origin/confidence:** pre-existing. Silent image-only loss reproduced; control
and delegation limitations established by source tracing. Vendor interpretation
of ordinary slash-command text is not claimed.

**Required change:** expose capabilities through the backend contract. Implement
supported features or disable them with a reason. Never silently drop input.

### 5. Codex history and desktop resume remain incomplete (P2)

**Follow-up:** app-owned Codex Auto and bounded transcript replay are implemented
locally. The ordinary history picker remains Claude-only. See the auto-resume
follow-up for the cold-start migration limit and verification.

[Desktop session reader](../menubar/Sources/CommandemMenuBar/CommandemSessions.swift), [Codex history reader](../internal/sources/codex/codex.go).

**Evidence:** ordinary `CommandemSessions.list` requests `sessions --json`, the
Claude-oriented list. `CommandemChat.resumeID` returns nil for every non-Claude
agent, even for an explicit `.resume(id)`; a Swift probe confirms this. Codex
`thread.started` returns an internal ID but no visible session event from its
mapper. The follow-up to finding 1 now publishes this ID from the proxy; that
closes the in-process model-restart gap, not provider-qualified history. The proxy stamps result session IDs, which is not the same as implementing
the desktop's session event and persistence contract.

**Effect:** successful successive turns inside one proxy do not establish
history selection, session discovery, or restart/reboot continuity in the app.

**Origin/confidence:** pre-existing; helper behavior and event mapping reproduced.

**Required change:** reuse the existing neutral session readers, give sessions
provider-qualified identities, and persist/resume them by provider. Test across
proxy restarts, project switches, and application relaunch.

### 6. Usage replacement was only a local presentation fix (P2)

[Usage backend](../cmd/commandem/usage.go), [desktop usage contract](../menubar/Sources/CommandemMenuBar/CommandemUsage.swift).

**Evidence:** `usageRow`, aggregate totals, windows, and `CommandemUsage` are built
around Claude stats and Anthropic quota. My change only substitutes turn input/
output tokens in the Codex composer. Global usage surfaces still consume the
Claude report. The Codex adapter does not supply equivalent quota information.

**Effect:** the patch prevents one misleading display but does not provide
fleet-wide Codex usage or quota parity. Tokens, context occupancy, estimated
cost, and subscription headroom cannot be interchanged.

**Required change:** give usage records an explicit provider, source, scope, and
freshness. Preserve supported Claude data; add verified Codex measurements and
explicit unavailable states where measurements cannot be obtained.

### 7. Model/effort and permission configuration are not a shared contract (P2)

[Proposed model catalog](../menubar/Sources/CommandemMenuBar/ChatProviderModels.swift), [agent options](../cmd/commandem/chat.go), [Codex invocation](../internal/agents/agentproxy.go).

**Evidence:** my model catalog is read once from Codex's local cache in Swift,
so other clients cannot share it and the list stays stale until process restart.
Codex effort is not forwarded by the desktop or included in the non-Claude
`ChatOpts` construction. The adapter accepts mode for a first turn, but its
resume command carries no sandbox override. The desktop currently reuses live
sessions for mode changes, contrary to the adapter comment that assumes a fresh
session for those changes.

**Effect/confidence:** model enumeration is desktop-specific, effort parity is
absent, and changed mode semantics on resume are not established. This audit
does not claim a reproduced sandbox escape; it identifies an unpropagated
configuration change that needs a separate verified contract.

**Required change:** keep provider model/capability discovery in the Go-owned
boundary, preserve provider-specific choices, and explicitly define which
configuration changes may resume a session and which require a new one.

### 8. My delivery and validation stopped short of the project's workflow (P2)

[Installed CLI resolution](../menubar/Sources/CommandemMenuBar/CommandemStream.swift), [app installer](../menubar/build.sh), [post-commit delivery](../scripts/git-hooks/post-commit), [test workflow](../CLAUDE.md#how-the-app-is-tested-visually-make-snapshots).

**Evidence:** the desktop resolves the installed CLI from fixed locations in
`CommandemStream.findCommandem`; it does not select the new CLI merely because
it sits next to a preview app. The normal flow is `make install` plus
`./menubar/build.sh release install`, also triggered selectively by the local
post-commit hook. The installer preserves the running process and lets the user
relaunch; it does not normally kill the app.

My cached-artifact build established that the source compiles and links. It did
not update either installed artifact. The separately packaged preview therefore
was not a verified matched app/CLI installation. My new picker also lacked the
snapshot case required by the project's visual-test doctrine. Its sizing test
was useful, but did not cover the assembled chat or model-switch lifecycle.

**Required change:** add the relevant snapshot and scripted lifecycle cases,
verify the matched installed binaries, and retain the existing non-disruptive
relaunch behavior. The current session cannot write the normal installation
destinations; that limitation remains separate from the source defects above.

## Verification and limits

- Compared the disputed routing/restart/event code with HEAD to distinguish
  existing behavior from the uncommitted patch.
- Three Swift diagnostic probes passed by asserting the observed defects:
  omitted Claude agent flag, pending message surviving Codex hello, and ignored
  explicit Codex resume ID. These are diagnostic observations, not acceptance
  tests declaring the implementation correct.
- Two Go diagnostic probes passed: startup has no ready event; image-only input
  silently creates no turn. The startup probe also inspected thread-ID mapping.
- The prior 40 focused Swift tests and Codex argv tests passed, and the app and
  CLI built. Those results remain valid within their narrow scope; they did not
  test the defects this audit found.
- The prior broader Go run failed on sandbox-restricted sockets/process checks.
  Normal SwiftPM testing could not fetch missing dependency submodules. No live
  account request, actual provider switch, installed-app verification, screenshot
  inspection, or interaction soak was completed in this audit.
- No production code was changed during the audit. Existing uncommitted work is
  preserved. Audit probes used local fixtures without credentials or cloud calls.

## Implementation order and completion gates

1. Establish explicit provider routing and session ownership; test disagreement
   between GUI, project, and global defaults.
2. Complete ready/session/result handling for the turn proxy; test queued model
   switches end to end with a fake executable and real pipes.
3. Gate unsupported input/actions and implement provider-qualified history.
4. Move model/capability discovery and provider-specific usage into the shared
   backend contracts consumed by the UI.
5. Add provider fixtures to the existing snapshot/lifecycle harnesses and verify
   a matched app/CLI installation through the normal delivery flow.

Completion means a selected provider actually receives the selected model and
next message, owns the resumed session, and is accurately represented by the
identity, actions, and usage shown. A visible picker is only one part of that.

## Auto-resume follow-up (2026-09-12)

Trigger: returning to Commandem opened a fresh Codex conversation. Recovered the
previous local chat transcript: executable discovery and queued model-switch
readiness/session events were already implemented, while the owner had requested
checks of the connected subsystems. Those existing changes were preserved.

Evidence: `resumeID` rejected every non-Claude agent, the `session` handler saved
only Claude IDs, and the turn proxy never replayed saved messages. The shared
restart path also preferred a live ID without checking its provider.

Changes:

- Save the app's last Codex thread per project in a separate provider namespace.
  Preserve the existing Claude preference keys. Auto resumes only an app-owned
  record; no record means fresh, so unrelated terminal/IDE sessions are not
  silently selected. Older builds did not save this record, so their previous
  Codex thread cannot be identified reliably from these preferences alone.
- Provider changes restore that provider's own saved thread. Compatible restarts
  retain the live thread; explicit New and Claude History choices take precedence.
  A provider change cannot preserve the outgoing provider's visible transcript.
  Explicit desktop Claude selection now always includes `--agent claude`.
- The Go proxy replays Codex history before `ready`, without a model call.
  The reader honors `CODEX_HOME`, verifies ID and project metadata, reads at most
  an 8 MiB tail, and retains at most 120 messages of 8,000 Unicode characters
  each. Modern message records are not duplicated by their event equivalents.
  Missing local history is explained; it does not silently replace the thread.
- Resumed Codex turns propagate the selected sandbox mode using `-c sandbox_mode`
  (the installed CLI's resume help exposes this config override; `-s` is absent).
  Argument tests verify propagation, not vendor sandbox enforcement.

Verification: 96 focused Swift tests pass through normal SwiftPM, including the
real desktop transport + freshly built Go CLI + fixture Codex executable. The
integration drops the old desktop owner and in-memory transcript cache, resolves
from persisted preferences, verifies historical rows, then checks exactly-once
queued delivery on the original thread with a changed model. This models
relaunch state loss; it is not an installed-app reboot or a live-account test.
Go history and proxy tests, including race-enabled runs, pass. Full source-reader
and executable-resolver packages pass. The broader agent suite fails on restricted
socket binding and process inspection/locking checks; it is not reported green.

SwiftPM initially hit a read-only module-cache error, then a compiler crash from
mixing `/tmp` and `/private/tmp` cache aliases. A separate writable module cache
and `--disable-sandbox` for SwiftPM's nested build sandbox allowed the ordinary
build/test path to pass. No outer sandbox permissions were changed.

Remaining subsystem gates:

| Subsystem | Current boundary |
| --- | --- |
| Routing/discovery | Explicit desktop routing repaired; inherited global/project defaults and actual-provider attribution still need broader verification. |
| Session ownership/history | App-owned Codex Auto and transcript replay implemented. Ordinary history picker and session graph resume remain Claude-only. |
| Approvals, actions, cancellation | Existing audit findings remain open; attachments and slash actions need capability gating, and cancellation needs its own lifecycle test. |
| Models, effort, usage | Previous model picker and per-turn token display remain; shared discovery, reasoning effort, quota and usage contracts are unfinished. |
| Installation/update detection | Requires a matched installed app/CLI and update-banner verification. Current session cannot write normal install destinations; no running app was stopped. |

A new pane-key regression assertion initially failed (95/96 passing): saving
Codex's first thread changed Auto's resolved identity without updating the live
pane key. Fixed by rebasing that matching key when the Auto session event is
persisted. The same 96-test run now passes, so persistence does not masquerade
as a request to tear down the live conversation.

Delivery artifacts: built the universal arm64/x86_64 CLI at `commandem` and the
release bundle at `menubar/.build/Commandem.app`. The bundle passes deep/strict
signature verification, and its Mach-O code section matches the release build.
Raw executable bytes differ after bundle signing, as recorded in the roadmap.
The normal CLI install was denied when `lipo` tried to write `~/go/bin`; the
same build with a repository-local `GOBINDIR` succeeded. Installed copies remain
unchanged. Release packaging used the existing build script with only a temporary
SwiftPM `--disable-sandbox` override for the nested-build restriction.

## Input/actions and cancellation follow-up (2026-09-12)

Trigger: the returning owner requested further subsystem work after the previous
session identified the approval gap. This session inspected the installed Codex
0.154.0 CLI and the official app-server protocol. Interactive approvals need a
bidirectional app-server transport; the existing `exec --json` turn adapter has
no approval-response channel. No approval parity or sandbox-policy change is
claimed here. Reasoning effort remains unforwarded; the existing Claude-only
preference must not silently become a Codex setting.

Two adjacent defects were reproduced before fixing them:

- A six-message fixture containing only one ordinary supported text prompt
  executed five vendor turns. Images were discarded, while sidecar questions,
  approval-shaped inputs containing text, and `/compact` reached the main
  conversation. The image-only message silently vanished.
- Stop blocked on the proxy input pipe while the vendor was active. The initial
  regression harness itself blocked writing the interrupt; a goroutine dump
  located it in `io.(*pipe).write`. The harness now bounds its writes so this
  failure reports promptly rather than hanging the test process.

Changes: scan input independently from turn execution, keep pending user turns
ordered and bounded (64 messages / 16 MiB), and cancel the active process group
using the existing group-reaping mechanism. The discovered session survives Stop.
Unsupported attachments reject the entire message instead of sending text alone.
Sidecars return a correlated `sidecar_error`; approval/control messages are never
prompts. Unsupported compact/fork commands fail explicitly. Malformed input,
missing terminal results, output scanner failures, and process failures are
reported instead of leaving the desktop busy indefinitely. Vendor terminal events
are held until process completion, avoiding a success event followed by a process
failure for the same turn.

The Go hello now advertises the actual provider and implemented adapter actions.
The desktop snapshots that capability list into its existing equatable menu state,
disables image/compact/fork actions with a reason, and guards attachment entry
points. Sending a draft with attachments after switching providers keeps the draft
and attachments. Codex summons no longer acquire a Claude subagent instruction;
rewind cannot send a Codex ID to Claude's rewind path. Old backends retain the
established Claude action fallback; unsupported non-Claude actions stay disabled.
This is an adapter capability contract, not a claim about all vendor CLI features.

Verification so far: full Go suite and full agents race suite passed; focused
race regressions also pass after the final input-buffer changes. Nine focused
Swift tests pass, including the real desktop transport + built Go executable +
fixture Codex process. That integration verifies hello capabilities, cross-launch
resume, queued model changes, Stop during generation, and exactly-once delivery
after Stop on the same thread. Missing results, failure after a result, and an
oversized stdout line each produce one terminal error in subprocess regressions.
These are fixture tests, not authenticated model calls or installed-app reboot
verification. Release delivery and broader Swift validation are recorded below.

Build-path evidence: the repository executable was a universal Mach-O from the
previous session. `make build` failed because Go refuses to overwrite that format.
It now builds into a temporary directory and replaces the executable only after
success, preserving the prior binary on a compilation failure.

Broader validation found additional carry-over integration gaps. The first full
Swift run executed 1,157 tests (20 skipped) and reported four assertions failing:
one reset-completeness failure for `commandem.defaultChatModel.codex`, and three
header assertions still assuming a hard-coded Claude name after the earlier
provider-neutral transcript change. Added the Codex default to the resettable
preferences and made the header tests explicitly exercise Codex sender/grouping.
The reset regression and installed-CLI lifecycle tests pass after the correction.
The full snapshot test passed in that initial run. A final full-suite rerun and
release refresh are underway; the failed run is not counted as a green suite.

Final verification: full Swift suite passes (1,157 tests, 20 skipped, zero
failures), including SnapshotTests and the corrected reset and Codex header
checks. Full Go suite passes; full agents race suite and the final focused race
regressions pass. The installed universal CLI was used for the desktop lifecycle
rerun. The final Go follow-up ensures scanner failures name the output-reading
cause rather than merely reporting the signal used to stop the producer.

Delivery: normal `make build install` installs the universal CLI. Normal
`menubar/build.sh release install` built and installed the signed app; installed
and packaged app executables matched and strict/deep signature verification
passed. A final release refresh includes the subsequently verified Settings
reset correction. The installer preserves a running app; neither an installed
reboot nor a live-account turn is claimed. Input/actions/cancellation is phase
400 (done); the bidirectional Codex approval bridge is phase 401 (next).

Release refresh completed: the final installed app executable matches the
packaged executable and passes deep/strict signature verification. The installed
universal CLI's native slice is byte-identical to the tested local build.
Changes remain uncommitted; nothing was pushed.

## Provider-specific history picker (2026-09-12)

Trigger: the owner saw Claude sessions in the resume list while using Codex.
Evidence: the picker always called `sessions --json`, which listed Claude, and
both desktop caches were keyed only by project. Explicit picks serialized bare
IDs, which the Codex resume resolver intentionally rejected as Claude-owned.
A read-only probe of this project found 733 Claude sessions versus four Codex
conversations; the new Codex listing took approximately 0.23 seconds locally.

Changes: `sessions --agent codex` now lists project-matching Codex rollouts and
supports selected transcript preview. The listing supports modern response-item
and legacy event records without duplicate message counts, excludes internal
subagent rollouts, bounds each matching file read at 8 MiB, sorts by rollout file
modification time, and marks partial counts. Claude remains the CLI default;
empty JSON listings stay machine-readable. This is ordinary history, not graph
filtering or a remote ChatGPT web-history API.

Both desktop history caches now include provider and executable path. The chat
picker reloads when the selected provider changes and filters outgoing-provider
rows immediately; cancelled loads cannot overwrite the current list. History
preview and Refresh use the selected provider too. Codex selections serialize a
provider-qualified ID, while legacy bare IDs stay Claude-owned. Explicit selection
wins over the app's saved Auto thread and is preserved across preference reload.
The History-tab action carries its provider into chat. Session-graph selection
remains a separate follow-up; no cross-provider graph-resume parity is claimed.

Verification: mixed-provider Go subprocess fixtures prove isolated listings,
Codex preview, and rejection of another project's transcript. Reader tests cover
modern/legacy records, duplicate avoidance, ordering and empty results. Full Go
suite and Codex-reader race tests pass. Sixty focused Swift tests pass, including
real desktop/Go transport: populate both providers, load Claude then Codex then
cached Claude, preview Codex, persist its explicit selection with a different Auto
thread, then verify exactly-once delivery on the selected Codex thread. No live
model request is needed for this contract. CLI help golden updated for the new
provider flag. Intermediate Swift compilation failures (editing during a build,
and an overly broad Refresh replacement) were corrected before the passing run.
Release app and universal CLI delivery are in progress.

Delivery complete: installed the universal CLI and release app. The selected
history integration passes against the installed CLI. The installed app matches
the packaged executable and passes deep/strict signature verification. Phase 402
is done; no running app was deliberately restarted and no live-account response
is claimed. Changes remain uncommitted and unpushed.

### Directive propagation and health parity (2026-09-12)

Trigger: AGENTS.md lacked directives and project guidance available to Claude.
Mechanism: ordinary brief runs updated only CLAUDE.md; health audited that file
alone. Existing AGENTS.md and GEMINI.md now participate in both sync and health
repair. Missing mirrors remain opt-in with --mirrors. A positional exact project
name scopes brief without touching unrelated projects; malformed markers fail.
AGENTS.md points to CLAUDE.md as the shared project guide. Managed blocks were
regenerated through brief and verified equal across all three files.

Regression coverage checks existing/missing target selection, stale mirrors,
malformed markers, preserved prose, dry-run, project isolation, and unknown
project rejection. Universal CLI installed; installed brief reports zero drift.
No desktop code changed in this phase. Interactive Codex approvals remain open.

New finding: composing historical lessons selected an older positioning decision.
Recorded a separate next phase for supersession; historical memory is evidence,
not authority to override current instructions or approve publication.

Final verification: full `go test ./...` passed, including the end-to-end suite;
`go test -race ./internal/brief ./internal/health` passed. Installed health reports
`claudemd_brief: pass (brief current)`. Roadmap phase 403 completed in this session.

### Gemini CLI parity (2026-09-12)

Trigger: owner requested the same discovery, conversation, and history repairs
for Gemini. Installed Gemini CLI is 0.58.0. Its bundled SessionSelector resolves
full UUIDs before numeric indexes, and its transcript loader folds individual
message records, replacements, $rewindTo, $set snapshots, and older JSON files.
Official references: https://geminicli.com/docs/cli/session-management/ and
https://geminicli.com/docs/get-started/authentication/ (cached authentication is
supported in headless mode).

The old adapter forced --resume latest, rejected every keyless chat before the
CLI could validate cached login, and used bare PATH lookup. Desktop excluded
Gemini from history, persisted resume picks and Auto ownership; model selection
was disabled. Repaired these paths. Discovery now supports GUI PATH fallbacks,
Node sibling discovery and COMMANDEM_GEMINI_BIN with invalid overrides failing
closed. Gemini retains its existing permission-mode sandbox floor.

Sessions --agent gemini provides project-scoped listing and bounded preview;
chat replays saved history before ready and requests the exact selected thread.
The reader handles current and legacy transcript records and preserves rewinds.
GEMINI_CLI_HOME follows the installed core storage implementation: an alternate
home containing .gemini. Existing provider-qualified desktop caches now include
Gemini; custom model entry and the composer model menu are enabled. GEMINI.md
links the canonical project guide, matching AGENTS.md.

Gemini result.status=error now becomes an error, including nested error.message;
nonfatal warning events become notices. Subprocess failure preserves the vendor
error rather than dropping it for a bare exit status. Automatic background LLM
routing remains API-key-gated; explicit Gemini CLI requests can use cached login.

Update 2026-09-14: installed Gemini CLI 0.59 exposes stable ACP. Watched chats
now use its bidirectional permission requests, exact session load, streamed
messages/thoughts/tools, and per-turn usage; Commandem grants are shared with
Claude and Codex. A direct `gemini --acp -s` probe remained silent for 60
seconds because the vendor sandbox wrapper reads stdin to EOF before re-exec.
Commandem instead wraps ACP directly in a write-confined, Google-API-egress-only
seatbelt and live-verified an approved file write. API-key selection uses an
ephemeral system-settings override, so a user's `oauth-personal` setting is not
modified. ACP reports turn token/context usage but no account-limit/reset
telemetry; no dynamic Gemini account-quota claim is made.

Update 2026-09-14 (local tools): the local chat adapter now has a watched,
Commandem-owned tool loop. OpenAI-compatible servers receive four bounded
schemas but no ambient executor. Project read/search/edit paths are resolved
through the shared symlink-safe canonicalizer; edits require one exact match;
shell commands always cross the gate unless a user-authored grant/policy or
explicit full-auto posture covers them. Explicit denies and the hard floor
preempt ordinary approvals. A live qwen3:8b smoke performed a confined read,
then a separate real tool turn raised an Edit confirmation, accepted it once,
and wrote the exact expected content. Unwatched and plan turns advertise no
tools; unattended agent work remains Claude-only.

Read-only local listing found 10 Gemini sessions for this project. Tests use
fixture vendor processes, not authenticated model calls. First desktop integration
failed because its TOML fixture used JSON-escaped path separators; corrected the
fixture, then the 10 selected Swift tests passed. Full Go initially caught an old
end-to-end assertion requiring keyless Gemini rejection; it now asserts ready
without a model invocation. Final suite and delivery results follow.

Final verification: full Go suite passed; Gemini executable discovery, reader,
and full turn-adapter race tests passed. The final reader follow-up excludes
kind=subagent like Gemini's own browser and uses lastUpdated when valid; its
race suite passed again. Full Swift suite passed: 1,160 tests, 20 skipped,
zero failures, including snapshots. Gemini desktop/Go integration asserts
provider-owned listing and picks, historical replay, delta-only reply retention,
exact session reuse across model changes, Stop recovery, and once-only prompts.
Installed universal CLI lists 10 project-scoped Gemini sessions. Release app
packaging and installed-CLI lifecycle verification are in progress.

Delivery complete: installed universal CLI and release app. The installed app
matches the packaged executable and passes deep/strict codesign verification.
The Gemini lifecycle integration passed again against the installed CLI. Phase
405 is done. No deliberate running-app restart, authenticated model response,
interactive approval bridge, commit, or push is claimed.

### Codex approval transport and memory supersession (2026-09-12)

Memory trigger: an old positioning decision reappeared in the managed brief.
Evidence: memory.jsonl contained the older decision, while HEAD:CLAUDE.md held
its dated 2026-09-11 correction. The newer instruction had never replaced the
old memory record. Added append-only Supersedes links and `remember --supersedes`;
links must target existing same-project records. Active retrieval filters replaced
IDs and exact-text historical reimports before ranking, including semantic search,
recent/project lessons, memory graph, and MCP context. Raw audit/export retains
all records. Explicit later replacements can intentionally restore older wording.
Brief lessons now carry recording dates/IDs and identify themselves as historical
notes, not standing directives. This is explicit supersession, not an automatic
semantic contradiction detector.

Recorded the correction already present in committed CLAUDE.md, superseding the
old entry. This records preparation for a future open-source release; it preserves
the requirement to keep the repository private until explicit approval. No
publication was authorized or performed. All three provider briefs were rebuilt
through brief and verified equal and current. Installed recall returns the new
entry and omits the old entry; the old ID remains in the replacement's supersedes
metadata, as expected for auditability. An initial raw-string check confused that
reference with a returned stale entry; the structured-ID check passes.

Approval trigger: exec --json has no channel to answer Codex approval requests.
The installed 0.154.0 app-server schema and official protocol establish the
request/response transport: https://learn.chatgpt.com/docs/app-server . A local
isolated initialize/thread-start probe accepted the approval/sandbox parameters;
no model turn was started by that probe.

Watched Codex default/acceptEdits and guarded chats now use one app-server process
per turn, retaining the exact Codex thread across turns. Initialize, thread start
or resume, and turn start set user review and the native workspace sandbox with
network restricted. One-time command/file requests reach the existing confirm
cards; opaque per-request UI IDs prevent stale responses approving a later turn.
File cards use concrete started/updated patch previews; missing previews, lasting
root grants, unsupported request kinds, and unsupported standing-grant scopes
are denied. Multiple pending requests queue rather than overwrite one another.
Resolved requests dismiss their cards. Timeout denies; Stop/disconnect cancel the
process group and preserve the conversation ID. Full auto and unattended keep
noninteractive exec and its existing mode cap. These are native Codex approval
rules, not a claim of Claude denylist or cross-project approval-inbox parity.

Validation: full Go suite; memory/brief and full adapter race tests; final targeted
approval race tests including timeout and patch updates. Full Swift: 1,161 tests,
20 skipped, zero failures, including snapshots. Desktop/Go integration proves
Allow, Deny, request identity across turns, and Stop clearing the card while
retaining the thread; it passes again against the installed universal CLI.
No authenticated model-generated approval was exercised. Release app delivery
and signature verification remain in progress.

Delivery complete: installed release app matches the packaged executable and
passes deep/strict codesign verification. Universal CLI installed and tested.
Roadmap phases 401 and 404 are done. Installation preserved the running app;
loading the new desktop approval wiring requires its normal relaunch. No commit
or push was made.

## Codex quota display (2026-09-13)

Trigger: the composer showed `0 in · 0 out` where account allowance was expected.
Evidence: non-Claude composers rendered initialized token counters; the Codex
adapter had no account quota reader, despite the installed app-server exposing
`account/rateLimits/read`. A read-only live request returned both a 300-minute
and a 10080-minute window with percentages and reset timestamps.

Change: `usage --agent codex --json` opens a bounded, read-only app-server
connection and requests a full quota snapshot. It never starts a thread or
model turn. The Codex composer polls while visible, waiting 30 seconds between
reads; an account cache coalesces reads across tabs. This also updates idle and
noninteractive chat modes. It does not depend on turn-only push notifications.
The main display uses the Codex bucket and server-provided window durations;
the tooltip includes all returned buckets, resets, freshness and token in/out.
Failures show quota unavailable, and expired snapshots show refreshing instead
of suggesting a reset to zero. No automatic login or credits action is taken.

Token accounting now carries explicit availability for Codex exec and app-server
results. App-server token notifications also update the desktop during a turn.
An absent usage report differs from a legitimate zero-token result. Hover keeps
the latest reported token counts without treating them as subscription quota.

Validation so far: full Go suite, focused adapter race tests, five Swift quota
and approval integration checks (including off-screen indicator rendering and
real Go-to-Swift token transport) passed. The live quota read spends no model
turn. A Swift optional-path compile error was corrected before those passes.
Final desktop suite and release delivery are recorded in roadmap phase 406.

Final verification: all 1,165 Swift tests completed with 20 skips and zero
failures, including snapshots. The installed universal CLI passed the desktop
approval/token transport fixture and a live read-only quota fetch. No live
model turn was used to test usage; token delivery is fixture-verified.

Delivery complete: release app installed, matches the packaged executable, and
passes deep/strict codesign verification. Phase 406 is done. Installation did
not restart the running app; a normal relaunch loads the new composer. No commit
or push was made.
