import XCTest
@testable import CommandemMenuBar

/// Owner decision 2026-12-10: a tab TITLE never shows (owner request). A Guard seat shows
/// its role and short name; everything typed or shown as an address keeps "@".
final class ChatTabFriendlyLabelTests: XCTestCase {
    private func item(handle: String?, lane: OperationalLaneRole? = nil, guardLabel: String? = nil) -> ChatTabStrip.Item {
        ChatTabStrip.items(ids: [0], agent: { _ in "claude" }, busy: { _ in false },
                           modelLabel: { _ in "claude-opus-5-5" }, name: { _ in .automatic },
                           laneRole: { _ in lane }, handle: { _ in handle },
                           guardLabel: { _ in guardLabel })[0]
    }

    private func guardBoard() throws -> [SquadronJSON] {
        let json = """
        [{"id":"sq-g","title":"Admiral's Guard","project":"Harbor","open":true,"standing":true,
          "coordinator":"claude-2","members":[
          {"id":"claude-2","role":"coordinator","status":"working"},
          {"id":"claude-18","role":"builder","status":"working","chat_address":"claude@abc"},
          {"id":"claude-9","role":"builder","status":"working","left_at":"2026-12-10T01:00:00Z"}]}]
        """
        return try JSONDecoder().decode([SquadronJSON].self, from: Data(json.utf8))
    }

    func testPlainTabShowsNoAt() {
        let plain = item(handle: "side")
        XCTAssertEqual(plain.displayTitle, "side")
        XCTAssertFalse(plain.displayTitle.contains("@"))
        XCTAssertFalse((plain.narrowTitle ?? "").contains("@"))
        XCTAssertTrue(plain.helpText.contains("@side"), "the tooltip keeps the full address")
        let roled = item(handle: "commandem-coord", lane: .coordinator)
        XCTAssertEqual(roled.displayTitle, "Coordinator commandem-coord")
        XCTAssertTrue(roled.helpText.contains("@commandem-coord"))
    }

    func testGuardSeatLabels() throws {
        let board = try guardBoard()
        XCTAssertEqual(ChatTabShortLabel.guardLabel(handle: "claude-2", squadrons: board), "Coordinator")
        XCTAssertEqual(ChatTabShortLabel.guardLabel(handle: "@claude-18", squadrons: board), "Builder: claude-18")
        XCTAssertNil(ChatTabShortLabel.guardLabel(handle: "claude-9", squadrons: board), "a departed member holds no seat")
        XCTAssertNil(ChatTabShortLabel.guardLabel(handle: "other", squadrons: board))
        var ordinary = board
        ordinary[0].standing = false
        XCTAssertNil(ChatTabShortLabel.guardLabel(handle: "claude-2", squadrons: ordinary))
    }

    func testGuardTabTitleAndTooltip() {
        let coord = item(handle: "claude-2", guardLabel: "Coordinator")
        XCTAssertEqual(coord.displayTitle, "Coordinator")
        XCTAssertTrue(coord.helpText.contains("@claude-2"))
        let builder = item(handle: "claude-18", guardLabel: "Builder: claude-18")
        XCTAssertEqual(builder.displayTitle, "Builder: claude-18")
        XCTAssertFalse(builder.displayTitle.contains("@"))
        XCTAssertTrue(builder.helpText.hasPrefix("Builder: claude-18 @claude-18"))
        XCTAssertTrue(builder.accessibilityText.contains("@claude-18"))
    }

    func testAddressesStillTyped() {
        XCTAssertEqual(ChatTabNameLookup.available(["a", "b"]).copyText, "@a\n@b")
        XCTAssertTrue(ChatTabNameLookup.available(["a"]).detailText.contains("@a"))
    }
}
