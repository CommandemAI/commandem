import XCTest
@testable import CommandemMenuBar

/// Owner feedback 2026-12-07: a tab captioned (owner request) says nothing. A lane's
/// tab shows its role and @name, shortens to the @name or role alone when
/// cramped, and keeps the full role and @name in the tooltip and AX label.
final class ChatTabIdentityCaptionTests: XCTestCase {
    private func item(role: String? = nil, handle: String? = nil, custom: Bool = false,
                      file: Bool = false) -> ChatTabStrip.Item {
        var item = ChatTabStrip.items(
            ids: [0, 1], agent: { _ in "claude" }, busy: { _ in false },
            modelLabel: { _ in "claude-opus-5-5" },
            name: { $0 == 0 && custom ? .custom("My caption") : .automatic },
            roleID: { _ in role }, handle: { _ in handle })[0]
        if file { item.filePath = "docs/a.md" }
        return item
    }

    func testIdentityBuilderCases() {
        XCTAssertEqual(ChatTabShortLabel.identity(roleTitle: "Orchestrator", handle: "commandem-coord")?.full,
                       "Orchestrator @commandem-coord")
        XCTAssertEqual(ChatTabShortLabel.identity(roleTitle: nil, handle: "commandem-coord")?.full, "@commandem-coord")
        XCTAssertEqual(ChatTabShortLabel.identity(roleTitle: "Reviewer", handle: nil)?.full, "Reviewer")
        XCTAssertEqual(ChatTabShortLabel.identity(roleTitle: "Reviewer", handle: "@rev")?.full, "Reviewer @rev",
                       "a leading @ is never doubled")
        XCTAssertNil(ChatTabShortLabel.identity(roleTitle: nil, handle: nil))
        XCTAssertNil(ChatTabShortLabel.identity(roleTitle: "  ", handle: ""))
    }

    func testCompactIsHandleThenRoleAndCaptionIsCapped() throws {
        let both = try XCTUnwrap(ChatTabShortLabel.identity(roleTitle: "Orchestrator", handle: "commandem-coord"))
        XCTAssertEqual(both.compact, "@commandem-coord")
        XCTAssertEqual(try XCTUnwrap(ChatTabShortLabel.identity(roleTitle: "Tester", handle: nil)).compact, "Tester")
        let long = try XCTUnwrap(ChatTabShortLabel.identity(roleTitle: "Researcher", handle: String(repeating: "a", count: 48)))
        XCTAssertLessThanOrEqual(long.caption.count, 40)
        XCTAssertLessThanOrEqual(long.compact.count, 28)
        XCTAssertTrue(long.full.hasSuffix(String(repeating: "a", count: 48)), "the tooltip form is never cut")
    }

    func testRoleAndHandleCaptionTooltipAndAccessibility() {
        let i = item(role: "orchestrator", handle: "commandem-coord")
        XCTAssertEqual(i.displayTitle, "Orchestrator @commandem-coord")
        XCTAssertEqual(i.narrowTitle, "@commandem-coord")
        XCTAssertEqual(i.brandTitle, "Claude Opus")
        XCTAssertTrue(i.helpText.hasPrefix("Orchestrator @commandem-coord\n"))
        XCTAssertTrue(i.accessibilityText.hasPrefix("Orchestrator @commandem-coord\n"))
    }

    func testHandleOnlyAndRoleOnly() {
        let named = item(handle: "side")
        XCTAssertEqual(named.displayTitle, "@side")
        XCTAssertEqual(named.narrowTitle, "@side")
        let roled = item(role: "reviewer")
        XCTAssertEqual(roled.displayTitle, "Reviewer")
        XCTAssertEqual(roled.narrowTitle, "Reviewer")
        XCTAssertEqual(roled.brandTitle, "Claude Opus")
    }

    func testNeitherFallsBackAsBefore() {
        let plain = item()
        XCTAssertEqual(plain.displayTitle, "Claude Opus")
        XCTAssertEqual(plain.narrowTitle, "Opus")
        XCTAssertNil(plain.brandTitle)
        XCTAssertFalse(plain.helpText.hasPrefix("@"))
    }

    func testCrampedWidthsNeverExceedTheirBudgets() {
        let i = item(role: "researcher", handle: String(repeating: "x", count: 40))
        XCTAssertLessThanOrEqual(i.displayTitle.count, 40)
        XCTAssertLessThanOrEqual(i.narrowTitle?.count ?? 0, 28)
        XCTAssertTrue(i.helpText.hasPrefix("Researcher @" + String(repeating: "x", count: 40)))
    }

    func testOwnerCaptionKeepsItsTextButTooltipNamesTheLane() {
        let i = item(role: "developer", handle: "build-1", custom: true)
        XCTAssertEqual(i.displayTitle, "My caption")
        XCTAssertTrue(i.helpText.hasPrefix("Developer @build-1\n"))
    }

    func testFileTabIsUnaffected() {
        let i = item(role: "developer", handle: "build-1", file: true)
        XCTAssertNil(i.identity)
        XCTAssertEqual(i.helpText, "docs/a.md")
    }

    func testHandleCacheServesFromMemoryAndDropsStaleNames() {
        let cache = ChatTabHandleCache()
        let key = ChatTabHandleCache.Key(project: "P", preferenceKey: "k")
        XCTAssertNil(cache.handle(for: key))
        cache.set("coord", for: key)
        XCTAssertEqual(cache.handle(for: key), "coord")
        cache.replace(with: [:])
        XCTAssertNil(cache.handle(for: key), "an unreadable registry leaves no stale name")
    }
}
