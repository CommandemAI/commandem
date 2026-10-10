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
        defer { try? FileManager.default.removeItem(at: dir) }
        let executable = dir.appendingPathComponent("commandem-fixture")
        let input = dir.appendingPathComponent("input")
        let arguments = dir.appendingPathComponent("arguments")
        let script = """
        #!/bin/sh
        /usr/bin/printf '%s\\n' "$@" > '\(arguments.path)'
        /bin/cat > '\(input.path)'
        /bin/sleep 0.1
        /usr/bin/printf '%s\\n' '{"suggestions":[{"text":"Fixture reply"}],"generation":{"generation_path":"deterministic","elapsed_ms":41,"tokens_known":true,"cost_known":true,"input_tokens":0,"output_tokens":0,"cost_micros":0}}'
        """
        try script.write(to: executable, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let chat = CommandemChat()
        chat.setSmartReplyInputsForTesting(path: executable.path, project: "producer-fixture", assistant: "PRIVATE_ASSISTANT_CANARY")
        chat.requestSmartReplies()
        for _ in 0..<40 {
            if !chat.generatingReplies { break }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTAssertEqual(chat.smartReplies.first?.text, "Fixture reply")
        XCTAssertEqual(try String(contentsOf: input, encoding: .utf8), "PRIVATE_ASSISTANT_CANARY")
        XCTAssertEqual(try String(contentsOf: arguments, encoding: .utf8), "suggest\nproducer-fixture\n--reply\n--json\n-n\n3\n")
        XCTAssertEqual(rows().map(\.stage), ["eligible", "generated"])
        XCTAssertEqual(rows().last?.generation_path, "deterministic")
        XCTAssertEqual(rows().last?.elapsed_ms, 41)
        XCTAssertEqual(rows().last?.cost_micros, 0)
        XCTAssertFalse(try String(contentsOf: journal, encoding: .utf8).contains("PRIVATE_ASSISTANT_CANARY"))
        chat.requestSmartReplies()
        chat.clearSmartReplies()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertTrue(chat.smartReplies.isEmpty)
        XCTAssertEqual(rows().last?.failure_class, "superseded")
        XCTAssertEqual(rows().last?.candidate_count, 0)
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
