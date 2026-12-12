package agentcapabilities

import "github.com/CommandemAI/commandem/internal/providerparity"

// Frozen vendor-version capability matrix (Mission 753, task t-79422491).
//
// This file is the FIRST populated use of the pure Declaration/Scope/Claim
// contract shipped by the prior bounded unit (t-a4876a19,
// the 753 capability contract design note (internal)): real engine/transport scopes with
// real, evidence-qualified claims, frozen as of the CLI versions installed on
// 2026-10-12. It does not launch an agent, resolve an executable, read
// credentials, or change any shipped routing/policy -- it is data, read by
// MatrixTest (matrix_test.go) to catch drift between this declaration and the
// routing predicates/adapters it describes, and by any future consumer via
// the existing Resolve/Require API. No runtime or catalog promotion is in
// scope here (that is task t-7575f3e8, explicitly deferred -- see
// the agent capability matrix note (internal)).
//
// Scope is EXACT (Scope.Validate rejects "latest"/"unknown"/...), so this
// matrix pins the installed CLI versions at freeze time rather than a vendor
// claim or a range. A CLI upgrade invalidates the frozen Scope -- that is by
// design (Resolve refuses a scope mismatch); re-verify and re-freeze rather
// than editing the version in place, so a stale re-use cannot be mistaken for
// a fresh verification.
//
// Evidence for every Supported/Degraded claim below is FIXTURE basis: the
// digest of a hermetic `go test` run (no network, no provider spend) that
// exercises the exact adapter code path the claim describes, captured in this
// freeze session and retained at
// /private/tmp/commandem-753-matrix-evidence.uETkxR/*.log (content-free: test
// names and PASS/FAIL lines only, no transcript text). Unavailable claims cite
// either that same kind of fixture (when an existing test asserts the
// negative outcome by name) or Documentation basis (a direct source citation,
// never a vendor doc) when no test names the absence explicitly -- Resolve's
// qualification gate does not require evidence for a negative claim, but a
// bare refusal is stated with its reason either way.
//
// Capabilities OUT OF SCOPE for this freeze (deliberately omitted from every
// Claims slice, not graded Unknown): Launch, Images, Trace, Replay,
// ExternalArchiveView. The task names streaming/approval/cancel/steer/
// history/resume/Profiles/privacy/usage; this freezes exactly those, mapped
// onto the existing 16-capability vocabulary as Streaming, Approvals,
// Cancellation, ActiveSteering, HistoryList+HistoryView, NativeResume,
// NamedProfiles, Incognito+StrictPrivacy, UsageReport. Images/Trace/Replay
// already have separate, reused grades in providerparity.Baseline() for
// claude/codex/gemini/local; duplicating them here under a second schema
// would be exactly the "reopening or relabeling" the design doc (CLAUDE.md's
// agent-portability note) says not to do.
//
// CORRECTION (2026-10-13, Mission 663 / Mission 753 reconciliation): the
// claude ActiveSteering claim below was originally Unavailable, grounded
// only in the 2026-07-05 TestProbeMidTurnStdin probe. A later real-account
// sample (Mission 663, task t-ccb193e2) showed claude incorporating a
// mid-turn correction into the SAME turn when it arrives BEFORE the model
// has started streaming that turn's final text (verified for the case of a
// tool call still pending). The claim is now Degraded and states both
// conditions explicitly; the original probe's finding (queued once
// streaming has started) still holds and is cited alongside the new
// sample as the negative half of the same condition. No other claim in
// this freeze changed, and this is a correction of a wrong claim under the
// SAME frozen Scope (claude 2.1.281 did not change) -- not a re-freeze.
//
// local and api:<name> providers are NOT frozen here. Scope.Validate requires
// an exact, pinned vendor_version, and both are server/model-configurable at
// runtime with no fixed vendor release to pin -- forcing a placeholder value
// through would be exactly the "version-placeholder" case the contract
// refuses by design (see the agent capability matrix note (internal)'s Limitations
// section). antigravity's CLI is `agy`, not `antigravity`; the engine name
// stays "antigravity" (LookupTurnAgent's routing id) while vendor_version is
// read from the installed `agy --version`.

const (
	// adapterRevision pins the commandem build this freeze was taken against
	// (`commandem version`). None of claude/codex/gemini/antigravity/goose
	// publish an adapter revision of their own; commandem's own CLI version is
	// the exact, reviewable stand-in, consistent across every scope in this
	// freeze.
	adapterRevision     = "v1.1.0-3702-g7fce23fa1"
	platformDarwinARM64 = "darwin-arm64"

	// Evidence digests: sha256 of a hermetic, zero-cost `go test -v` run
	// captured during this freeze (2026-10-12). Each covers the named tests
	// quoted in the Evidence.Reference string of every claim that cites it;
	// reusing one digest across several claims is honest where those claims
	// are substantiated by the SAME test run, not a separate one per claim.
	digestClaude           = "c343a287c253b1555cf76a3d10de8e9a8287ae321ce971731f65282d5f60ac92"
	digestCodex            = "dd13d2fc01d2eb4eae852ea5d2a8edefa6130377432684d48c7f0840d3dde0b6"
	digestGemini           = "c65ae88931e48a9e2a564ea62d6e9368fbcbd1a396d5e59744096949d578d0e4"
	digestAntigravityGoose = "eb0185cc27228b16df3d7cc19af90ae02e0dc40bfbe2fde1b24f2c419fb377e9"
	digestAccount          = "c6268c3ce34eb90fd7dc4c98aa40824b07351c029d8978c02fe712f9f8e016e7"
	digestIncognito        = "c3f1ffdba6fa4f67fdb63fa75df97fbcdf95d720b6fa7b9b05b25c40029ed7a8"
	digestPrivacygate      = "0964fe6f0b3466e214b6fd661c8b1056f2f402cbc2ac4d866e2052d60eeef25a"
	digestProviderparity   = "4c466e8cacde48053e96669a1158652afb26d2c9f6ea5df741a3f4641156d700"

	// digestClaudeSteerLive663 is NOT a go-test digest like the others above --
	// it is the sha256 of a real-account LIVE evidence artifact: the two raw
	// ChatEvent JSONL session transcripts from Mission 663 task t-ccb193e2's
	// 2026-10-12/13 sample (arm2c_trial1.jsonl then arm2c_trial2.jsonl,
	// concatenated in that order), retained local-only at
	// /tmp/m663_run/arm2c_trial{1,2}.jsonl per that Mission's own retention
	// note (not committed; content is two trivial BASELINE/OVERRIDE exchanges,
	// no secrets). This is the first Live-basis claim in this freeze; the
	// contract has supported Live evidence since t-a4876a19 (see
	// contract.go's EvidenceBasis), this freeze simply had none until now.
	digestClaudeSteerLive663 = "cd7fa082e347773fe9a21d351131ec979528f4ae9884ef75d196d5f680834985"
)

func matrixScope(engine, vendorVersion, transport, protocolVersion string) Scope {
	return Scope{
		Engine: engine, VendorVersion: vendorVersion, Transport: transport,
		ProtocolVersion: protocolVersion, AdapterRevision: adapterRevision,
		Profile: "default", Platform: platformDarwinARM64,
	}
}

func fixtureEvidence(reference, digest string) Evidence {
	return Evidence{Basis: Fixture, Reference: reference, ArtifactSHA256: digest, Delivered: true}
}

func docEvidence(reference string) Evidence {
	return Evidence{Basis: Documentation, Reference: reference, Delivered: false}
}

// liveEvidence backs a claim with a real-account run rather than a hermetic
// go test (EvidenceBasis Live, already part of the contract since
// t-a4876a19; see contract.go). Delivered is always true here -- a Live
// citation that did not actually exercise the capability has no reason to
// exist in this matrix.
func liveEvidence(reference, digest string) Evidence {
	return Evidence{Basis: Live, Reference: reference, ArtifactSHA256: digest, Delivered: true}
}

func mc(capability Capability, level providerparity.Level, detail string, evidence Evidence) Claim {
	return Claim{Capability: capability, Level: level, Detail: detail, Evidence: evidence}
}

// FrozenMatrix returns the Mission 753 vendor-version capability matrix:
// one Declaration per (engine, transport) scope reached by
// internal/agents' TurnAgent routing (plus claude's separate persistent
// stream-json proxy in chat.go). Callers get a defensive copy; mutating the
// result never changes a future call's data (mirrors Declaration's own
// determinism contract).
func FrozenMatrix() []Declaration {
	decls := []Declaration{
		claudeDeclaration(),
		codexExecDeclaration(),
		codexAppServerDeclaration(),
		geminiHeadlessDeclaration(),
		geminiACPDeclaration(),
		antigravityDeclaration(),
		gooseDeclaration(),
	}
	out := make([]Declaration, len(decls))
	for i, d := range decls {
		claims := make([]Claim, len(d.Claims))
		copy(claims, d.Claims)
		d.Claims = claims
		out[i] = d
	}
	return out
}

// claudeDeclaration: claude's persistent stream-json proxy (internal/agents/chat.go).
// Installed CLI: claude --version -> 2.1.281, 2026-10-12.
func claudeDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("claude", "2.1.281", "stream-json-stdin", "2.1.281"),
		Claims: []Claim{
			mc(Streaming, providerparity.Supported,
				"Persistent stream-json proxy forwards per-token text/thinking deltas, tool_use/tool_result and result events.",
				fixtureEvidence("internal/agents/chat_test.go:TestMapClaudeEvent (go test ./internal/agents -run ^TestMapClaudeEvent$)", digestClaude)),
			mc(Approvals, providerparity.Supported,
				"The PreToolUse hook gate (chat --approve, default interactive mode) presents each tool call for Allow/Deny before it runs.",
				fixtureEvidence("internal/agents/chatperm_test.go:TestPermGateAllowAndDeny", digestClaude)),
			mc(Cancellation, providerparity.Supported,
				"An out-of-band {\"interrupt\":true} control line cancels the active turn (internal/agents/chat.go classifyInput).",
				fixtureEvidence("internal/agents/chat_test.go:TestClassifyInputInterrupt", digestClaude)),
			mc(ActiveSteering, providerparity.Degraded,
				"CORRECTED 2026-10-13 (was Unavailable). classifyInput (chat.go) writes every follow-up to claude's stdin immediately and unconditionally -- steer-vs-queue is decided entirely by claude's own turn state when it reads the line, not by any proxy-side branch. Verified both ways on a real account: a follow-up arriving AFTER the model has begun streaming the active turn's final text auto-queues as a separate NEXT turn (two result events, the correction answered only in the second). A follow-up arriving BEFORE that streaming starts -- verified while a tool call issued by the same turn is still pending -- lands in that SAME single turn (exactly one result event, whose final text is the correction). See Evidence.Reference for the exact tests/session and what each proves.",
				liveEvidence("internal/agents/chat_sidecar_test.go:TestClassifyInputAcceptedMidTurn (proves only the proxy's write-through + accepted_mid_turn event, not model-side uptake); internal/agents/probe_midturn_test.go:TestProbeMidTurnStdin (COMMANDEM_PROBE_MIDTURN=1, gated/not run in plain `go test`, claude 2.1.165, 2026-07-05 -- verifies the AFTER-streaming-started negative: 2 result events, queued); Mission 663 task t-ccb193e2 real-account sample, claude 2.1.281, 2026-10-12/13, trials arm2c_trial1+arm2c_trial2 -- verifies the BEFORE-streaming-started positive: 1 result event each, final text is the correction, no second result within a 120s post-result window; raw JSONL at /tmp/m663_run/arm2c_trial{1,2}.jsonl (local-only per that Mission's retention note; digest covers both files concatenated in that order)",
					digestClaudeSteerLive663)),
			mc(HistoryList, providerparity.Supported,
				"Reused from providerparity.Baseline(): claude sessions can be listed without relabeling.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (claude/HistoryList claim, evidence cmd/commandem/sessions_accounts_test.go)", digestProviderparity)),
			mc(HistoryView, providerparity.Supported,
				"Reused from providerparity.Baseline(): a selected claude session can be read without relabeling it.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (claude/HistoryView claim)", digestProviderparity)),
			mc(NativeResume, providerparity.Supported,
				"Reused from providerparity.Baseline(): chat accepts claude's native session id for --resume.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (claude/HistoryResume claim, evidence cmd/commandem/web_chat_test.go)", digestProviderparity)),
			mc(NamedProfiles, providerparity.Supported,
				"commandem account --agent claude add <name> isolates CLAUDE_CONFIG_DIR per Profile.",
				fixtureEvidence("internal/agentaccount/accounts_test.go:TestProfilesAreProviderScopedAndEnvironmentIsolated", digestAccount)),
			mc(Incognito, providerparity.Supported,
				"claude --no-session-persistence plus commandem-owned artifact isolation gives a verified End+Purge no-history path.",
				fixtureEvidence("internal/incognito/incognito_test.go:TestProviderSupportIsConservative; internal/agents/chat_test.go:TestIncognitoChatDisablesProviderPersistenceAndPurgesArtifacts", digestClaude)),
			mc(StrictPrivacy, providerparity.Supported,
				"Strict Privacy mode resolves claude's named-Profile DataUse attestation and fails closed when it is not a verified local/no-training posture; the admission PATH is wired (a specific account's actual attestation is a per-account fact, not graded here).",
				fixtureEvidence("internal/privacygate/gate_test.go:TestStrictPrivacyRequiresNoTrainingOrLocalPosture", digestPrivacygate)),
			mc(UsageReport, providerparity.Supported,
				"Reused from providerparity.Baseline(): default-account subscription windows and receipt usage are reported (named-Profile usage is Degraded there, not duplicated by this default-Profile scope).",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (claude/Usage default claim, evidence cmd/commandem/usage_test.go)", digestProviderparity)),
		},
	}
}

// codexExecDeclaration: the unwatched, resume-per-turn `codex exec --json` /
// `exec resume --json` transport (internal/agents/agentproxy.go codexAgent).
// This is the transport used by plan/full-auto/unattended/default chat calls
// without --approve. Installed CLI: codex --version -> codex-cli 0.160.0,
// 2026-10-12.
func codexExecDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("codex", "0.160.0", "exec-json", "0.160.0"),
		Claims: []Claim{
			mc(Streaming, providerparity.Degraded,
				"item.completed emits a whole agent_message/reasoning/tool item per step; exec --json has no token-level delta event, unlike the watched app-server transport.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestCodexMapEvent", digestCodex)),
			mc(Approvals, providerparity.Unavailable,
				"ChatViaAgent's interactive flag requires CodexApprovalEnabled(opts), which this unwatched transport never satisfies; exec runs inside its own kernel sandbox (workspace-write/read-only/danger-full-access) with no interactive approval bridge back to commandem.",
				docEvidence("internal/agents/agentproxy.go: interactive := (agent.Name()==\"codex\" && CodexApprovalEnabled(opts)) || ...")),
			mc(Cancellation, providerparity.Supported,
				"The shared ChatViaAgent loop's {\"interrupt\":true} control cancels the active exec child via context cancellation, the same generic mechanism every TurnAgent rides.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestChatViaAgentLoop", digestClaude)),
			mc(ActiveSteering, providerparity.Unavailable,
				"agentproxy.go's steering flag is `agent.Name()==\"codex\" && !opts.Unattended && CodexApprovalEnabled(opts)`; CodexApprovalEnabled is false for this transport, so a busy-time follow-up is only ever queued as the next turn (control A in docs/design-codex-steering-investigation.md's 2026-10-12 addendum).",
				docEvidence("internal/agents/agentproxy.go: steering := agent.Name() == \"codex\" && !opts.Unattended && CodexApprovalEnabled(opts)")),
			mc(HistoryList, providerparity.Supported,
				"Reused from providerparity.Baseline(): codex sessions can be listed. Transport-independent -- reads codex's own on-disk session store, not the live exec/app-server channel.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (codex/HistoryList claim)", digestProviderparity)),
			mc(HistoryView, providerparity.Supported,
				"Reused from providerparity.Baseline(): a selected codex session can be read. Transport-independent (see HistoryList).",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (codex/HistoryView claim)", digestProviderparity)),
			mc(NativeResume, providerparity.Supported,
				"codexAgent.Command appends `exec resume --json <resumeID>` when resuming; the chat proxy resumes in place across turns and across a fresh invocation via the generic last-chat-session store.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestCodexResumeCarriesCurrentSandbox; TestCodexModelOverrideOnFirstAndResumedTurns", digestCodex)),
			mc(NamedProfiles, providerparity.Supported,
				"commandem account --agent codex add <name> isolates CODEX_HOME per Profile. Transport-independent (CODEX_HOME applies to whichever transport the CLI invocation uses).",
				fixtureEvidence("internal/agentaccount/accounts_test.go:TestProfilesAreProviderScopedAndEnvironmentIsolated", digestAccount)),
			mc(Incognito, providerparity.Unavailable,
				"codex --ephemeral is single-turn; the resume-per-turn adapter's thread cannot be resumed without a persisted session, so no verified multi-turn no-history mode exists. Keyed by agent name only (incognito.ProviderSupport), so both codex transports share this grade.",
				fixtureEvidence("internal/incognito/incognito_test.go:TestProviderSupportIsConservative", digestIncognito)),
			mc(StrictPrivacy, providerparity.Supported,
				"Codex participates in the named-Profile DataUse attestation path (agentaccount.Supports(\"codex\")==true), so Strict mode can resolve and admit or refuse based on the account's actual attestation. Transport-independent.",
				fixtureEvidence("internal/privacygate/gate_test.go:TestStrictPrivacyRequiresNoTrainingOrLocalPosture", digestPrivacygate)),
			mc(UsageReport, providerparity.Degraded,
				"turn.completed carries input/output token counts when usage is known; receipts attribute tokens but codex reports no plan-quota percentage (reused from providerparity.Baseline()).",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (codex/Usage claim); internal/agents/agentproxy_test.go:TestCodexMapEvent", digestProviderparity)),
		},
	}
}

// codexAppServerDeclaration: the watched, gated `codex app-server --listen
// stdio://` transport with an open RPC stdin (internal/agents/codexapproval.go
// runCodexApprovalTurn, reached via chat --approve). Protocol version "v2" is
// the schema file codex_app_server_protocol.v2.schemas.json observed against
// this exact installed CLI (the codex steering investigation design note (internal)'s
// 2026-10-06 addendum); codex app-server does not itself return a numbered
// protocolVersion the way gemini's ACP initialize does.
func codexAppServerDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("codex", "0.160.0", "app-server-stdio", "v2"),
		Claims: []Claim{
			mc(Streaming, providerparity.Supported,
				"The RPC event loop emits a ChatEvent delta for each agent-message delta notification, true token-level streaming (unlike the unwatched exec transport).",
				fixtureEvidence("internal/agents/codexapproval_test.go:TestCodexAppServerFixture", digestCodex)),
			mc(Approvals, providerparity.Supported,
				"CodexApprovalEnabled gates this transport; each tool/file-change approval is presented as a commandem approval card and the decision is replayed over the open RPC stdin.",
				fixtureEvidence("internal/agents/codexapproval_test.go:TestCodexApprovalModeBoundary", digestCodex)),
			mc(Cancellation, providerparity.Supported,
				"ctx.Done() is observed inside the RPC wait loop; Stop/disconnect cancels the pending RPC and the active turn.",
				fixtureEvidence("internal/agents/codexapproval_test.go:TestCodexApprovalCancelAndDisconnect", digestCodex)),
			mc(ActiveSteering, providerparity.Supported,
				"turn/steer (shipped 2026-10-10, commit 945da091) delivers an identified correction into the ACTIVE turn via the open RPC stdin, with exactly-once fallback to the queue on rejection/disconnect/stale turn id. This is the only scope with an EXPLICIT, wire-level, turn-id-correlated same-turn correction primitive; claude's persistent proxy also reaches same-turn uptake, but via an unrelated, timing-dependent write-through condition (see claudeDeclaration, corrected 2026-10-13) -- every other scope queues unconditionally. CORRECTED 2026-10-13: reaching this watched transport under bypassPermissions mode specifically requires Guarded/GuardedWeb OR Full autonomy (CodexApprovalEnabled); Full was wrongly excluded until this fix (owner report: full-auto had no steer). Standard stays on the unwatched exec transport (codexExecDeclaration) on purpose, to avoid a wave of new approval prompts under bypassPermissions.",
				fixtureEvidence("internal/agents/codexsteering_test.go:TestCodexSteeringAcceptedInActiveTurn; TestCodexSteeringCapabilityBoundary; TestCodexSteeringEligibility; TestCodexSteeringProviderFixture; internal/agents/codexapproval_test.go:TestCodexApprovalModeBoundary; TestCodexGuardedAllowsFullAutoApprovesWithoutPrompting", digestCodex)),
			mc(HistoryList, providerparity.Supported,
				"Reused from providerparity.Baseline(); transport-independent (see codexExecDeclaration).",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (codex/HistoryList claim)", digestProviderparity)),
			mc(HistoryView, providerparity.Supported,
				"Reused from providerparity.Baseline(); transport-independent.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (codex/HistoryView claim)", digestProviderparity)),
			mc(NativeResume, providerparity.Supported,
				"The RPC owner resumes the exact thread id (sid) captured at session start; turn/steer's own required expectedTurnId/threadId fields depend on this same resumed identity.",
				fixtureEvidence("internal/agents/codexapproval_test.go:TestCodexAppServerFixture", digestCodex)),
			mc(NamedProfiles, providerparity.Supported,
				"Transport-independent; see codexExecDeclaration.",
				fixtureEvidence("internal/agentaccount/accounts_test.go:TestProfilesAreProviderScopedAndEnvironmentIsolated", digestAccount)),
			mc(Incognito, providerparity.Unavailable,
				"incognito.ProviderSupport is keyed by agent name only, not transport; the watched transport shares codex's Unavailable grade.",
				fixtureEvidence("internal/incognito/incognito_test.go:TestProviderSupportIsConservative", digestIncognito)),
			mc(StrictPrivacy, providerparity.Supported,
				"Transport-independent; see codexExecDeclaration.",
				fixtureEvidence("internal/privacygate/gate_test.go:TestStrictPrivacyRequiresNoTrainingOrLocalPosture", digestPrivacygate)),
			mc(UsageReport, providerparity.Degraded,
				"Same token-count-only reporting as the unwatched transport; the RPC transport does not add a plan-quota percentage.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (codex/Usage claim)", digestProviderparity)),
		},
	}
}

// geminiHeadlessDeclaration: the unwatched `gemini -p -o stream-json`
// transport (internal/agents/agentproxy.go geminiAgent). Installed CLI:
// gemini --version -> 0.59.0, 2026-10-12.
func geminiHeadlessDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("gemini", "0.59.0", "headless-stream-json", "0.59.0"),
		Claims: []Claim{
			mc(Streaming, providerparity.Supported,
				"message events carrying delta:true map to ChatEvent delta; the adapter's own fixture asserts an entire turn arrives as deltas on 0.58-class output.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestGeminiTurnIsAllDeltas; TestGeminiLiveContract058", digestGemini)),
			mc(Approvals, providerparity.Unavailable,
				"GeminiApprovalEnabled is never true for this transport, so ChatViaAgent's interactive flag stays false; the gemini sandbox (-s, best-effort Seatbelt/Docker) auto-approves within its own confinement with no approval card back to commandem.",
				docEvidence("internal/agents/agentproxy.go: interactive := ... || (agent.Name()==\"gemini\" && GeminiApprovalEnabled(opts)) || ...")),
			mc(Cancellation, providerparity.Supported,
				"Shared generic ChatViaAgent interrupt mechanism (see codexExecDeclaration).",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestChatViaAgentLoop", digestClaude)),
			mc(ActiveSteering, providerparity.Unavailable,
				"agentproxy.go's steering flag is codex-only (`agent.Name()==\"codex\" && ...`); gemini is excluded on BOTH its transports, including the watched ACP one, by explicit code construction, not an oversight -- Mission 753's own design doc keeps Gemini ACP policy separate from the extracted shared steering mechanics.",
				docEvidence("internal/agents/agentproxy.go: steering := agent.Name() == \"codex\" && !opts.Unattended && CodexApprovalEnabled(opts)")),
			mc(HistoryList, providerparity.Supported,
				"Reused from providerparity.Baseline(); transport-independent.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (gemini/HistoryList claim)", digestProviderparity)),
			mc(HistoryView, providerparity.Supported,
				"Reused from providerparity.Baseline(); transport-independent.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (gemini/HistoryView claim)", digestProviderparity)),
			mc(NativeResume, providerparity.Supported,
				"Reused from providerparity.Baseline(): chat accepts gemini's native session id for resume; geminiAgent.Command carries resumeID through to the CLI's own resume flag.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (gemini/HistoryResume claim); internal/agents/agentproxy_test.go:TestGeminiCommandShape", digestProviderparity)),
			mc(NamedProfiles, providerparity.Supported,
				"commandem account --agent gemini login <name> isolates GEMINI_CLI_HOME per Profile.",
				fixtureEvidence("internal/agentaccount/accounts_test.go:TestProfilesAreProviderScopedAndEnvironmentIsolated", digestAccount)),
			mc(Incognito, providerparity.Unavailable,
				"The installed Gemini adapter exposes no verified no-history multi-turn mode.",
				fixtureEvidence("internal/incognito/incognito_test.go:TestProviderSupportIsConservative", digestIncognito)),
			mc(StrictPrivacy, providerparity.Supported,
				"Gemini participates in the named-Profile DataUse attestation path; transport-independent.",
				fixtureEvidence("internal/privacygate/gate_test.go:TestStrictPrivacyRequiresNoTrainingOrLocalPosture", digestPrivacygate)),
			mc(UsageReport, providerparity.Degraded,
				"result carries input/output token Stats; activity and quota exhaustion are observable, not a complete plan-usage meter (reused from providerparity.Baseline()).",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (gemini/Usage claim); internal/agents/agentproxy_test.go:TestGeminiMapEvent", digestProviderparity)),
		},
	}
}

// geminiACPDeclaration: the watched `gemini --experimental-acp`-class Agent
// Client Protocol transport over stdio (internal/agents/geminiacp.go), reached
// via chat --approve. protocol_version "1" is the literal protocolVersion the
// adapter sends at initialize and the server must echo (geminiacp.go). Same
// installed CLI: 0.59.0, 2026-10-12.
func geminiACPDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("gemini", "0.59.0", "acp-stdio", "1"),
		Claims: []Claim{
			mc(Streaming, providerparity.Supported,
				"session/update agent_message_chunk notifications map to ChatEvent delta.",
				fixtureEvidence("internal/agents/geminiacp_test.go:TestGeminiACPFixture", digestGemini)),
			mc(Approvals, providerparity.Supported,
				"session/request_permission is answered through the shared approval/grant bridge; CLAUDE.md records this transport as live-verified with a real approved file write.",
				fixtureEvidence("internal/agents/geminiacp_test.go:TestGeminiACPApprovalAndResume; TestGeminiACPApprovalModeBoundary; TestGeminiACPSharedGrantAutoAllows", digestGemini)),
			mc(Cancellation, providerparity.Supported,
				"session/cancel is sent explicitly on Stop/disconnect -- a graceful protocol-level cancel, not only the generic context-kill every other scope relies on.",
				fixtureEvidence("internal/agents/geminiacp_test.go:TestGeminiACPFixture; TestGeminiACPApprovalAndResume", digestGemini)),
			mc(ActiveSteering, providerparity.Unavailable,
				"Same codex-only steering flag as the headless transport excludes gemini here too, despite ACP's open stdin making it protocol-capable in principle; no steer wiring exists for this agent name.",
				docEvidence("internal/agents/agentproxy.go: steering := agent.Name() == \"codex\" && !opts.Unattended && CodexApprovalEnabled(opts)")),
			mc(HistoryList, providerparity.Supported,
				"Reused from providerparity.Baseline(); transport-independent.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (gemini/HistoryList claim)", digestProviderparity)),
			mc(HistoryView, providerparity.Supported,
				"Reused from providerparity.Baseline(); transport-independent.",
				fixtureEvidence("internal/providerparity/contract_test.go:TestBaselineCoversEveryProviderProfileSurface (gemini/HistoryView claim)", digestProviderparity)),
			mc(NativeResume, providerparity.Supported,
				"session/load resumes the exact prior session before replaying history; a tighter mechanism than the headless transport's resume flag, same underlying session identity.",
				fixtureEvidence("internal/agents/geminiacp_test.go:TestGeminiACPApprovalAndResume", digestGemini)),
			mc(NamedProfiles, providerparity.Supported,
				"Transport-independent; see geminiHeadlessDeclaration.",
				fixtureEvidence("internal/agentaccount/accounts_test.go:TestProfilesAreProviderScopedAndEnvironmentIsolated", digestAccount)),
			mc(Incognito, providerparity.Unavailable,
				"Keyed by agent name only; same Unavailable grade as the headless transport.",
				fixtureEvidence("internal/incognito/incognito_test.go:TestProviderSupportIsConservative", digestIncognito)),
			mc(StrictPrivacy, providerparity.Supported,
				"Transport-independent; see geminiHeadlessDeclaration.",
				fixtureEvidence("internal/privacygate/gate_test.go:TestStrictPrivacyRequiresNoTrainingOrLocalPosture", digestPrivacygate)),
			mc(UsageReport, providerparity.Supported,
				"session/update usage_update notifications report consumed tokens against the exact context-window size mid-turn -- a more complete meter than the headless transport's end-of-turn-only token counts, though still not a dollar cost.",
				fixtureEvidence("internal/agents/geminiacp_test.go:TestGeminiACPFixture", digestGemini)),
		},
	}
}

// antigravityDeclaration: the `agy -p --output-format stream-json` headless
// transport (internal/agents/antigravity.go). antigravity has no interactive
// approval protocol and is NOT in providerparity.Providers (its parity work
// is owned separately by Mission m-ff49d15b). Installed CLI: agy --version ->
// 1.2.3, 2026-10-12.
func antigravityDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("antigravity", "1.2.3", "stream-json-stdout", "1.2.3"),
		Claims: []Claim{
			mc(Streaming, providerparity.Supported,
				"step_update agent_response text_delta content maps to ChatEvent delta.",
				fixtureEvidence("internal/agents/antigravity_test.go:TestAntigravityStream", digestAntigravityGoose)),
			mc(Approvals, providerparity.Unavailable,
				"\"Antigravity's headless stream has no interactive permission protocol\" (antigravity.go doc comment); ChatViaAgent surfaces a notice explaining the native-permissions posture rather than offering an approval bridge.",
				fixtureEvidence("internal/agents/antigravity_test.go:TestAntigravitySuccessfulPermissionDiagnostic; TestAntigravityFullAccessNotice", digestAntigravityGoose)),
			mc(Cancellation, providerparity.Supported,
				"Shared generic ChatViaAgent interrupt mechanism (see codexExecDeclaration); antigravity carries no additional native cancel RPC.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestChatViaAgentLoop", digestClaude)),
			mc(ActiveSteering, providerparity.Unavailable,
				"Not named in agentproxy.go's codex-only steering flag.",
				docEvidence("internal/agents/agentproxy.go: steering := agent.Name() == \"codex\" && !opts.Unattended && CodexApprovalEnabled(opts)")),
			mc(HistoryList, providerparity.Unavailable,
				"antigravity is not in providerparity.Providers and no sessions/trace listing surface reads its conversations; resume works (see NativeResume) but browsing past sessions does not.",
				docEvidence("internal/providerparity/contract.go: var Providers = []string{\"claude\", \"codex\", \"gemini\", \"local\"} (antigravity absent); grep for \"antigravity\" across cmd/commandem/sessions*.go and cmd/commandem/trace*.go returns no match")),
			mc(HistoryView, providerparity.Unavailable,
				"Same absence as HistoryList.",
				docEvidence("internal/providerparity/contract.go Providers list; no antigravity reader in cmd/commandem/sessions*.go or trace*.go")),
			mc(NativeResume, providerparity.Supported,
				"antigravityAgent.Command passes --conversation <id> when resuming, and the generic ChatSessionStoreKey mechanism records/recalls the last session id per project+agent+account across separate chat invocations.",
				fixtureEvidence("internal/agents/antigravity_test.go:TestAntigravityCommand; internal/agents/agentproxy_test.go:TestRecordLastChatSessionForAgent", digestAntigravityGoose)),
			mc(NamedProfiles, providerparity.Unknown,
				"commandem account --agent antigravity add <name> gives a named profile its own HOME (agy keeps its state under $HOME/.gemini and has no config-dir flag), so conversations, settings and logs are separate; git/ssh/gh config is symlinked from the real home. Sign-in separation is UNVERIFIED: agy stores its token keyring-first, and whether a sign-in under a replaced HOME stays apart from the default account has not been tested with a second real account.",
				docEvidence("internal/agentaccount/antigravity_test.go:TestAntigravityAddListRemoveManagedHome; internal/antigravitybin/home_test.go; state separation observed with HOME replaced on agy 1.5.9; credential separation not tested")),
			mc(Incognito, providerparity.Unavailable,
				"incognito.ProviderSupport's default branch (\"adapter has no verified ephemeral conversation mechanism\") applies; antigravity has no dedicated case.",
				docEvidence("internal/incognito/incognito.go ProviderSupport default branch")),
			mc(StrictPrivacy, providerparity.Unavailable,
				"No data-use evidence or product family is registered for antigravity, so privacygate's providerPosture resolves to an Unknown posture even with named profiles; Strict mode fails closed on Unknown by construction and cannot admit this engine. No data-use posture is asserted.",
				docEvidence("internal/privacygate/gate.go providerPosture: if !agentaccount.Supports(provider) { return ...StatusUnknown... }")),
			mc(UsageReport, providerparity.Unavailable,
				"antigravity.go's result handler hardcodes reported:=false on every turn (\"Native usage is conversation-cumulative, not the turn/context usage the shared meter expects\"); no token or cost figure is ever surfaced.",
				docEvidence("internal/agents/antigravity.go MapEvent, case \"result\": reported := false; ... UsageReported: &reported")),
		},
	}
}

// gooseDeclaration: Block's goose CLI, resume-per-turn (internal/agents/
// agentproxy.go gooseAgent). The adapter's own doc comment was written when
// goose was not installed in the dev environment ("DOCS-GROUNDED +
// UNVERIFIED"); this freeze's environment DOES have goose on PATH, and its
// version identity check (GooseVersionIsBlock) passes against it (a bare
// "1.51.0", not pressly/goose's "goose version vX" banner) -- so the CLI
// pinned below is confirmed to be Block's agent, though no live `goose run`
// turn was exercised in this freeze (no provider spend; read-only --version
// check only). Installed: goose --version -> 1.51.0, 2026-10-12.
func gooseDeclaration() Declaration {
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope:         matrixScope("goose", "1.51.0", "cli-resume-per-turn", "1.51.0"),
		Claims: []Claim{
			mc(Streaming, providerparity.Supported,
				"MapEvent treats assistant \"text\" content as a token delta, one fragment per stream-json line, per the pinned goose 1.51.0 contract comment.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestGooseMapEventFixture", digestAntigravityGoose)),
			mc(Approvals, providerparity.Unavailable,
				"goose has no native OS sandbox and neither of commandem's approval mechanisms (claude's --disallowedTools argv matching, codex/gemini's native sandbox + approval bridge) reaches it; the only unattended guardrail is the --verify gate autopilot requires for non-claude agents.",
				docEvidence("internal/agents/agentproxy.go gooseAgent doc comment, \"SAFETY NOTE (corrected 2026-09-17, fable audit)\" paragraph")),
			mc(Cancellation, providerparity.Supported,
				"Shared generic ChatViaAgent interrupt mechanism (see codexExecDeclaration).",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestChatViaAgentLoop", digestClaude)),
			mc(ActiveSteering, providerparity.Unavailable,
				"Not named in agentproxy.go's codex-only steering flag.",
				docEvidence("internal/agents/agentproxy.go: steering := agent.Name() == \"codex\" && !opts.Unattended && CodexApprovalEnabled(opts)")),
			mc(HistoryList, providerparity.Unavailable,
				"goose is not in providerparity.Providers and no sessions/trace listing surface reads its conversations.",
				docEvidence("internal/providerparity/contract.go Providers list (goose absent); no goose reader in cmd/commandem/sessions*.go or trace*.go")),
			mc(HistoryView, providerparity.Unavailable,
				"Same absence as HistoryList.",
				docEvidence("internal/providerparity/contract.go Providers list; no goose reader in cmd/commandem/sessions*.go or trace*.go")),
			mc(NativeResume, providerparity.Supported,
				"gooseAgent.Command appends --resume --name <session> when resuming; goose sessions are name-addressable rather than UUID-addressable, and the adapter threads its chosen --name through MapEvent's returned session id for the generic last-chat-session store.",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestGooseCommandShape; TestGooseMapEventFixture", digestAntigravityGoose)),
			mc(NamedProfiles, providerparity.Unavailable,
				"goose is absent from agentaccount's provider map; commandem account --agent goose is refused the same way any unsupported agent is.",
				docEvidence("internal/agentaccount/accounts.go ProviderFor (goose absent from the provider map)")),
			mc(Incognito, providerparity.Unavailable,
				"incognito.ProviderSupport's default branch applies; goose has no dedicated case.",
				docEvidence("internal/incognito/incognito.go ProviderSupport default branch")),
			mc(StrictPrivacy, providerparity.Unavailable,
				"agentaccount.Supports(\"goose\") is false; Strict mode fails closed the same way it does for antigravity (see antigravityDeclaration).",
				docEvidence("internal/privacygate/gate.go providerPosture: if !agentaccount.Supports(provider) { return ...StatusUnknown... }")),
			mc(UsageReport, providerparity.Degraded,
				"The \"complete\" event reports input/output token totals (no cost field; goose has no dollar accounting, same shape as codex's degraded grade).",
				fixtureEvidence("internal/agents/agentproxy_test.go:TestGooseMapEventFixture", digestAntigravityGoose)),
		},
	}
}
