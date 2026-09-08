import XCTest
@testable import CommandemMenuBar

/// The composer's "/" menu used to hardcode nine dispatch actions, leaving the
/// other ~127 verbs unreachable and free to drift from the CLI. The tree is now
/// read from the Go core (`commandem man --json`), so these pin the wire
/// contract and the drafting rule.
@MainActor
final class VerbCatalogTests: XCTestCase {

    private let sample = """
    {"schema_version":1,"verbs":[
      {"name":"status","short":"Attention view.","group":"status","group_title":"Status & observation","takes_project":false},
      {"name":"log","short":"Tail a log.","group":"status","group_title":"Status & observation","takes_project":true},
      {"name":"ack","short":"Mute.","group":"dispatch","group_title":"Dispatch","takes_project":true},
      {"name":"oddball","short":"Ungrouped.","group":"","group_title":"","takes_project":false}
    ]}
    """

    func testParsesTheWireContract() {
        let v = VerbCatalog.parse(sample)
        XCTAssertEqual(v.count, 4)
        XCTAssertEqual(v[0].name, "status")
        XCTAssertFalse(v[0].takesProject)
        XCTAssertTrue(v[1].takesProject)
        XCTAssertEqual(v[2].groupTitle, "Dispatch")
    }

    /// Lossy by contract: an additive Go-side key must not blank the menu, and
    /// one malformed entry must cost one verb, not all of them.
    func testDecodesLossily() {
        XCTAssertEqual(VerbCatalog.parse("not json").count, 0)
        XCTAssertEqual(VerbCatalog.parse(#"{"verbs":[]}"#).count, 0)
        let withUnknown = VerbCatalog.parse(
            #"{"verbs":[{"name":"a","short":"x","future_key":1},{"short":"no name"}]}"#)
        XCTAssertEqual(withUnknown.count, 1, "unknown keys survive; a nameless entry drops")
        XCTAssertEqual(withUnknown[0].name, "a")
    }

    /// Groups keep the CLI's own display order (ordered by how often a user
    /// reaches for them), not alphabetical -- so the menu and `commandem -h`
    /// scan the same way. An ungrouped verb must still appear.
    func testGroupingPreservesCLIOrderAndKeepsUngroupedVerbs() {
        let g = VerbCatalog.group(VerbCatalog.parse(sample))
        XCTAssertEqual(g.map(\.title), ["Status & observation", "Dispatch", "Other"])
        XCTAssertEqual(g[0].verbs.map(\.name), ["log", "status"], "within a group, name-sorted")
        XCTAssertEqual(g.last?.verbs.map(\.name), ["oddball"],
                       "a verb missing from verbGroupID is still a real verb")
    }

    /// A project-scoped verb drafts WITH the project (so the line is runnable);
    /// a global verb must not have one appended, which would make it invalid.
    func testDraftAppendsTheProjectOnlyWhenTheVerbTakesOne() {
        let v = VerbCatalog.parse(sample)
        XCTAssertEqual(VerbCatalog.draft(for: v[1], project: "Commandem"),
                       "commandem log Commandem")
        XCTAssertEqual(VerbCatalog.draft(for: v[0], project: "Commandem"),
                       "commandem status",
                       "a global verb must not get a bogus positional")
    }
}
