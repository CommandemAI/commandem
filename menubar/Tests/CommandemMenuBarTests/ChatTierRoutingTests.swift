import XCTest
@testable import CommandemMenuBar

final class ChatTierRoutingTests: XCTestCase {
    func testEveryTierFloorAndSummon() {
        for model in ["super", "worker", "current"] {
            for floor in ["hard", "moderate", "off"] {
                for tier in ["trivial", "simple", "moderate", "hard", "unknown"] {
                    for summon in [false, true] {
                        let expected: String
                        if summon { expected = "super" }
                        else if model != "super" || floor == "off" { expected = model }
                        else if tier == "trivial" || tier == "simple" || (tier == "moderate" && floor == "hard") { expected = "worker" }
                        else { expected = "super" }
                        XCTAssertEqual(ChatTierRouting.decide(model: model, tier: tier, floor: floor,
                            draft: summon ? "please @super handle this" : "handle this"), expected,
                            "\(model)/\(tier)/\(floor)/\(summon)")
                    }
                }
            }
        }
        XCTAssertEqual(ChatTierRouting.decide(model: "super", tier: "simple", floor: "hard", draft: "@superfluous"), "worker")
        XCTAssertEqual(ChatTierRouting.decide(model: "super", tier: "simple", floor: "hard", draft: "@SUPER do this"), "super")
        XCTAssertEqual(ChatTierRouting.decide(model: "super", tier: "trivial", floor: "hard",
                                             draft: "@\(AgentIdentityPrefs.name) do this"), "super")
    }

    func testEscalationControlLine() {
        XCTAssertEqual(ChatTierRouting.escalationQuestion("ESCALATE: choose a design"), "choose a design")
        XCTAssertNil(ChatTierRouting.escalationQuestion("I mentioned ESCALATE: choose a design"))
        XCTAssertNil(ChatTierRouting.escalationQuestion("ESCALATE: "))
    }

    func testStructuredOptionReplyCarriesPriorUserTurnForClassification() {
        let assistant = """
        I can fix the classifier, add routing evidence, or do both.

        ```options
        Both
        Classifier only
        Evidence only
        ```
        """
        let input = ChatTierRouting.classificationInput(
            draft: "Both",
            assistant: assistant,
            priorUser: "Root cause the model-routing regression and add a durable evidence seam."
        )

        XCTAssertEqual(input.source, .structuredOption)
        XCTAssertEqual(input.draft, "Both")
        XCTAssertEqual(input.priorUser,
                       "Root cause the model-routing regression and add a durable evidence seam.")
    }

    func testOrdinaryShortReplyDoesNotInheritPriorTurn() {
        let input = ChatTierRouting.classificationInput(
            draft: "Both",
            assistant: "Would you like both approaches?",
            priorUser: "Root cause the model-routing regression."
        )

        XCTAssertEqual(input.source, .draft)
        XCTAssertNil(input.priorUser)
    }

    func testStructuredMultiOptionReplyRequiresOnlyDeclaredChoices() {
        let assistant = """
        ```options-multi
        Add tests
        Add instrumentation
        Update docs
        ```
        """
        XCTAssertEqual(ChatTierRouting.classificationInput(
            draft: "Add tests\nUpdate docs", assistant: assistant,
            priorUser: "Improve the complex router safely."
        ).source, .structuredOption)
        XCTAssertEqual(ChatTierRouting.classificationInput(
            draft: "Add tests\nDelete production", assistant: assistant,
            priorUser: "Improve the complex router safely."
        ).source, .draft)
    }

    func testContextTierCanOnlyRaiseDraftTier() {
        XCTAssertEqual(ChatTierRouting.effectiveTier(draft: "trivial", prior: "hard"), "hard")
        XCTAssertEqual(ChatTierRouting.effectiveTier(draft: "moderate", prior: "simple"), "moderate")
        XCTAssertEqual(ChatTierRouting.effectiveTier(draft: "unknown", prior: "hard"), "hard")
        XCTAssertEqual(ChatTierRouting.effectiveTier(draft: "trivial", prior: "unknown"), "unknown")
    }

    @MainActor
    func testChatBindsLatestAssistantOptionsToTheirPrecedingUserTurn() {
        let chat = CommandemChat()
        chat.messages = [
            .init(role: "user", text: "Root cause the model-routing regression."),
            .init(role: "assistant", text: """
                Choose a scope.
                ```options
                Both
                Instrument only
                ```
                """)
        ]

        let input = chat.tierClassificationInput(for: "Both")
        XCTAssertEqual(input.source, .structuredOption)
        XCTAssertEqual(input.priorUser, "Root cause the model-routing regression.")
    }

    func testModelLabelPrefersModelOverAgentAndCapitalizes() {
        XCTAssertEqual(ChatTierRouting.modelLabel(agent: "claude", model: "sonnet"), "Sonnet")
        XCTAssertEqual(ChatTierRouting.modelLabel(agent: "claude", model: "opus"), "Opus")
        XCTAssertEqual(ChatTierRouting.modelLabel(agent: "codex", model: "default"), "Codex")
        XCTAssertEqual(ChatTierRouting.modelLabel(agent: "apple", model: ""), "Apple")
    }

    func testTierLabel() {
        XCTAssertEqual(ChatTierRouting.tierLabel("trivial"), "trivial request")
        XCTAssertEqual(ChatTierRouting.tierLabel("simple"), "simple request")
        XCTAssertEqual(ChatTierRouting.tierLabel("moderate"), "moderate request")
        XCTAssertEqual(ChatTierRouting.tierLabel("hard"), "request")
        XCTAssertEqual(ChatTierRouting.tierLabel("unknown"), "request")
    }

    func testSoakHomeWidgetsWrittenBeforeSections() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("settings.toml")
        try "home_widgets = \"old\"\n[roles]\nsuper_floor = \"off\"\n".write(to: file, atomically: true, encoding: .utf8)
        try LiveSoak.writeHomeWidgets("inbox,spend,stalled", support: dir)
        let text = try String(contentsOf: file, encoding: .utf8)
        XCTAssertTrue(text.hasPrefix("home_widgets = \"inbox,spend,stalled\"\n"))
        XCTAssertTrue(text.contains("[roles]\nsuper_floor = \"off\""))
        XCTAssertFalse(text.contains("\"old\""))
    }
}
