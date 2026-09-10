import XCTest
@testable import CommandemMenuBar

// The smart-group memberships (internal/smartgroup, additive 2026-08-28)
// ride on each project's `smart_groups` wire field, computed Go-side next
// to rules.Bucket so every shell renders identical groups. The sidebar's
// smart-group sections (CommandemWindow: ForEach(smartGroupNames)) read
// ONLY this decoded field -- so a drift in the snake_case tag would
// silently blank those sections. This pins the decode contract the way
// IdentityDecodingTests pins the identity fields.
final class SmartGroupDecodingTests: XCTestCase {
    func testSmartGroupsDecodeFromWire() throws {
        let json = """
        [{"name":"Commandem","working_dir":"/p","smart_groups":["dirty","attention"]},
         {"name":"Pathem","working_dir":"/q","smart_groups":["dirty"]},
         {"name":"Old","working_dir":"/o"}]
        """
        let ps = try JSONDecoder().decode([CommandemProject].self, from: json.data(using: .utf8)!)
        XCTAssertEqual(ps[0].smartGroups, ["dirty", "attention"])
        XCTAssertEqual(ps[1].smartGroups, ["dirty"])
        // Older Go binary omits the key entirely -> nil, never a decode failure.
        XCTAssertNil(ps[2].smartGroups, "older-binary project decodes with nil smart_groups")
    }

    // The sidebar derives its section titles as the distinct, sorted union of
    // every project's smart_groups, and each section lists the projects whose
    // smart_groups CONTAIN that name (the exact `contains(g)` predicate the
    // sidebar filter uses). This pins that grouping contract against the
    // decoded field, independent of the private view helper.
    func testSectionGroupingDerivation() throws {
        let json = """
        [{"name":"Commandem","working_dir":"/p","smart_groups":["dirty","attention"]},
         {"name":"Pathem","working_dir":"/q","smart_groups":["dirty"]},
         {"name":"Old","working_dir":"/o"}]
        """
        let ps = try JSONDecoder().decode([CommandemProject].self, from: json.data(using: .utf8)!)

        // Distinct + sorted union == the smartGroupNames semantics.
        var seen = Set<String>()
        for p in ps { for g in p.smartGroups ?? [] { seen.insert(g) } }
        XCTAssertEqual(seen.sorted(), ["attention", "dirty"])

        // Membership filter per section (drops the older-binary/no-group row).
        let dirty = ps.filter { $0.smartGroups?.contains("dirty") ?? false }.map(\.name)
        XCTAssertEqual(dirty, ["Commandem", "Pathem"])
        let attn = ps.filter { $0.smartGroups?.contains("attention") ?? false }.map(\.name)
        XCTAssertEqual(attn, ["Commandem"])
    }
}
