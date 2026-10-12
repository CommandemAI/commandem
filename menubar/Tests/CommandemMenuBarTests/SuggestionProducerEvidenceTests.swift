import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SuggestionProducerEvidenceTests: XCTestCase {
    private var journal: URL!
    private func context(_ privacy: PrivacyMode = .standard) -> SuggestionProducerContext {
        .init(project: "producer-fixture", provider: "claude", account: "fixture-profile",
              model: "opus", privacy: privacy)
    }
    override func setUp() {
        super.setUp()
        journal = FileManager.default.temporaryDirectory.appendingPathComponent("producer-\(UUID().uuidString).jsonl")
        InteractionEventJournal.pathOverride = journal
        InteractionEventJournal.resetForTesting()
    }
    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = nil
        try? FileManager.default.removeItem(at: journal)
        super.tearDown()
    }
    private func rows() -> [InteractionEventRecord] {
        InteractionEventJournal.flushForTesting()
        let data = (try? Data(contentsOf: journal)) ?? Data()
        return data.split(separator: 10).compactMap { try? JSONDecoder().decode(InteractionEventRecord.self, from: Data($0)) }
            .filter { $0.family == "suggestion" }
    }
    private func heldChat(privacy: PrivacyMode = .standard) -> CommandemChat {
        let chat = CommandemChat()
        chat.registryProject = "producer-fixture"
        chat.registryPreferenceKey = "producer-fixture"
        chat.incognitoActive = privacy.usesEphemeralRetention
        chat.setLastStartArgsForTesting(project: "producer-fixture", privacyMode: privacy)
        chat.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1am (America/New_York)"}"#.utf8))
        return chat
    }
    private func exercise(_ evidence: SuggestionProducerEvidence, text: String) throws {
        evidence.impressed()
        evidence.impressed()
        let chat = heldChat()
        chat.bindSuggestionSeed(try XCTUnwrap(evidence.insert(text: text)))
        chat.send(text + " edited")
        let familyRows = rows().filter { $0.suggestion_family == evidence.family }
        XCTAssertEqual(familyRows.map(\.stage), ["eligible", "generated", "impressed", "inserted", "edited", "sent"])
        XCTAssertTrue(familyRows.allSatisfy { $0.impression_id == evidence.id })
        XCTAssertEqual(familyRows.last?.suggestion_id, evidence.candidateIDs.first)
        XCTAssertFalse(try String(contentsOf: journal, encoding: .utf8).contains(text))
    }

    func testModelEffortActualDecisionAndSeedFunnel() throws {
        let evidence = SuggestionProducerEvidence.modelEffortEvidence(context())
        XCTAssertNotNil(evidence.completeModel(.init(tier: "easy", score: 1, reason: "PRIVATE_REASON_CANARY",
            modelHint: "haiku", effortHint: "low"), model: "opus", effort: "max"))
        try exercise(evidence, text: "PRIVATE_MODEL_DRAFT_CANARY")
    }

    func testPromptQualityActualScaffoldAndSeedFunnel() throws {
        let evidence = SuggestionProducerEvidence.promptQualityEvidence(context())
        let warning = try XCTUnwrap(evidence.completeQuality(.init(vague: true, score: 1, reason: "PRIVATE_REASON_CANARY")))
        let text = ChatPromptQuality.improvedDraft("PRIVATE_QUALITY_DRAFT_CANARY", warning: warning)
        try exercise(evidence, text: text)
    }

    func testMatrixContextAndTransitionShareOneContentFreeSeed() throws {
        let matrix = SuggestionProducerEvidence(family: "matrix_context", context: context(), path: "matrix", source: "bridge_review", scorer: "matrix_preview")
        let transition = SuggestionProducerEvidence(family: "transition", context: context(), path: "transition_plan", source: "agent_change", scorer: "transition_plan")
        matrix.complete(candidateIDs: ["bundle"])
        transition.complete(candidateIDs: ["recommendation"])
        matrix.impressed(); transition.impressed()
        let chat = heldChat()
        let seed = try XCTUnwrap(matrix.insert(text: "PRIVATE_CONTEXT_CANARY", linked: transition))
        XCTAssertEqual(seed.linkedAttributions.count, 1)
        chat.bindSuggestionSeed(seed)
        chat.send("PRIVATE_CONTEXT_CANARY")
        for family in ["matrix_context", "transition"] {
            XCTAssertEqual(rows().filter { $0.suggestion_family == family }.map(\.stage),
                           ["eligible", "generated", "impressed", "inserted", "sent"])
        }
        XCTAssertEqual(chat.suggestionRatingSeed?.text, "")
        chat.rateLastSuggestion("useful")
        XCTAssertEqual(rows().filter { $0.stage == "rated" && $0.suggestion_family == "matrix_context" }.count, 1)
        XCTAssertFalse(rows().contains { $0.stage == "rated" && $0.suggestion_family == "transition" },
                       "one rating of the context bundle is not a separate transition rating")
        XCTAssertFalse(try String(contentsOf: journal, encoding: .utf8).contains("PRIVATE_CONTEXT_CANARY"))
    }

    func testTransitionAbandonmentUsesExistingHumanSeedBoundary() throws {
        let transition = SuggestionProducerEvidence(family: "transition", context: context(), path: "transition_plan", source: "agent_change", scorer: "transition_plan")
        transition.complete(candidateIDs: ["recommendation"])
        do {
            let chat = heldChat()
            chat.bindSuggestionSeed(try XCTUnwrap(transition.insert(text: "never sent")))
        }
        XCTAssertEqual(rows().map(\.stage), ["eligible", "generated", "inserted", "abandoned"])
    }

    func testFailedAndEmptyResultsCannotBecomeCandidates() {
        let failed = SuggestionProducerEvidence.modelEffortEvidence(context())
        failed.complete(candidateIDs: ["not-admitted"], failure: "superseded")
        failed.complete(candidateIDs: ["late-result"])
        failed.impressed()
        XCTAssertNil(failed.insert(text: "private"))
        let empty = SuggestionProducerEvidence.promptQualityEvidence(context())
        XCTAssertNil(empty.completeQuality(.init(vague: false, score: 0, reason: "")))
        empty.impressed()
        XCTAssertNil(empty.insert(text: "private"))
        XCTAssertEqual(rows().map(\.stage), ["eligible", "generated", "eligible", "generated"])
        XCTAssertEqual(rows().filter { $0.stage == "generated" }.map { $0.candidate_count }, [0, 0])
    }

    func testSmartReplyActualWireMetadataAndLegacyUnknowns() throws {
        let upstream = try JSONDecoder().decode(ReplyGenerationEvidence.self, from: Data(#"{"generation_path":"generated_model","scorer":"claude","elapsed_ms":31,"tokens_known":false,"cost_known":false}"#.utf8))
        let smart = SuggestionProducerEvidence(family: "smart_reply", context: context(), path: "unknown", source: "assistant_turn", scorer: "smart_reply")
        smart.complete(candidateIDs: ["reply"], generation: upstream)
        let row = try XCTUnwrap(rows().last)
        XCTAssertEqual(row.generation_path, "generated_model")
        XCTAssertEqual(row.elapsed_ms, 31)
        XCTAssertFalse(row.cost_known ?? true)
        XCTAssertNil(row.cost_micros)
        XCTAssertNil(row.input_tokens)
        let legacy = SuggestionProducerEvidence(family: "smart_reply", context: context(), path: "unknown", source: "assistant_turn", scorer: "smart_reply")
        legacy.complete(candidateIDs: ["legacy"])
        XCTAssertEqual(rows().last?.generation_path, "unknown")
        XCTAssertNotNil(rows().last?.elapsed_ms)
        let empty = try JSONDecoder().decode(ReplyGenerationEvidence.self, from: Data("{}".utf8))
        XCTAssertEqual(empty.generationPath, "unknown")
        XCTAssertFalse(empty.costKnown)
    }

    func testSmartReplyActualRequestReceivesMetadataAndRefusesStaleResult() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("reply-fixture-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let executable = dir.appendingPathComponent("commandem-fixture")
        let input = dir.appendingPathComponent("input")
        let arguments = dir.appendingPathComponent("arguments")
        let firstInvocation = dir.appendingPathComponent("first-invocation")
        let secondInput = dir.appendingPathComponent("second-input")
        let secondArguments = dir.appendingPathComponent("second-arguments")
        let secondDelivered = dir.appendingPathComponent("second-delivered")
        let secondReleased = dir.appendingPathComponent("second-released")
        let secondEmitted = dir.appendingPathComponent("second-emitted")
        let release = dir.appendingPathComponent("release")
        let fuseExpired = dir.appendingPathComponent("barrier-expired")

        // Releasing and awaiting terminal telemetry precede tearDown's journal
        // removal, including setup/timeout/assertion failure paths.
        addTeardownBlock { @MainActor in
            do { try Data().write(to: release) }
            catch { XCTFail("could not release the owned reply fixture barrier: \(error)") }
            let eligible = Set(self.rows().filter {
                $0.suggestion_family == "smart_reply" && $0.stage == "eligible"
            }.compactMap(\.impression_id))
            var generated = Set(self.rows().filter {
                $0.suggestion_family == "smart_reply" && $0.stage == "generated"
            }.compactMap(\.impression_id))
            // LOAD-INDEPENDENT (2026-10-12): was a fixed ContinuousClock
            // deadline (5 real seconds), the same flaky-under-contention shape
            // HotPathEnvTests and GestureBindingSettingsTests' eventually()
            // hit -- a busy scheduler shrinks the number of real poll
            // attempts a wall-clock budget allows, instead of giving more.
            // 250 x 20ms matches the original 5s nominal budget on a quiet
            // machine while scaling up for real under load.
            for _ in 0..<250 {
                if eligible.isSubset(of: generated) { break }
                try? await Task.sleep(for: .milliseconds(20))
                generated = Set(self.rows().filter {
                    $0.suggestion_family == "smart_reply" && $0.stage == "generated"
                }.compactMap(\.impression_id))
            }
            XCTAssertTrue(eligible.isSubset(of: generated),
                          "owned reply captures must resolve before the journal is removed")
            try? FileManager.default.removeItem(at: dir)
        }

        let script = """
        #!/bin/sh
        set -eu
        invocation=first
        if ! /bin/mkdir '\(firstInvocation.path)' 2>/dev/null; then invocation=second; fi
        /usr/bin/printf '%s\\n' "$@" > '\(arguments.path)'
        /bin/cat > '\(input.path)'
        /bin/sleep 0.1
        if [ "$invocation" = second ]; then
            /bin/cp '\(arguments.path)' '\(secondArguments.path)'
            /bin/cp '\(input.path)' '\(secondInput.path)'
            /usr/bin/printf 'delivered\\n' > '\(secondDelivered.path)'
            attempts=0
            while [ ! -e '\(release.path)' ]; do
                if [ ! -d '\(dir.path)' ]; then exit 90; fi
                attempts=$((attempts + 1))
                if [ "$attempts" -ge 1000 ]; then
                    /usr/bin/printf 'expired\\n' > '\(fuseExpired.path)'
                    exit 91
                fi
                /bin/sleep 0.01
            done
            /usr/bin/printf 'released\\n' > '\(secondReleased.path)'
        fi
        /usr/bin/printf '%s\\n' '{"suggestions":[{"text":"Fixture reply"}],"generation":{"generation_path":"deterministic","elapsed_ms":41,"tokens_known":true,"cost_known":true,"input_tokens":0,"output_tokens":0,"cost_micros":0}}'
        if [ "$invocation" = second ]; then
            /usr/bin/printf 'emitted\\n' > '\(secondEmitted.path)'
        fi
        """
        try script.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)

        // LOAD-INDEPENDENT (2026-10-12): see the teardown block above -- same
        // ContinuousClock-deadline shape, same fix (bounded poll count
        // instead of a wall-clock span), matching the sibling eventually()
        // helpers elsewhere in this test suite.
        func waitFor(_ predicate: () -> Bool) async -> Bool {
            for _ in 0..<250 {
                if predicate() { return true }
                do { try await Task.sleep(for: .milliseconds(20)) }
                catch { return false }
            }
            return predicate()
        }
        func generatedRows(_ impressionID: String) -> [InteractionEventRecord] {
            rows().filter {
                $0.suggestion_family == "smart_reply" && $0.impression_id == impressionID
                    && $0.stage == "generated"
            }
        }

        let chat = CommandemChat()
        chat.setSmartReplyInputsForTesting(path: executable.path, project: "producer-fixture", assistant: "PRIVATE_ASSISTANT_CANARY")
        chat.requestSmartReplies()
        let firstID = try XCTUnwrap(rows().last(where: {
            $0.suggestion_family == "smart_reply" && $0.stage == "eligible"
        })?.impression_id)
        let firstCompleted = await waitFor { !generatedRows(firstID).isEmpty }
        XCTAssertTrue(firstCompleted, "first actual request must reach its exact terminal event")
        guard firstCompleted else { return }
        XCTAssertEqual(chat.smartReplies.first?.text, "Fixture reply")
        XCTAssertEqual(try String(contentsOf: input, encoding: .utf8), "PRIVATE_ASSISTANT_CANARY")
        XCTAssertEqual(try String(contentsOf: arguments, encoding: .utf8), "suggest\nproducer-fixture\n--reply\n--json\n-n\n3\n")
        XCTAssertEqual(rows().map(\.stage), ["eligible", "generated"])
        XCTAssertEqual(rows().last?.generation_path, "deterministic")
        XCTAssertEqual(rows().last?.elapsed_ms, 41)
        XCTAssertEqual(rows().last?.cost_micros, 0)
        XCTAssertFalse(try String(contentsOf: journal, encoding: .utf8).contains("PRIVATE_ASSISTANT_CANARY"))

        chat.requestSmartReplies()
        let secondID = try XCTUnwrap(rows().last(where: {
            $0.suggestion_family == "smart_reply" && $0.stage == "eligible"
        })?.impression_id)
        XCTAssertNotEqual(firstID, secondID)
        chat.clearSmartReplies()
        let secondWasDelivered = await waitFor {
            FileManager.default.fileExists(atPath: secondDelivered.path)
        }
        print("[SmartReplySyncProbe] phase=delivered delivered=\(secondWasDelivered) exactTerminalCount=\(generatedRows(secondID).count)")
        XCTAssertTrue(secondWasDelivered, "second actual child must receive argv and stdin")
        guard secondWasDelivered else { return }
        XCTAssertEqual(try String(contentsOf: secondInput, encoding: .utf8), "PRIVATE_ASSISTANT_CANARY")
        XCTAssertEqual(try String(contentsOf: secondArguments, encoding: .utf8), "suggest\nproducer-fixture\n--reply\n--json\n-n\n3\n")

        // The real child is delivered but cannot emit its result before release.
        // This hold discriminates eligibility from future capture completion.
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertFalse(FileManager.default.fileExists(atPath: release.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: secondReleased.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: secondEmitted.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: fuseExpired.path))
        print("[SmartReplySyncProbe] phase=held300ms delivered=\(secondWasDelivered) exactTerminalCount=\(generatedRows(secondID).count) releasePresent=\(FileManager.default.fileExists(atPath: release.path)) released=\(FileManager.default.fileExists(atPath: secondReleased.path)) emitted=\(FileManager.default.fileExists(atPath: secondEmitted.path)) repliesEmpty=\(chat.smartReplies.isEmpty)")
        XCTAssertEqual(rows().filter { $0.impression_id == secondID }.map(\.stage), ["eligible"])
        XCTAssertTrue(chat.smartReplies.isEmpty)

        try Data().write(to: release)
        let secondCompleted = await waitFor { !generatedRows(secondID).isEmpty }
        let observedTerminal = generatedRows(secondID).first
        let observedFailure = observedTerminal?.failure_class ?? "nil"
        let observedCandidates = observedTerminal?.candidate_count.map(String.init) ?? "nil"
        print("[SmartReplySyncProbe] phase=afterRelease completed=\(secondCompleted) exactTerminalCount=\(generatedRows(secondID).count) failureClass=\(observedFailure) candidateCount=\(observedCandidates) repliesEmpty=\(chat.smartReplies.isEmpty) released=\(FileManager.default.fileExists(atPath: secondReleased.path)) emitted=\(FileManager.default.fileExists(atPath: secondEmitted.path))")
        XCTAssertTrue(secondCompleted, "stale actual request must reach its exact terminal event after release")
        guard secondCompleted else { return }
        XCTAssertTrue(FileManager.default.fileExists(atPath: secondReleased.path))
        XCTAssertTrue(FileManager.default.fileExists(atPath: secondEmitted.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: fuseExpired.path))
        let terminal = try XCTUnwrap(generatedRows(secondID).first)
        XCTAssertEqual(generatedRows(secondID).count, 1)
        XCTAssertEqual(terminal.outcome, "failed")
        XCTAssertEqual(terminal.failure_class, "superseded")
        XCTAssertEqual(terminal.candidate_count, 0)
        XCTAssertTrue(chat.smartReplies.isEmpty)
        XCTAssertEqual(rows().last?.failure_class, "superseded")
        XCTAssertEqual(rows().last?.candidate_count, 0)
        XCTAssertEqual(rows().filter { $0.impression_id == secondID }.map(\.stage), ["eligible", "generated"])
        XCTAssertEqual(rows().map(\.stage), ["eligible", "generated", "eligible", "generated"])
        XCTAssertFalse(try String(contentsOf: journal, encoding: .utf8).contains("PRIVATE_ASSISTANT_CANARY"))
    }

    // Mission 600 "unify provider-neutral chat suggestions": SuggestionProducerEvidence
    // is the ONE code path every suggestion family routes through (model/effort,
    // prompt quality, matrix_context, transition, starter, generated_prompt, and
    // smart_reply all construct it with a SuggestionProducerContext.provider taken
    // from the active chat's agent -- see ChatComposerViews' `provider: chatAgent`).
    // This proves that path emits the EXACT SAME funnel shape for all four agents
    // commandem dispatches to, with no agent-specific branch silently dropping or
    // reshaping an event.
    func testSuggestionProducerEvidenceDrivesTheIdenticalFunnelForEveryAgent() throws {
        // Every agent's events share one journal (as they would across real
        // concurrent chats), so each iteration filters by this exact evidence's
        // impression id rather than by family alone -- the family is the same
        // ("model_effort") for all four, by design.
        for agent in ["claude", "codex", "gemini", "local"] {
            let agentContext = SuggestionProducerContext(
                project: "producer-fixture", provider: agent,
                account: "fixture-profile", model: "model-\(agent)", privacy: .standard)
            let evidence = SuggestionProducerEvidence.modelEffortEvidence(agentContext)
            XCTAssertNotNil(evidence.completeModel(
                .init(tier: "easy", score: 1, reason: "PRIVATE_REASON_CANARY",
                      modelHint: "haiku", effortHint: "low"),
                model: "opus", effort: "max"), "agent \(agent) must still produce a nudge")
            evidence.impressed()
            let chat = heldChat()
            chat.bindSuggestionSeed(try XCTUnwrap(evidence.insert(text: "PRIVATE_MODEL_DRAFT_CANARY_\(agent)")))
            chat.send("PRIVATE_MODEL_DRAFT_CANARY_\(agent) edited")
            let agentRows = rows().filter { $0.impression_id == evidence.id }
            XCTAssertEqual(agentRows.map(\.stage), ["eligible", "generated", "impressed", "inserted", "edited", "sent"],
                           "agent \(agent) must drive the exact same funnel shape as every other agent")
            XCTAssertTrue(agentRows.allSatisfy { $0.provider == agent },
                         "agent \(agent) rows carried the wrong provider: \(agentRows.map(\.provider))")
        }
        // Confirm none of the four were silently skipped (e.g. an early `return`
        // on an unrecognized provider string) and that provider identity never
        // collapsed into a shared/default value across agents.
        let modelEffortRows = rows().filter { $0.suggestion_family == "model_effort" }
        let distinctProviders = Set(modelEffortRows.compactMap(\.provider))
        XCTAssertEqual(distinctProviders, ["claude", "codex", "gemini", "local"])
        XCTAssertFalse(try String(contentsOf: journal, encoding: .utf8).contains("PRIVATE_MODEL_DRAFT_CANARY"))
    }

    func testStrictAndIncognitoProducerAndOutcomeWriteNothing() throws {
        for privacy in [PrivacyMode.strict, .incognito] {
            let evidence = SuggestionProducerEvidence.modelEffortEvidence(context(privacy))
            evidence.complete(candidateIDs: ["private"])
            evidence.impressed()
            let chat = heldChat(privacy: privacy)
            chat.bindSuggestionSeed(try XCTUnwrap(evidence.insert(text: "PRIVATE_RETENTION_CANARY")))
            chat.send("PRIVATE_RETENTION_CANARY edited")
        }
        XCTAssertTrue(rows().isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: journal.path))
    }

    func testActualRenderedImpressionWaitsAndCancelsOnRemoval() async throws {
        _ = NSApplication.shared
        let evidence = SuggestionProducerEvidence.modelEffortEvidence(context())
        evidence.complete(candidateIDs: ["visible"])
        let host = NSHostingView(rootView: AnyView(Text("fixture").suggestionImpression(evidence)))
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 300, height: 80),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.orderFront(nil)
        defer { window.close() }
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertFalse(rows().contains { $0.stage == "impressed" })
        host.rootView = AnyView(EmptyView())
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertFalse(rows().contains { $0.stage == "impressed" })
        host.rootView = AnyView(Text("fixture").suggestionImpression(evidence))
        try await Task.sleep(for: .milliseconds(550))
        XCTAssertEqual(rows().filter { $0.stage == "impressed" }.count, 1)
        let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: image)
        XCTAssertGreaterThan(image.pixelsWide, 0)
    }
}
