import XCTest
@testable import CommandemMenuBar

/// Pure rules behind the authorship a turn line carries. The wire itself is
/// covered by ChatPrivacyOwnerProvenanceTests against a recording fake proxy.
@MainActor
final class ChatPrivacyAuthorshipTests: XCTestCase {
    override func setUp() {
        super.setUp()
        ComposerDraftProvenance.resetForTesting()
    }

    func testForTurnOnlyKeepsOrWeakensADeclaration() {
        for declared in ChatPrivacyAuthorship.allCases {
            XCTAssertEqual(ChatPrivacyAuthorship.forTurn(declared: declared, auto: true, automaticReason: nil), .automatic)
            for reason in [ChatAutomaticReason.idleContinue, .quotaResume, .contextRetry, .reconnect,
                           .restoredMessage, .providerRetry, .routedMessage, .deferredMessage] {
                XCTAssertEqual(ChatPrivacyAuthorship.forTurn(declared: declared, auto: false, automaticReason: reason),
                               .automatic, "\(declared) with \(reason)")
            }
            let note = ChatPrivacyAuthorship.forTurn(declared: declared, auto: false, automaticReason: .operatorNote)
            XCTAssertEqual(note, declared == .automatic ? .automatic : .relayed)
            let plain = ChatPrivacyAuthorship.forTurn(declared: declared, auto: false, automaticReason: nil)
            XCTAssertEqual(plain, declared == .agent ? .unknown : declared)
            XCTAssertNotEqual(plain, .agent)
        }
        XCTAssertEqual(ChatPrivacyAuthorship.ownerComposed.resent, .ownerRelayed)
        for other in ChatPrivacyAuthorship.allCases where other != .ownerComposed {
            XCTAssertEqual(other.resent, other)
        }
    }

    func testOnlyTypedDraftIsOwnerComposed() {
        let key = "synthetic-pane"
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "anything"), .ownerRelayed,
                       "a composer this type has never seen typing in is not owner-composed")
        ComposerDraftProvenance.typed(key: key, text: "hel", previous: "")
        ComposerDraftProvenance.typed(key: key, text: "hello", previous: "hel")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "hello"), .ownerComposed)
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: "another-pane", draft: "hello"), .ownerRelayed)
    }

    func testAnAppWriteMakesTheDraftRelayedUntilTheComposerIsEmptyAgain() {
        let key = "synthetic-pane"
        ComposerDraftProvenance.typed(key: key, text: "mine", previous: "")
        // An app action replaced the draft (a tee, a snippet, a quote, voice).
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "mine\n\nteed by an agent"), .ownerRelayed)
        // The owner then typed after it: still relayed.
        ComposerDraftProvenance.typed(key: key, text: "mine\n\nteed by an agent, edited",
                                      previous: "mine\n\nteed by an agent")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "mine\n\nteed by an agent, edited"),
                       .ownerRelayed)
        // Sent and cleared, then typed fresh: composed again.
        ComposerDraftProvenance.cleared(key: key)
        ComposerDraftProvenance.typed(key: key, text: "fresh", previous: "")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "fresh"), .ownerComposed)
    }

    func testADraftRestoredOnATabSwitchKeepsItsVerdictButARelaunchDoesNot() {
        let key = "synthetic-pane"
        ComposerDraftProvenance.typed(key: key, text: "half a thought", previous: "")
        // Tab switch: the pane reloads the same text; the owner keeps typing.
        ComposerDraftProvenance.typed(key: key, text: "half a thought, finished", previous: "half a thought")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "half a thought, finished"), .ownerComposed)
        // Relaunch: nothing is remembered; the restored draft is not typed here.
        ComposerDraftProvenance.resetForTesting()
        ComposerDraftProvenance.typed(key: key, text: "half a thought, finished!", previous: "half a thought, finished")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: "half a thought, finished!"), .ownerRelayed)
    }

    /// Every chat send outside CommandemChat.swift states its authorship, so a
    /// new call site is classified when it is written rather than silently
    /// falling to unknown. Debug probes are the listed exceptions.
    func testEveryExternalSendSiteStatesItsAuthorship() throws {
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<3 { root.deleteLastPathComponent() }
        let sources = root.appendingPathComponent("Sources/CommandemMenuBar")
        let exempt: Set<String> = ["CommandemChat.swift", "SeededDemoSimulationProbe.swift"]
        let pattern = try NSRegularExpression(pattern: #"\bchats?(\[[^\]]+\])?\.send\("#)
        var unstated: [String] = []
        for name in try FileManager.default.contentsOfDirectory(atPath: sources.path).sorted()
        where name.hasSuffix(".swift") && !exempt.contains(name) {
            let text = try String(contentsOf: sources.appendingPathComponent(name), encoding: .utf8)
            for (index, line) in text.components(separatedBy: "\n").enumerated() {
                let trimmed = line.trimmingCharacters(in: .whitespaces)
                guard !trimmed.hasPrefix("//"),
                      pattern.firstMatch(in: line, range: NSRange(line.startIndex..., in: line)) != nil,
                      !line.contains("authorship:") else { continue }
                unstated.append("\(name):\(index + 1)")
            }
        }
        XCTAssertEqual(unstated, [], "chat.send call sites must pass authorship:")
    }
}
