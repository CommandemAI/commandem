import XCTest
@testable import CommandemMenuBar

/// Stage 6 slice 5 (Mission m-004f079c): the Bots builder says Member, the
/// Loadout worker policy says Tier, and the agent editor no longer shows Crew.
/// Wording is read from contract/vocab.json concept_labels; stored keys
/// (roles[].role, by_role) and the `roles` verb are untouched.
final class Stage6MemberLabelsTests: XCTestCase {
    private func concept(_ id: String) throws -> (singular: String, plural: String) {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/vocab.json")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let labels = try XCTUnwrap(object["concept_labels"] as? [String: [String: String]])
        return (try XCTUnwrap(labels[id]?["singular"]), try XCTUnwrap(labels[id]?["plural"]))
    }

    func testBuilderSaysMembersFromVocab() throws {
        let member = try concept("member")
        XCTAssertEqual(BotsSectionLabels.membersHeading, member.plural)
        XCTAssertEqual(BotsSectionLabels.addMember, "Add \(member.singular.lowercased())")
    }

    func testWorkerPolicyDefaultSaysTierFromVocab() throws {
        let tier = try concept("tier")
        XCTAssertEqual(LoadoutWorkerPolicyLabels.tierDefault, "\(tier.singular) default")
    }

    func testAgentEditorHidesCrew() {
        XCTAssertEqual(AgentBuilderEditorView.personaRoleNone, "Role: none")
        XCTAssertFalse(AgentBuilderEditorView.personaRoleNone.localizedCaseInsensitiveContains("crew"))
        let withRole = AgentTemplateInfo(slug: "developer", name: "Developer", engine: "claude", personaRole: "developer").category
        XCTAssertFalse(withRole.localizedCaseInsensitiveContains("crew"), "Crew stays hidden until it has a runtime")
        // The picker offers roles only, never a Crew option.
        XCTAssertFalse(AgentDefPersonaRoleVocab.allCases.contains { $0.rawValue.lowercased().contains("crew") })
    }
}
