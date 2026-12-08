import XCTest
@testable import CommandemMenuBar

/// FUTURE policy controls for the grouped resolver, never the untreated baseline.
final class ChatTabShortLabelPolicyTests: XCTestCase {
    func testAutomaticAgentsKeepIDsAndOrderAndLocalNamesItsModel() {
        let inputs: [ChatTabShortLabel.Input] = [
            .init(id: 17, agent: "codex", agentLabel: "Codex", modelLabel: "GPT-6.1 Sol"),
            .init(id: 0, agent: "claude", agentLabel: "Claude", modelLabel: "Opus 5.5"),
            .init(id: 91, agent: "local", agentLabel: "Local", modelLabel: "qwen:30b")
        ]
        let result = ChatTabShortLabel.resolution(for: inputs)
        XCTAssertEqual(result.labels.map(\.id), inputs.map(\.id))
        XCTAssertEqual(result.labels.map(\.caption), ["Codex Sol", "Claude Opus", "Qwen"])
        XCTAssertEqual(result.metrics.inputVisits, inputs.count * 2)
    }

    func testDistinctModelsOfOneAgentCaptionTheirOwnNames() {
        let result = ChatTabShortLabel.labels(for: [
            .init(id: 4, agent: "codex", agentLabel: "Codex", modelLabel: "GPT-6.1 Sol"),
            .init(id: 8, agent: "codex", agentLabel: "Codex", modelLabel: "GPT-6.1 Terra")
        ])
        XCTAssertEqual(result.map(\.caption), ["Codex Sol", "Codex Terra"])
        XCTAssertEqual(result.map(\.id), [4, 8])
    }

    func testSharedVersionKeepsEachFamily() {
        let result = ChatTabShortLabel.labels(for: [
            .init(id: 1, agent: "claude", agentLabel: "Claude", modelLabel: "Opus 5.5"),
            .init(id: 2, agent: "claude", agentLabel: "Claude", modelLabel: "Sonnet 5.5")
        ])
        XCTAssertEqual(result.map(\.caption), ["Claude Opus", "Claude Sonnet"])
    }

    func testIdenticalModelUsesDisplayOrderOrdinalsWithoutChangingIDs() {
        let inputs: [ChatTabShortLabel.Input] = [
            .init(id: 8, agent: "codex", agentLabel: "Codex", modelLabel: "Sol"),
            .init(id: 0, agent: "codex", agentLabel: "Codex", modelLabel: "Sol"),
            .init(id: 19, agent: "codex", agentLabel: "Codex", modelLabel: "Sol")
        ]
        let first = ChatTabShortLabel.labels(for: inputs)
        XCTAssertEqual(first.map(\.id), [8, 0, 19])
        XCTAssertEqual(first.map(\.caption), ["Codex Sol", "Codex Sol 2", "Codex Sol 3"])
        let reordered = [inputs[2], inputs[0], inputs[1]]
        let second = ChatTabShortLabel.labels(for: reordered)
        XCTAssertEqual(second.map(\.id), [19, 8, 0])
        XCTAssertEqual(second.map(\.caption), ["Codex Sol", "Codex Sol 2", "Codex Sol 3"])
    }

    func testCustomAgentNameIsExplicitAndCustomOrdinalsAreReserved() {
        let inputs: [ChatTabShortLabel.Input] = [
            .init(id: 4, agent: "codex", agentLabel: "Codex", name: .custom("Codex"), modelLabel: "Sol"),
            .init(id: 6, agent: "codex", agentLabel: "Codex", name: .custom("Codex 2")),
            .init(id: 7, agent: "codex", agentLabel: "Codex", name: .custom("Codex 3")),
            .init(id: 9, agent: "codex", agentLabel: "Codex", modelLabel: "Terra")
        ]
        XCTAssertEqual(ChatTabShortLabel.labels(for: inputs).map(\.caption),
                       ["Codex", "Codex 2", "Codex 3", "Codex Terra"])
        XCTAssertEqual(inputs[0].name, .custom("Codex"))
    }

    func testUnicodeCustomNameKeepsItsOriginalCodeUnitsAndGraphemes() {
        for unicode in ["e\u{301}", "é", "👩‍💻", "👨‍👩‍👧‍👦"] {
            let raw = "  Docs " + unicode + "  "
            let input = ChatTabShortLabel.Input(id: 42, agent: "codex", agentLabel: "Codex", name: .custom(raw))
            let result = ChatTabShortLabel.labels(for: [input])
            XCTAssertEqual(Array(result[0].caption.utf8), Array(("Docs " + unicode).utf8))
            guard case let .custom(stored) = input.name else { return XCTFail("Custom provenance changed") }
            XCTAssertEqual(Array(stored.utf8), Array(raw.utf8))
            XCTAssertEqual(result[0].id, 42)
        }
    }

    func testFileAndLegacyExplicitTitleBudgetsRemainGraphemeSafe() {
        let character = "e\u{301}"
        let title = String(repeating: character, count: 21)
        XCTAssertEqual(ChatTabShortLabel.legacyCaption(title), String(repeating: character, count: 19) + "…")
        let filename = String(repeating: character, count: 18) + ".md"
        XCTAssertEqual(ChatTabShortLabel.legacyCaption(filename, isFile: true),
                       String(repeating: character, count: 12) + "…" + String(repeating: character, count: 4) + ".md")
    }

    func testLargeDuplicateGroupHasLinearMeasuredVisits() {
        let count = 800
        let inputs = (0..<count).map {
            ChatTabShortLabel.Input(id: $0 * 3, agent: "codex", agentLabel: "Codex", modelLabel: "Sol")
        }
        let result = ChatTabShortLabel.resolution(for: inputs)
        XCTAssertEqual(result.labels.map(\.id), inputs.map(\.id))
        XCTAssertEqual(Set(result.labels.map(\.caption)).count, count)
        XCTAssertEqual(result.labels.first?.caption, "Codex Sol")
        XCTAssertEqual(result.labels.last?.caption, "Codex Sol 800")
        XCTAssertEqual(result.metrics.inputVisits, count * 2)
        XCTAssertLessThanOrEqual(result.metrics.tokenVisits, count * 2)
        XCTAssertLessThanOrEqual(result.metrics.ordinalCandidatesExamined, count * 2)
        XCTAssertLessThanOrEqual(result.metrics.ordinalPoolVisits, count * String(Int.max).count)
    }

    func testDifferentLongBasesShareOrdinalPrefixCursors() {
        let count = 500
        let prefix = String(repeating: "A", count: 18)
        var inputs: [ChatTabShortLabel.Input] = []
        for i in 0..<count {
            let first = String(UnicodeScalar(65 + i / 26)!)
            let second = String(UnicodeScalar(65 + i % 26)!)
            let base = prefix + first + second
            inputs.append(.init(id: i, agent: "custom", agentLabel: "Custom", name: .custom(base)))
            inputs.append(.init(id: 10_000 + i, agent: "agent-" + String(i), agentLabel: base))
        }
        for number in 2...(count + 1) {
            let digits = String(number)
            let reserved = String(prefix.prefix(20 - 1 - digits.count)) + " " + digits
            inputs.append(.init(id: 20_000 + number, agent: "custom", agentLabel: "Custom", name: .custom(reserved)))
        }
        let result = ChatTabShortLabel.resolution(for: inputs)
        XCTAssertEqual(result.labels.map(\.id), inputs.map(\.id))
        XCTAssertEqual(Set(result.labels.map(\.caption)).count, inputs.count)
        XCTAssertTrue(result.labels.allSatisfy { $0.caption.count <= 20 })
        XCTAssertEqual(result.metrics.inputVisits, inputs.count * 2)
        XCTAssertLessThanOrEqual(result.metrics.ordinalCandidatesExamined, inputs.count * 2,
                                 "Distinct bases with identical truncated prefixes must not restart scans")
        XCTAssertLessThanOrEqual(result.metrics.ordinalPoolVisits, inputs.count * String(Int.max).count)
    }

    func testHugeModelInspectionIsBoundedAndCustomModelIsNotParsed() {
        let huge = "a" + String(repeating: "\u{301}", count: 8192)
        let result = ChatTabShortLabel.resolution(for: [
            .init(id: 1, agent: "local", agentLabel: "Local", modelLabel: huge),
            .init(id: 2, agent: "local", agentLabel: "Local", modelLabel: huge),
            .init(id: 3, agent: "local", agentLabel: "Local", name: .custom("Draft"), modelLabel: huge)
        ])
        XCTAssertEqual(result.labels.map(\.caption), ["Local (no model)", "Local (no model) 2", "Draft"])
        XCTAssertEqual(result.metrics.modelUTF16UnitsInspected, 129 * 2)
        XCTAssertEqual(result.metrics.tokenVisits, 0)
    }

    /// Trigger: owner screenshot 2026-12-07 -- a Grok tab read "Grok Build
    /// (experim...". The no-model fallback used the raw agent label, whose
    /// "(experimental)" tail belongs to Settings and the picker, not the tab.
    func testGrokWithoutModelCaptionsAsBrandOnly() {
        let result = ChatTabShortLabel.labels(for: [
            .init(id: 1, agent: "grok", agentLabel: "Grok Build (experimental)"),
            .init(id: 2, agent: "grok", agentLabel: "Grok Build (experimental)", modelLabel: "default")
        ])
        XCTAssertEqual(result.map(\.caption), ["Grok", "Grok 2"])
    }
}
