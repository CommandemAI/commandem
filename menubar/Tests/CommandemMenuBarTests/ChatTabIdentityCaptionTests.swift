import XCTest
@testable import CommandemMenuBar

/// Owner feedback 2026-12-07: a tab captioned (owner request) says nothing. Owner
/// decision 2026-12-08: the caption shows the lane's WORKING role (Admiral,
/// Coordinator, ...) and @name; the persona role (Orchestrator, Reviewer) is a
/// different thing and appears only in the tooltip as "Persona: ...".
final class ChatTabIdentityCaptionTests: XCTestCase {
    private func item(role: String? = nil, lane: OperationalLaneRole? = nil, handle: String? = nil,
                      custom: Bool = false, file: Bool = false) -> ChatTabStrip.Item {
        var item = ChatTabStrip.items(
            ids: [0, 1], agent: { _ in "claude" }, busy: { _ in false },
            modelLabel: { _ in "claude-opus-5-5" },
            name: { $0 == 0 && custom ? .custom("My caption") : .automatic },
            roleID: { _ in role }, laneRole: { _ in lane }, handle: { _ in handle })[0]
        if file { item.filePath = "docs/a.md" }
        return item
    }

    private func id(_ w: OperationalLaneRole?, _ p: String?, _ h: String?) -> ChatTabShortLabel.Identity? {
        ChatTabShortLabel.identity(workingRole: w, personaTitle: p, handle: h)
    }

    func testIdentityBuilderCases() {
        XCTAssertEqual(id(.coordinator, "Orchestrator", "commandem-coord")?.caption, "Coordinator commandem-coord")
        XCTAssertEqual(id(.coordinator, "Orchestrator", "commandem-coord")?.detail,
                       "Coordinator @commandem-coord\nPersona: Orchestrator")
        XCTAssertEqual(id(nil, nil, "commandem-coord")?.caption, "commandem-coord")
        XCTAssertEqual(id(.admiral, nil, "@adm")?.caption, "Admiral adm", "a leading @ is dropped from the title")
        XCTAssertEqual(id(.admiral, nil, "@adm")?.detail, "Admiral @adm", "the tooltip keeps one @")
        XCTAssertNil(id(nil, "Reviewer", nil)?.caption, "a persona alone never becomes the caption")
        XCTAssertEqual(id(nil, "Reviewer", nil)?.detail, "Persona: Reviewer")
        XCTAssertNil(id(nil, nil, nil))
        XCTAssertNil(id(nil, "  ", ""))
    }

    func testEveryWorkingRoleHasATitle() {
        for role in OperationalLaneRole.allCases { XCTAssertFalse(role.title.isEmpty) }
        XCTAssertEqual(OperationalLaneRole.squadronLead.title, "Squadron lead")
    }

    @MainActor func testLaneRoleDecision() {
        XCTAssertEqual(AdmiralTab.laneRole(namespace: "P", personaRole: "orchestrator"), .coordinator)
        XCTAssertNil(AdmiralTab.laneRole(namespace: "P", personaRole: "reviewer"))
        XCTAssertNil(AdmiralTab.laneRole(namespace: "P", personaRole: nil))
    }

    func testCompactIsHandleThenRoleAndCaptionIsCapped() throws {
        XCTAssertEqual(try XCTUnwrap(id(.coordinator, nil, "commandem-coord")).compact, "commandem-coord")
        XCTAssertEqual(try XCTUnwrap(id(.testLane, nil, nil)).compact, "Test lane")
        let long = try XCTUnwrap(id(.squadronLead, "Researcher", String(repeating: "a", count: 48)))
        XCTAssertLessThanOrEqual(long.caption?.count ?? 0, 40)
        XCTAssertLessThanOrEqual(long.compact?.count ?? 0, 28)
        XCTAssertTrue(long.detail.contains(String(repeating: "a", count: 48)), "the tooltip form is never cut")
    }

    func testWorkingRoleCaptionPersonaInTooltip() {
        let i = item(role: "orchestrator", lane: .coordinator, handle: "commandem-coord")
        XCTAssertEqual(i.displayTitle, "Coordinator commandem-coord")
        XCTAssertEqual(i.narrowTitle, "commandem-coord")
        XCTAssertEqual(i.brandTitle, "Claude Opus")
        XCTAssertTrue(i.helpText.hasPrefix("Coordinator @commandem-coord\nPersona: Orchestrator\n"))
        XCTAssertTrue(i.accessibilityText.hasPrefix("Coordinator @commandem-coord\nPersona: Orchestrator\n"))
        XCTAssertFalse(i.displayTitle.contains("Orchestrator"))
    }

    func testHandleOnlyAndPersonaOnly() {
        let named = item(handle: "side")
        XCTAssertEqual(named.displayTitle, "side")
        XCTAssertEqual(named.narrowTitle, "side")
        let roled = item(role: "reviewer")
        XCTAssertEqual(roled.displayTitle, "Claude Opus", "persona alone keeps the old caption")
        XCTAssertTrue(roled.helpText.hasPrefix("Persona: Reviewer\n"))
    }

    func testNeitherFallsBackAsBefore() {
        let plain = item()
        XCTAssertEqual(plain.displayTitle, "Claude Opus")
        XCTAssertEqual(plain.narrowTitle, "Opus")
        XCTAssertNil(plain.brandTitle)
        XCTAssertFalse(plain.helpText.hasPrefix("@"))
    }

    func testCrampedWidthsNeverExceedTheirBudgets() {
        let i = item(role: "researcher", lane: .worker, handle: String(repeating: "x", count: 40))
        XCTAssertLessThanOrEqual(i.displayTitle.count, 40)
        XCTAssertLessThanOrEqual(i.narrowTitle?.count ?? 0, 28)
        XCTAssertTrue(i.helpText.hasPrefix("Worker @" + String(repeating: "x", count: 40) + "\nPersona: Researcher"))
    }

    func testOwnerCaptionKeepsItsTextButTooltipNamesTheLane() {
        let i = item(role: "developer", lane: .side, handle: "build-1", custom: true)
        XCTAssertEqual(i.displayTitle, "My caption")
        XCTAssertTrue(i.helpText.hasPrefix("Side @build-1\nPersona: Developer\n"))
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
