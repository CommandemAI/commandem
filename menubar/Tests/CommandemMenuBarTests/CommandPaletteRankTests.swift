import XCTest
@testable import CommandemMenuBar

// C6: the palette's empty-query default list is attention-ranked -- the
// projects that need you rise above the rest, mirroring the sidebar's bucket
// order. These pin the pure ordering helper (no model, no view) so a future
// change to the palette can't silently make the empty list alphabetical again.
final class CommandPaletteRankTests: XCTestCase {
    func testDecodesFleetRoadmapMissions() throws {
        let data = try XCTUnwrap(#"{"missions":[{"project":"Commandem","index":335,"title":"Extended Quick Open","status":"later","note":"ignored"}]}"#.data(using: .utf8))
        XCTAssertEqual(CommandPaletteView.decodeRoadmapMissions(data), [
            PaletteRoadmapMission(project: "Commandem", index: 335,
                               title: "Extended Quick Open", status: "later")
        ])
    }

    func testMalformedRoadmapPayloadIsEmpty() {
        XCTAssertEqual(CommandPaletteView.decodeRoadmapMissions(Data("[]".utf8)), [])
    }

    func testAttentionBeatsActiveBeatsIdle() {
        let names = ["zulu", "alpha", "mike", "bravo"]
        let ranked = CommandPaletteView.rankedProjectNames(
            names,
            attention: ["mike"],
            active: ["zulu"])
        // attention first, then active, then the idle rest -- so a project
        // that needs you outranks one that is merely open, which outranks idle.
        XCTAssertEqual(ranked, ["mike", "zulu", "alpha", "bravo"], "\(ranked)")
    }

    func testTieBrokenAlphabeticallyWithinTier() {
        let names = ["delta", "charlie", "echo"]
        let ranked = CommandPaletteView.rankedProjectNames(
            names,
            attention: ["echo", "charlie"],
            active: [])
        // both attention -> alphabetical between them, then the idle one.
        XCTAssertEqual(ranked, ["charlie", "echo", "delta"], "\(ranked)")
    }

    func testNoBucketsIsPlainAlphabetical() {
        let names = ["gamma", "alpha", "beta"]
        let ranked = CommandPaletteView.rankedProjectNames(names, attention: [], active: [])
        XCTAssertEqual(ranked, ["alpha", "beta", "gamma"], "\(ranked)")
    }

    func testAttentionOutranksActiveEvenWhenNameSortsLater() {
        // A stress on the tier precedence: "zzz" in attention must still beat
        // "aaa" that is only active, so the tier dominates the name compare.
        let ranked = CommandPaletteView.rankedProjectNames(
            ["aaa", "zzz"],
            attention: ["zzz"],
            active: ["aaa"])
        XCTAssertEqual(ranked, ["zzz", "aaa"], "\(ranked)")
    }
}
