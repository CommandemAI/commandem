import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AgentIconTests: XCTestCase {
    func testEveryNamedAgentHasItsOwnPresentationIdentity() {
        XCTAssertEqual(AgentIconKind.resolve("claude"), .claude)
        XCTAssertEqual(AgentIconKind.resolve("codex"), .codex)
        XCTAssertEqual(AgentIconKind.resolve("gemini"), .gemini)
        XCTAssertEqual(AgentIconKind.resolve("antigravity"), .antigravity)
        XCTAssertEqual(AgentIconKind.resolve("copilot"), .copilot)
        XCTAssertEqual(AgentIconKind.copilot.monogram, "CP")
        XCTAssertEqual(AgentIconKind.copilot.displayName, "GitHub Copilot")
        XCTAssertEqual(AgentIconKind.resolve("local"), .local)
        XCTAssertEqual(AgentIconKind.resolve("grok"), .grok)
    }

    func testKnownACPVendorAndUnknownAdapterHaveHonestDistinctFallbacks() {
        XCTAssertEqual(AgentIconKind.resolve("acp:claude"), .claude)
        XCTAssertEqual(AgentIconKind.resolve("acp:codex"), .codex)
        XCTAssertEqual(AgentIconKind.resolve("acp:gemini"), .gemini)
        XCTAssertEqual(AgentIconKind.resolve("acp:copilot"), .copilot)
        XCTAssertEqual(AgentIconKind.resolve("acp:future-adapter"), .acp)
        XCTAssertEqual(AgentIconKind.resolve("acp:claude --other"), .acp)
        XCTAssertEqual(AgentIconKind.resolve("not-a-provider"), .unknown)
        XCTAssertEqual(AgentIconKind.resolve("LOCAL"), .local)
        XCTAssertEqual(AgentIconKind.resolve(String(repeating: "x", count: 10000)), .unknown)
    }

    func testPhysicalIdentifierBudgetRejectsHugeSingleGraphemeBeforeCaseFolding() {
        let combining = "a" + String(repeating: "\u{0301}", count: 10000)
        XCTAssertEqual(combining.count, 1, "Character count is deliberately not a byte budget")
        XCTAssertEqual(AgentIconKind.resolve(combining), .unknown)
        XCTAssertEqual(AgentIconKind.resolve("acp:" + combining), .unknown)
        XCTAssertEqual(AgentIconKind.resolve(String(repeating: "x", count: 96)), .unknown)
        XCTAssertEqual(AgentIconKind.resolve("acp:" + String(repeating: "x", count: 92)), .acp)
        XCTAssertEqual(AgentIconKind.resolve("acp:" + String(repeating: "x", count: 93)), .unknown)
        XCTAssertEqual(AgentIconKind.resolve("CODEX"), .codex)
    }

    func testOriginalSelectedOutlineFillRulesArePreserved() {
        XCTAssertEqual(AgentIconKind.codex.fillRule, .evenOdd)
        for kind in AgentIconKind.allCases where kind != .codex {
            XCTAssertEqual(kind.fillRule, .winding)
        }
    }

    func testAllPresentationIdentitiesHaveBoundedFallbackMonograms() {
        for kind in AgentIconKind.allCases {
            XCTAssertFalse(kind.monogram.isEmpty)
            XCTAssertLessThanOrEqual(kind.monogram.count, 2)
            XCTAssertFalse(kind.displayName.isEmpty)
        }
    }

    func testTemplateImagesAreFiniteCachedAndHaveRenderableRepresentations() {
        for kind in AgentIconKind.allCases {
            let first = AgentIconImages.image(for: kind)
            let second = AgentIconImages.image(for: kind)
            XCTAssertTrue(first === second, "Repeated rows share the same fixed image")
            XCTAssertTrue(first.isTemplate, "Inherited theme tint must remain available")
            XCTAssertEqual(first.size, NSSize(width: 16, height: 16))
            XCTAssertNotNil(first.tiffRepresentation, "A mark or monogram must draw")
        }
    }

    func testDifferentVendorImagesRemainDistinct() {
        let keys: [AgentIconKind] = [.claude, .codex, .gemini, .antigravity, .grok]
        let data = keys.compactMap { AgentIconImages.image(for: $0).tiffRepresentation }
        XCTAssertEqual(data.count, keys.count)
        XCTAssertEqual(Set(data).count, keys.count, "Vendor marks must not collapse to one placeholder")
    }
}
