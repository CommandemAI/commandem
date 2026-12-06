import XCTest
@testable import CommandemMenuBar

/// A message starting with "/" is a slash command for the provider and is sent
/// bare, never wrapped in the Admiral address or the subagent delegation
/// prefix (2026-12-06: "/compact" in the Admiral tab reached claude as text).
@MainActor
final class SlashCommandBareWireTests: XCTestCase {
    private let admiralNS = "P\u{1}tab:7"
    private var priorNamespace: String?

    override func setUp() {
        super.setUp()
        priorNamespace = TestPrefsOverride.defaults.string(forKey: AdmiralTab.namespaceKey)
        TestPrefsOverride.defaults.set(admiralNS, forKey: AdmiralTab.namespaceKey)
    }

    override func tearDown() {
        if let priorNamespace { TestPrefsOverride.defaults.set(priorNamespace, forKey: AdmiralTab.namespaceKey) }
        else { TestPrefsOverride.defaults.removeObject(forKey: AdmiralTab.namespaceKey) }
        super.tearDown()
    }

    private func wire(typed: String, namespace: String) -> String {
        let text = AdmiralTab.addressed(typed, namespace: namespace)
        return CommanderSummon.outgoing(typed: text, agentName: AdmiralBranding.name)
    }

    func testCompactInTheAdmiralTabReachesTheWireBare() {
        XCTAssertEqual(wire(typed: "/compact", namespace: admiralNS), "/compact")
        XCTAssertEqual(wire(typed: "/compact keep the plan", namespace: admiralNS), "/compact keep the plan")
    }

    func testExplicitSummonOfASlashCommandIsBareToo() {
        XCTAssertEqual(CommanderSummon.outgoing(typed: "@Admiral /compact", agentName: "Admiral"), "/compact")
    }

    func testControlOrdinaryMessagesKeepTheirRouting() {
        XCTAssertEqual(AdmiralTab.addressed("status?", namespace: admiralNS), "@Admiral status?")
        XCTAssertTrue(wire(typed: "status?", namespace: admiralNS).hasPrefix("Use the "),
                      "an ordinary Admiral message is still delegated")
        XCTAssertEqual(wire(typed: "status?", namespace: "P\u{1}tab:8"), "status?")
    }
}
