import XCTest
@testable import CommandemMenuBar

// Asserts ChatRefusalDetector matches contract/refusal_markers.json -- the
// same fixture internal/agents/refusal.go asserts. A refusal takes the
// recovery-banner path and an ordinary error takes the red-row-with-Reconnect
// path, so a drift between the two sides strands the user on one of them.
final class ChatRefusalDetectorTests: XCTestCase {
    private struct Fixture: Decodable {
        struct Samples: Decodable {
            let refusal: [String]
            let ordinary: [String]
        }
        let markers: [String]
        let samples: Samples
    }

    private func loadFixture() throws -> Fixture {
        // #filePath is <repo>/menubar/Tests/CommandemMenuBarTests/<this>.
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/refusal_markers.json")
        return try JSONDecoder().decode(Fixture.self, from: Data(contentsOf: url))
    }

    func testMarkersMatchContract() throws {
        let f = try loadFixture()
        XCTAssertEqual(ChatRefusalDetector.markers, f.markers,
                       "ChatRefusalDetector drifted from contract/refusal_markers.json")
    }

    func testContractSamplesClassify() throws {
        let f = try loadFixture()
        for s in f.samples.refusal {
            XCTAssertTrue(ChatRefusalDetector.isUsagePolicyRefusal(s),
                          "should be detected as a refusal: \(s)")
        }
        for s in f.samples.ordinary {
            XCTAssertFalse(ChatRefusalDetector.isUsagePolicyRefusal(s),
                           "should NOT be a refusal: \(s)")
        }
        XCTAssertFalse(ChatRefusalDetector.isUsagePolicyRefusal(""))
    }

    // The banner only offers "retry without carried context" when something
    // was actually carried -- an action that changes nothing is a dead end
    // wearing a button.
    func testRecoveryOfferedOnlyWhenContextWasCarried() {
        let seeded = CommandemChat.FlaggedTurn(
            text: "q", reason: "refusal", seedInjected: true)
        XCTAssertTrue(seeded.hasCarriedContext)

        let resumed = CommandemChat.FlaggedTurn(
            text: "q", reason: "refusal", resumedSession: "sess-1")
        XCTAssertTrue(resumed.hasCarriedContext)

        let clean = CommandemChat.FlaggedTurn(text: "q", reason: "refusal")
        XCTAssertFalse(clean.hasCarriedContext,
                       "a fresh, seedless turn must not claim carried context")

        let emptyResume = CommandemChat.FlaggedTurn(
            text: "q", reason: "refusal", resumedSession: "")
        XCTAssertFalse(emptyResume.hasCarriedContext)
    }
}
