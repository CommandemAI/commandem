import XCTest
@testable import CommandemMenuBar

// Asserts the Swift WireVocab enums match contract/vocab.json (the same
// fixture the Go test TestGoVocabMatchesContract asserts). A rename on
// either side of the build boundary fails one of the two tests.
final class WireVocabTests: XCTestCase {
    struct Vocab: Decodable {
        let source_availability_sources: [String]
        let chat_error_classes: [String]
        struct LaneNamesJSON: Decodable { let workbench_infix: String; let workbench_format: String; let main_checkout_format: String }
        let lane_names: LaneNamesJSON
        let source_availability_states: [String]
        let source_availability_reasons: [String]
        let run_failure_kinds: [String]
        let buckets: [String]
        struct BucketLabelJSON: Decodable { let short: String; let long: String; let icon: String }
        let bucket_labels: [String: BucketLabelJSON]
        let agent_phases: [String]
        let check_statuses: [String]
        let directive_drift_states: [String]
        let monitor_statuses: [String]
        let stream_events: [String]
        // Audit H7 additions.
        let chat_modes: [String]
        let chat_mode_display_labels: [String: String]
        let chat_restart: [String: String]
        let lane_continue_line: String
        let chat_privacy_phases: [String]
        let chat_lane_states: [String]
        let usage_limit_states: [String]
        let usage_cache_states: [String]
        let usage_lane_coverage_states: [String]
        let autonomy_tiers: [String]
        let floor_modes: [String]
        let policy_tiers: [String]
        let continuity_reasons: [String]
        let persona_enforcement: [String]
        let tool_failure_kinds: [String]
        let suggestion_action_kinds: [String]
        let inbox_kinds: [String]
        let needs_you_categories: [String]
        let owner_step_kinds: [String]
        let owner_step_labels: [String: String]
        // Agent Builder (Mission m-ad137ec2) additions.
        let agentdef_engines: [String]
        let agentdef_permission_modes: [String]
        let agentdef_property_kinds: [String]
        let agentdef_artifact_kinds: [String]
        let agentdef_compile_targets: [String]
        let agentdef_mapping_classes: [String]
        let agentdef_outcome_check_states: [String]
        let agentdef_persona_roles: [String]
        let operational_lane_roles: [String]
        // Swarms workspace (Mission m-7aaf3a41) additions.
        let swarm_statuses: [String]
        let approval_causes: [String]
        let approval_resolutions: [String]
        let default_floor_rules: [String]
        let launcher_disclosure_segments: [String]
        let launcher_network_modes: [String]
        let yolo_scopes: [String]
        let yolo_expiries: [String]
        let yolo_end_reasons: [String]
        let publishing_classes: [String]
        let yolo_labels: [String: String]
        let approval_list: [String]
        let approval_list_labels: [String: String]
        let swarm_verdicts: [String]
        let swarm_worker_states: [String]
        let swarm_origins: [String]
        let swarm_events: [String]
        // Mission trust glyph (Mission m-fed79cd3) additions.
        let mission_steps: [String]
        let mission_trust: [String]
        let mission_verify_sources: [String]
        let gate_readiness: [String]
        // Privacy redesign (Mission m-b09be8d3).
        let chat_privacy_authorship: [String]
        let privacy_trigger_kinds: [String]
        let privacy_owner_messages_rules: [String]
        let privacy_rule_sources: [String]
        let privacy_rule_ids: [String]
        let privacy_decision_causes: [String]
        // The named state behind the trust word (missiongrade, 2026-11-13).
        let mission_trust_states: [String]
        // Squadron view (docs/design-squadron-view.md); optional until a
        // consumer needs a stricter decode.
        let squadron_member_statuses: [String]?
        let squadron_member_duties: [String]?
        let squadron_staleness: [String]?
        let squadron_message_kinds: [String]?
        let squadron_events: [String]?
        let squadron_task_states: [String]?
        // billing_kind from model --check-account (internal/agentaccount).
        let account_billing_kinds: [String]?
        // Launch card (unit 9): optional until its keys land in this tree.
        let launch_enforced_by: [String]?
        let launch_done_states: [String]?
        let launch_history_states: [String]?
    }

    func testOperationalLaneRoleVocabulary() throws {
        let fixture = try loadFixture()
        XCTAssertEqual(OperationalLaneRole.allCases.map(\.rawValue), fixture.operational_lane_roles)
    }

    private func loadFixture() throws -> Vocab {
        // #filePath is this source at <repo>/menubar/Tests/CommandemMenuBarTests/.
        // Walk up to <repo>, then contract/vocab.json.
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let data = try Data(contentsOf: url)
        return try JSONDecoder().decode(Vocab.self, from: data)
    }

    private func assertSet(_ name: String, _ got: [String], _ want: [String]) {
        XCTAssertEqual(Set(got), Set(want),
            "\(name): Swift WireVocab drifted from contract/vocab.json")
    }

    func testSourceAvailabilityVocabMatchesContract() throws {
        let v = try loadFixture()
        assertSet("source_availability_sources", SourceAvailabilitySource.allCases.map(\.rawValue), v.source_availability_sources)
        assertSet("source_availability_states", SourceAvailabilityState.allCases.map(\.rawValue), v.source_availability_states)
        assertSet("source_availability_reasons", SourceAvailabilityReason.allCases.map(\.rawValue), v.source_availability_reasons)
    }

    func testChatErrorClassesMatchContract() throws {
        assertSet("chat_error_classes", ChatErrorClassVocab.allCases.map(\.rawValue), try loadFixture().chat_error_classes)
    }

    func testGateReadinessMatchesContract() throws {
        XCTAssertEqual(GateReadinessVocab.allCases.map(\.rawValue), try loadFixture().gate_readiness)
    }

    func testWireVocabMatchesContract() throws {
        assertSet("run_failure_kinds", RunFailureKindVocab.allCases.map(\.rawValue), try loadFixture().run_failure_kinds)
        let v = try loadFixture()
        assertSet("buckets", AttentionBucket.allCases.map(\.rawValue), v.buckets)
        // Labels and icons: additive vocabulary, wire value stays "attention".
        for bucket in AttentionBucket.allCases {
            let want = v.bucket_labels[bucket.rawValue]
            let got = BucketLabel.of(bucket)
            XCTAssertEqual(got?.short, want?.short, "bucket_labels.\(bucket.rawValue).short drifted from contract/vocab.json")
            XCTAssertEqual(got?.long, want?.long, "bucket_labels.\(bucket.rawValue).long drifted from contract/vocab.json")
            XCTAssertEqual(got?.icon, want?.icon, "bucket_labels.\(bucket.rawValue).icon drifted from contract/vocab.json")
        }
        XCTAssertEqual(BucketLabel.attention, BucketLabel(short: "Needs you", long: "Needs you", icon: "exclamationmark.bubble.fill"))
        XCTAssertEqual(BucketLabel.active, BucketLabel(short: "Active", long: "Active", icon: "waveform"))
        XCTAssertEqual(AttentionBucket.attention.rawValue, "attention", "the wire value is frozen")
        assertSet("agent_phases", AgentPhase.allCases.map(\.rawValue), v.agent_phases)
        assertSet("check_statuses", CheckStatus.allCases.map(\.rawValue), v.check_statuses)
        assertSet("directive_drift_states", DirectiveDriftState.allCases.map(\.rawValue), v.directive_drift_states)
        assertSet("monitor_statuses", MonitorStatus.allCases.map(\.rawValue), v.monitor_statuses)
        // Assert the PRODUCTION handled-events set (not a hand-typed copy
        // in the test) is a subset of the contract. Subset, not equality:
        // additive Go-side events deliberately don't require shell handling
        // (consumers ignore unknown events by contract). A renamed event
        // Go-side would drop out of the subset and fail here.
        XCTAssertTrue(CommandemStream.handledEvents.isSubset(of: Set(v.stream_events)),
            "CommandemStream.handledEvents drifted from contract/vocab.json")
    }

    func testChatLaneStateVocabMatchesContract() throws {
        let v = try loadFixture()
        assertSet("chat_lane_states", ChatLaneStateVocab.allCases.map(\.rawValue), v.chat_lane_states)
    }

    func testPrivacyVocabulariesMatchContract() throws {
        let v = try loadFixture()
        assertSet("chat_privacy_authorship", ChatPrivacyAuthorship.allCases.map(\.rawValue), v.chat_privacy_authorship)
        assertSet("privacy_trigger_kinds", PrivacyTriggerKindVocab.allCases.map(\.rawValue), v.privacy_trigger_kinds)
        assertSet("privacy_owner_messages_rules", PrivacyMessagesRule.allCases.map(\.rawValue), v.privacy_owner_messages_rules)
        assertSet("privacy_rule_sources", PrivacyRuleSource.allCases.map(\.rawValue), v.privacy_rule_sources)
        assertSet("privacy_rule_ids", PrivacyRuleID.allCases.map(\.rawValue), v.privacy_rule_ids)
        assertSet("privacy_decision_causes", ChatPrivacyRefusalCause.allCases.map(\.rawValue), v.privacy_decision_causes)
    }

    func testUsageStateVocabMatchesContract() throws {
        let v = try loadFixture()
        assertSet("usage_limit_states", UsageLimitStateVocab.allCases.map(\.rawValue), v.usage_limit_states)
        assertSet("usage_cache_states", UsageCacheStateVocab.allCases.map(\.rawValue), v.usage_cache_states)
        assertSet("usage_lane_coverage_states", UsageLaneCoverageVocab.allCases.map(\.rawValue), v.usage_lane_coverage_states)
    }

    func testChatPrivacyPhaseVocabMatchesContract() throws {
        let v = try loadFixture()
        assertSet("chat_privacy_phases", ChatPrivacyPhaseVocab.allCases.map(\.rawValue), v.chat_privacy_phases)
        for phase in ChatPrivacyPhaseVocab.allCases {
            let presentation = try XCTUnwrap(ChatPrivacyIssuePhase(rawValue: phase.rawValue))
            XCTAssertNotEqual(presentation, .unknown, "known wire phases cannot use the unknown fallback")
        }
    }

    // The phase membership sets back the menubar's Approve/Kill gating and
    // terminal-run sorting. Pin their contents so a future edit can't widen
    // or narrow a set silently.
    func testAgentPhaseSets() {
        XCTAssertEqual(AgentPhase.inFlight, [.planning, .executing, .waitingQuota, .running])
        XCTAssertTrue(AgentPhase.inFlight.isDisjoint(with: AgentPhase.terminal),
            "in-flight and terminal phases must not overlap")
        XCTAssertFalse(AgentPhase.inFlight.contains(.queued),
            "a queued run isn't in-flight (no worker running it yet)")
    }

    // AgentPhase.matches routes a raw wire string through the enum, so an
    // unknown or mistyped phase matches nothing rather than a dead branch.
    func testAgentPhaseMatches() {
        XCTAssertTrue(AgentPhase.matches("executing", AgentPhase.inFlight))
        XCTAssertFalse(AgentPhase.matches("done", AgentPhase.inFlight))
        XCTAssertTrue(AgentPhase.matches("done", AgentPhase.terminal))
        XCTAssertTrue(AgentPhase.matches("awaiting-approval", AgentPhase.needsApproval))
        XCTAssertTrue(AgentPhase.matches("awaiting_context_review", AgentPhase.needsContextReview))
        XCTAssertFalse(AgentPhase.matches("awaiting_context_review", AgentPhase.needsApproval))
        // The underscore-typo regression: an unknown raw string (here the
        // wrong "awaiting_approval" spelling) decodes to no case, so it
        // matches nothing instead of silently passing.
        XCTAssertFalse(AgentPhase.matches("awaiting_approval", AgentPhase.needsApproval))
        XCTAssertFalse(AgentPhase.matches(nil, AgentPhase.inFlight))
    }

    // Regression for the exact drift this work fixed: the awaiting-approval
    // notification-reason branch was dead because it compared the wire's
    // "awaiting-approval" against a "awaiting_approval" literal.
    func testAwaitingApprovalReason() throws {
        let json = #"[{"name":"X","working_dir":"/tmp/x","agent":{"phase":"awaiting-approval"}}]"#
        let ps = try JSONDecoder().decode([CommandemProject].self, from: json.data(using: .utf8)!)
        let reason = CommandemStreamTestShim.attentionReason(projects: ps, project: "X")
        XCTAssertEqual(reason, "agent awaiting approval",
            "awaiting-approval phase must map to its reason (the underscore-typo regression)")
    }
}

extension WireVocabTests {
    // Audit H7: chat modes / autonomy tiers / floor + policy vocabularies
    // must match contract/vocab.json (the Go side asserts the same file).
    func testModeTierAndFloorVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("chat_modes", ChatModeVocab.allCases.map(\.rawValue), v.chat_modes)
        XCTAssertEqual(v.chat_mode_display_labels, [
            "guarded_auto": ChatModeDisplayLabel.guardedAuto.rawValue,
            "full_auto": ChatModeDisplayLabel.fullAuto.rawValue,
            "gemini_yolo": ChatModeDisplayLabel.geminiYOLO.rawValue,
            "claude_auto": ChatModeDisplayLabel.claudeAuto.rawValue,
            "antigravity_full_auto_preview": ChatModeDisplayLabel.antigravityFullAutoPreview.rawValue,
        ])
        XCTAssertEqual(v.chat_restart, ["event": ChatRestartVocab.event, "automatic_reason": ChatRestartVocab.automaticReason])
        XCTAssertEqual(v.lane_continue_line, LaneContinueVocab.line)
        XCTAssertEqual(ChatAutomaticReason.restartBrief.rawValue, ChatRestartVocab.automaticReason)
        assertSetForExtension("autonomy_tiers", AutonomyTierVocab.allCases.map(\.rawValue), v.autonomy_tiers)
        assertSetForExtension("floor_modes", FloorModeVocab.allCases.map(\.rawValue), v.floor_modes)
        assertSetForExtension("policy_tiers", PolicyTierVocab.allCases.map(\.rawValue), v.policy_tiers)
        assertSetForExtension("persona_enforcement", PersonaEnforcementVocab.allCases.map(\.rawValue), v.persona_enforcement)
        assertSetForExtension("continuity_reasons", ContinuityReasonVocab.allCases.map(\.rawValue), v.continuity_reasons)
        assertSetForExtension("tool_failure_kinds", ToolFailureKindVocab.allCases.map(\.rawValue), v.tool_failure_kinds)
        assertSetForExtension("suggestion_action_kinds", SuggestionActionKindVocab.allCases.map(\.rawValue), v.suggestion_action_kinds)
        // Equality (not subset): inbox_kinds is a small, fully-declared
        // vocabulary (cmd/commandem/inbox.go's AllInboxKinds()), so
        // InboxKindVocab mirrors it 1:1 exactly like the closed vocabs
        // above. See InboxKindVocab's doc comment (WireVocab.swift) for why
        // this is a separate type from NotifKind's richer rendering enum,
        // not a reuse of it.
        assertSetForExtension("inbox_kinds", InboxKindVocab.allCases.map(\.rawValue), v.inbox_kinds)
        assertSetForExtension("needs_you_categories", NeedsYouCategoryVocab.allCases.map(\.rawValue), v.needs_you_categories)
        assertSetForExtension("owner_step_kinds", OwnerStepKindVocab.allCases.map(\.rawValue), v.owner_step_kinds)
        XCTAssertEqual(OwnerStepLabelVocab.all, v.owner_step_labels)
    }

    // Agent Builder (Mission m-ad137ec2 task t-04075665, U1): the
    // commandem.agent v1 enum-like strings, mirrored against the SAME
    // fixture internal/agentdef's TestAgentDefinitionVocabMatchesContract
    // asserts Go-side. All six are small, fully-declared vocabularies
    // (agentdef.Engines()/PermissionModes()/PropertyKinds()/
    // ArtifactKinds()/CompileTargets()/MappingClasses()), so equality, not
    // a subset check.
    func testAgentDefVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("agentdef_engines",
            AgentDefEngineVocab.allCases.map(\.rawValue), v.agentdef_engines)
        assertSetForExtension("agentdef_permission_modes",
            AgentDefPermissionModeVocab.allCases.map(\.rawValue), v.agentdef_permission_modes)
        assertSetForExtension("agentdef_property_kinds",
            AgentDefPropertyKindVocab.allCases.map(\.rawValue), v.agentdef_property_kinds)
        assertSetForExtension("agentdef_artifact_kinds",
            AgentDefArtifactKindVocab.allCases.map(\.rawValue), v.agentdef_artifact_kinds)
        assertSetForExtension("agentdef_compile_targets",
            AgentDefCompileTargetVocab.allCases.map(\.rawValue), v.agentdef_compile_targets)
        assertSetForExtension("agentdef_outcome_check_states",
            AgentDefOutcomeCheckVocab.allCases.map(\.rawValue), v.agentdef_outcome_check_states)
        assertSetForExtension("agentdef_persona_roles",
            AgentDefPersonaRoleVocab.allCases.map(\.rawValue), v.agentdef_persona_roles)
        assertSetForExtension("agentdef_mapping_classes",
            AgentDefMappingClassVocab.allCases.map(\.rawValue), v.agentdef_mapping_classes)
    }

    // Swarms workspace (Mission m-7aaf3a41 task t-77f37ae5, S13): the five
    // internal/swarm closed vocabularies, mirrored against the SAME fixture
    // cmd/commandem/contract_test.go's TestSwarmVocabMatchesContract asserts
    // Go-side. Equality (not subset) -- each is a small, fully-declared set.
    func testSwarmVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("approval_causes", ApprovalCauseVocab.allCases.map(\.rawValue), v.approval_causes)
        assertSetForExtension("approval_resolutions", ApprovalResolutionVocab.allCases.map(\.rawValue), v.approval_resolutions)
        assertSetForExtension("default_floor_rules", DefaultFloorRuleVocab.allCases.map(\.rawValue), v.default_floor_rules)
        XCTAssertEqual(v.launcher_disclosure_segments, ["sandbox", "mode", "writes", "network", "denied_reads", "protected"])
        XCTAssertEqual(v.launcher_network_modes, ["off", "allowlist", "open"])
        assertSetForExtension("yolo_scopes", YOLOScopeVocab.allCases.map(\.rawValue), v.yolo_scopes)
        assertSetForExtension("yolo_expiries", YOLOExpiryVocab.allCases.map(\.rawValue), v.yolo_expiries)
        assertSetForExtension("yolo_end_reasons", YOLOEndReasonVocab.allCases.map(\.rawValue), v.yolo_end_reasons)
        assertSetForExtension("publishing_classes", PublishingClassVocab.allCases.map(\.rawValue), v.publishing_classes)
        XCTAssertFalse(v.yolo_labels.isEmpty)
        XCTAssertFalse(v.yolo_labels.values.contains { $0.isEmpty || $0.contains("\u{2014}") })
        XCTAssertFalse(v.chat_modes.contains { $0.lowercased() == "yolo" }, "YOLO is a toggle, not a chat mode")
        assertSetForExtension("approval_list", ApprovalListVocab.allCases.map(\.rawValue), v.approval_list)
        XCTAssertEqual(Set(v.approval_list_labels.keys), Set(v.approval_list), "approval_list_labels must label every entry")
        XCTAssertFalse(v.approval_list_labels.values.contains { $0.isEmpty || $0.contains("\u{2014}") })
        assertSetForExtension("swarm_statuses", SwarmStatusVocab.allCases.map(\.rawValue), v.swarm_statuses)
        assertSetForExtension("swarm_verdicts", SwarmVerdictVocab.allCases.map(\.rawValue), v.swarm_verdicts)
        assertSetForExtension("swarm_worker_states", SwarmWorkerStateVocab.allCases.map(\.rawValue), v.swarm_worker_states)
        assertSetForExtension("swarm_origins", SwarmOriginVocab.allCases.map(\.rawValue), v.swarm_origins)
        assertSetForExtension("swarm_events", SwarmEventKindVocab.allCases.map(\.rawValue), v.swarm_events)
    }

    // Mission trust glyph (Mission m-fed79cd3, Slice 4): the three
    // internal/missionstep closed vocabularies, mirrored against the SAME
    // fixture cmd/commandem/contract_test.go's TestMissionStepVocabMatches
    // Contract (or equivalent) asserts Go-side. Equality (not subset) --
    // each is a small, fully-declared set.
    func testMissionStepVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("mission_steps", MissionStepVocab.allCases.map(\.rawValue), v.mission_steps)
        assertSetForExtension("mission_trust", MissionTrustVocab.allCases.map(\.rawValue), v.mission_trust)
        assertSetForExtension("mission_verify_sources",
            MissionVerifySourceVocab.allCases.map(\.rawValue), v.mission_verify_sources)
    }

    // The named trust states (missiongrade.AllTrustStates, asserted Go-side
    // by TestMissionStepVocabMatchesContract). Equality, not subset: a state
    // Go adds without a case here would silently draw the unknown glyph.
    func testMissionTrustStateVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("mission_trust_states",
            MissionTrustStateVocab.allCases.map(\.rawValue), v.mission_trust_states)
    }

    // Squadron vocab (internal/squadron; asserted Go-side by
    // TestSquadronVocabMatchesContract). Equality, not subset.
    func testSquadronVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("squadron_member_statuses",
            SquadronMemberStatusVocab.allCases.map(\.rawValue), v.squadron_member_statuses ?? [])
        assertSetForExtension("squadron_member_duties",
            SquadronMemberDutyVocab.allCases.map(\.rawValue), v.squadron_member_duties ?? [])
        assertSetForExtension("squadron_staleness",
            SquadronStalenessVocab.allCases.map(\.rawValue), v.squadron_staleness ?? [])
        assertSetForExtension("squadron_message_kinds",
            SquadronMessageKindVocab.allCases.map(\.rawValue), v.squadron_message_kinds ?? [])
        assertSetForExtension("squadron_events",
            SquadronEventVocab.allCases.map(\.rawValue), v.squadron_events ?? [])
        assertSetForExtension("squadron_task_states",
            SquadronTaskStateVocab.allCases.map(\.rawValue), v.squadron_task_states ?? [])
        XCTAssertEqual(SquadronMemberStatusVocab.from("nonsense"), .running)
    }

    // Account billing kinds (asserted Go-side by
    // TestAccountBillingVocabMatchesContract). Equality, not subset.
    func testAccountBillingVocab() throws {
        let v = try loadFixtureForExtension()
        assertSetForExtension("account_billing_kinds",
            AccountBillingKindVocab.allCases.map(\.rawValue), v.account_billing_kinds ?? [])
    }

    // A missing or future state reads unknown, never a guessed neighbour.
    func testMissionTrustStateUnknownFallback() {
        XCTAssertEqual(MissionTrustStateVocab.from(nil), .unknown)
        XCTAssertEqual(MissionTrustStateVocab.from(""), .unknown)
        XCTAssertEqual(MissionTrustStateVocab.from("a_state_added_later"), .unknown)
        XCTAssertEqual(MissionTrustStateVocab.from("check_passed_unproven"), .checkPassedUnproven)
    }

    // Pins the terminal-status set used to decide when a detail poll stops
    // (SwarmsModel/FleetArea): a status outside this set must keep polling.
    func testSwarmStatusTerminalSet() {
        XCTAssertEqual(SwarmStatusVocab.terminal, [.finished, .stopped, .abandoned])
        XCTAssertFalse(SwarmStatusVocab.terminal.contains(.running))
        XCTAssertFalse(SwarmStatusVocab.terminal.contains(.launching))
        XCTAssertFalse(SwarmStatusVocab.terminal.contains(.stopping))
    }

    // Regression for the exact drift this guards: a "reminder" inbox item
    // (D6, Mission m-ad137ec2 task t-54617d52) used to find no NotifKind
    // case at NotificationCenterView's merge site
    // (`NotifKind(rawValue: it.kind) ?? .run`) and silently render as a
    // completed run instead of itself. This pins the fix.
    func testReminderInboxKindMapsToReminderNotifKind() {
        XCTAssertEqual(NotifKind(rawValue: InboxKindVocab.reminder.rawValue), .reminder)
    }

    // Companion regression for "conflict" (Mission m-ad137ec2 D6 follow-up,
    // commit 8f5a5c04's documented gap): a roadmap<->GitHub sync conflict
    // batch card (cmd/commandem/inbox.go's inboxRoadmapConflicts) used to
    // find no NotifKind case at the same merge site and silently render
    // with a completed-run's label/icon/tint/action instead of its own.
    func testConflictInboxKindMapsToConflictNotifKind() {
        XCTAssertEqual(NotifKind(rawValue: InboxKindVocab.conflict.rawValue), .conflict)
    }

    // Every InboxKindVocab case must resolve to ITS OWN NotifKind, never a
    // silent `?? .run` fallback -- the exact class of drift both regressions
    // above pin individually. A future inbox_kinds addition with no matching
    // NotifKind case fails HERE first, rather than shipping unnoticed.
    func testEveryInboxKindHasItsOwnNotifKind() {
        for kind in InboxKindVocab.allCases {
            XCTAssertEqual(NotifKind(rawValue: kind.rawValue)?.rawValue, kind.rawValue,
                "InboxKindVocab.\(kind.rawValue) has no matching NotifKind case "
                + "(falls back to .run at the merge site)")
        }
    }

    func loadFixtureForExtension() throws -> Vocab {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        return try JSONDecoder().decode(Vocab.self, from: Data(contentsOf: url))
    }

    func assertSetForExtension(_ name: String, _ got: [String], _ want: [String]) {
        XCTAssertEqual(Set(got), Set(want),
            "\(name): Swift WireVocab drifted from contract/vocab.json")
    }
}

extension WireVocabTests {
    /// Launch card enums. Uses the same fixture loader as every other vocab
    /// test (vocab.json also carries non-array keys, so a [String:[String]]
    /// cast would always fail). Skips only while this tree lacks the keys.
    func testLaunchVocabMatchesContractWhenPresent() throws {
        let v = try loadFixtureForExtension()
        guard let enforced = v.launch_enforced_by,
              let done = v.launch_done_states,
              let hist = v.launch_history_states else {
            throw XCTSkip("launch_* keys not in this tree's vocab.json yet")
        }
        assertSetForExtension("launch_enforced_by", LaunchEnforcedByVocab.allCases.map(\.rawValue), enforced)
        assertSetForExtension("launch_done_states", LaunchDoneStateVocab.allCases.map(\.rawValue), done)
        assertSetForExtension("launch_history_states", LaunchHistoryStateVocab.allCases.map(\.rawValue), hist)
    }
}

extension WireVocabTests {
    /// Team brief enums (internal/teambrief; asserted Go-side by
    /// TestVocabMatchesContract in that package). Equality, not subset.
    func testTeamBriefVocab() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let raw = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any] ?? [:]
        func want(_ key: String) -> [String] { raw[key] as? [String] ?? [] }
        assertSetForExtension("team_brief_author_kinds",
            TeamBriefAuthorKindVocab.allCases.map(\.rawValue), want("team_brief_author_kinds"))
        assertSetForExtension("team_brief_ref_kinds",
            TeamBriefRefKindVocab.allCases.map(\.rawValue), want("team_brief_ref_kinds"))
        assertSetForExtension("team_brief_relations",
            TeamBriefRelationVocab.allCases.map(\.rawValue), want("team_brief_relations"))
        assertSetForExtension("team_brief_gate_classes",
            TeamBriefGateClassVocab.allCases.map(\.rawValue), want("team_brief_gate_classes"))
        assertSetForExtension("team_brief_gate_base_fails",
            TeamBriefGateBaseFailVocab.allCases.map(\.rawValue), want("team_brief_gate_base_fails"))
        assertSetForExtension("team_brief_gate_sources",
            TeamBriefGateSourceVocab.allCases.map(\.rawValue), want("team_brief_gate_sources"))
        assertSetForExtension("team_brief_channels",
            TeamBriefChannelVocab.allCases.map(\.rawValue), want("team_brief_channels"))
        assertSetForExtension("team_brief_when",
            TeamBriefWhenVocab.allCases.map(\.rawValue), want("team_brief_when"))
        assertSetForExtension("team_brief_report_statuses",
            TeamBriefReportStatusVocab.allCases.map(\.rawValue), want("team_brief_report_statuses"))
        assertSetForExtension("team_brief_provenance",
            TeamBriefProvenanceVocab.allCases.map(\.rawValue), want("team_brief_provenance"))
        assertSetForExtension("team_brief_tiers",
            TeamBriefTierVocab.allCases.map(\.rawValue), want("team_brief_tiers"))
        XCTAssertFalse(want("team_brief_tiers").isEmpty, "keys missing from vocab.json")
    }
}
