import XCTest
@testable import CommandemMenuBar

/// RoadmapTabPrefs: the per-project "last tab used" map plus its global
/// default fallback (owner, 2026-10-29). Pure logic only -- no SwiftUI, no
/// UserDefaults -- so these exercise parse/serialize/resolve directly against
/// raw strings the way a real @AppStorage-backed property would hold them.
final class RoadmapTabPrefsTests: XCTestCase {

    // MARK: parse / serialize round-trip

    func testParseSerializeRoundTrip() {
        let map: [String: RoadmapTab] = ["Commandem": .campaigns, "Pathem": .missions]
        let raw = RoadmapTabPrefs.serialize(map)
        XCTAssertEqual(RoadmapTabPrefs.parse(raw), map)
    }

    func testEmptyStringParsesToEmptyMap() {
        XCTAssertEqual(RoadmapTabPrefs.parse(""), [:])
    }

    func testSerializeIsDeterministic() {
        // sortedKeys output -- same map, same bytes, twice.
        let map: [String: RoadmapTab] = ["B": .missions, "A": .campaigns]
        XCTAssertEqual(RoadmapTabPrefs.serialize(map), RoadmapTabPrefs.serialize(map))
    }

    // MARK: malformed input is ignored, never thrown/crashed

    func testMalformedJSONIgnored() {
        XCTAssertEqual(RoadmapTabPrefs.parse("{not json"), [:])
        XCTAssertEqual(RoadmapTabPrefs.parse("not even braces"), [:])
    }

    func testMalformedShapeIgnored() {
        // Valid JSON, wrong shape (an array, not an object of strings).
        XCTAssertEqual(RoadmapTabPrefs.parse("[1,2,3]"), [:])
        // Valid JSON object, but values aren't strings.
        XCTAssertEqual(RoadmapTabPrefs.parse(#"{"Commandem":1}"#), [:])
    }

    /// An entry whose stored value isn't a RECOGNIZED RoadmapTab rawValue
    /// (e.g. a future "news" tab's value read by this older build) is
    /// dropped, not kept as garbage -- the coordinator's "unknown stored
    /// values must fall back to the global default" requirement.
    func testUnrecognizedValueDroppedNotKept() {
        let raw = #"{"Commandem":"news","Pathem":"missions"}"#
        XCTAssertEqual(RoadmapTabPrefs.parse(raw), ["Pathem": .missions])
    }

    // MARK: resolve -- per-project choice, then global default, then .missions

    func testResolveUsesPerProjectChoiceWhenPresent() {
        let mapRaw = RoadmapTabPrefs.serialize(["Commandem": .campaigns])
        let tab = RoadmapTabPrefs.resolve(project: "Commandem", mapRaw: mapRaw,
                                          defaultRaw: RoadmapTab.missions.rawValue)
        XCTAssertEqual(tab, .campaigns)
    }

    func testResolveFallsBackToGlobalDefaultWhenProjectAbsent() {
        let mapRaw = RoadmapTabPrefs.serialize(["OtherProject": .campaigns])
        let tab = RoadmapTabPrefs.resolve(project: "Commandem", mapRaw: mapRaw,
                                          defaultRaw: RoadmapTab.campaigns.rawValue)
        XCTAssertEqual(tab, .campaigns, "falls through to the global default, not .missions")
    }

    func testResolveFallsBackToMissionsWhenEverythingIsEmptyOrInvalid() {
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Commandem", mapRaw: "", defaultRaw: ""), .missions)
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "Commandem", mapRaw: "garbage", defaultRaw: "garbage"),
                       .missions)
    }

    /// Same "unknown value degrades to default" behavior, but at the
    /// resolve() level: a per-project entry with a value this build doesn't
    /// recognize behaves exactly like having NO entry.
    func testResolveTreatsUnrecognizedPerProjectValueAsAbsent() {
        let mapRaw = #"{"Commandem":"news"}"#
        let tab = RoadmapTabPrefs.resolve(project: "Commandem", mapRaw: mapRaw,
                                          defaultRaw: RoadmapTab.campaigns.rawValue)
        XCTAssertEqual(tab, .campaigns)
    }

    // MARK: updating -- the one write path, used only on an actual switch

    func testUpdatingSetsExactlyOneProjectLeavingOthersUntouched() {
        let before = RoadmapTabPrefs.serialize(["Pathem": .campaigns])
        let after = RoadmapTabPrefs.updating(before, project: "Commandem", tab: .campaigns)
        let map = RoadmapTabPrefs.parse(after)
        XCTAssertEqual(map, ["Pathem": .campaigns, "Commandem": .campaigns])
    }

    func testUpdatingOverwritesAnExistingEntryForTheSameProject() {
        let before = RoadmapTabPrefs.serialize(["Commandem": .missions])
        let after = RoadmapTabPrefs.updating(before, project: "Commandem", tab: .campaigns)
        XCTAssertEqual(RoadmapTabPrefs.parse(after), ["Commandem": .campaigns])
    }
}
