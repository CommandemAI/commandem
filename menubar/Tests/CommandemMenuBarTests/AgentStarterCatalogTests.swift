import XCTest
@testable import CommandemMenuBar

/// Mission 660 first-run picker: every work type offers two or three
/// creatable starters, reviewers stay read-only, and the decoding of VS Code
/// personas marks them read-only so the pane never offers Edit or Delete.
final class AgentStarterCatalogTests: XCTestCase {
    func testEveryWorkTypeOffersTwoOrThreeValidStarters() {
        for type in AgentWorkType.allCases {
            let drafts = AgentStarterCatalog.starters(for: type)
            XCTAssertTrue((2...3).contains(drafts.count), "\(type) offers \(drafts.count)")
            XCTAssertEqual(Set(drafts.map(\.name)).count, drafts.count, "\(type) repeats a name")
            for d in drafts {
                XCTAssertEqual(d.name, d.name.lowercased(), "\(d.name) must be a kebab-case identifier")
                XCTAssertNil(d.name.range(of: "[^a-z0-9-]", options: .regularExpression), d.name)
                XCTAssertFalse(d.description.isEmpty, d.name)
                XCTAssertFalse(d.instructions.isEmpty, d.name)
                XCTAssertFalse(d.tools.isEmpty, d.name)
                // Each draft must turn into a create argv, never an edit.
                let args = AgentPersonaSettingsModel.saveArgs(project: "p", original: nil, draft: d)
                XCTAssertEqual(Array(args?.prefix(4) ?? []), ["agents", "p", "--create", d.name])
            }
        }
    }

    func testReviewersCannotEditFiles() {
        for type in AgentWorkType.allCases {
            for d in AgentStarterCatalog.starters(for: type) where d.name.hasSuffix("reviewer") {
                XCTAssertEqual(d.tools, AgentStarterCatalog.readOnlyTools, "\(d.name) for \(type)")
            }
        }
    }

    func testOtherAddsTheFreeTextAsContextOnly() {
        let plain = AgentStarterCatalog.starters(for: .other)
        let described = AgentStarterCatalog.starters(for: .other, detail: "  firmware for drones ")
        XCTAssertEqual(plain.map(\.name), described.map(\.name))
        for (a, b) in zip(plain, described) {
            XCTAssertTrue(b.instructions.hasPrefix(a.instructions))
            XCTAssertTrue(b.instructions.contains("Context about this work: firmware for drones"))
        }
    }

    func testVSCodePersonaDecodesAsReadOnly() throws {
        let json = #"""
        [{"project":"p","dir":"/p","agents":[
          {"path":"/p/.claude/agents/reviewer.md","name":"reviewer","description":"ours"},
          {"path":"/p/.github/agents/planner.agent.md","name":"planner","description":"plans",
           "tools":["search"],"source":"github","read_only":true}]}]
        """#
        let entries = try JSONDecoder().decode([AgentPersonaProjectEntry].self, from: Data(json.utf8))
        let agents = try XCTUnwrap(entries.first?.agents)
        XCTAssertFalse(agents[0].isReadOnly)
        XCTAssertTrue(agents[1].isReadOnly)
        XCTAssertEqual(agents[1].source, "github")
    }

    func testDuplicateSuggestsAnEditableCopyName() {
        let ours = AgentPersonaFile(path: "/p/.claude/agents/reviewer.md", name: "reviewer", description: "d")
        let theirs = AgentPersonaFile(path: "/p/.github/agents/planner.agent.md", name: "planner",
                                      description: "d", source: "github", readOnly: true)
        XCTAssertEqual(AgentPersonaSheetRequest.duplicate(of: ours).suggestedName, "reviewer-copy")
        // Same name: the new .claude file becomes the editable copy that wins.
        XCTAssertEqual(AgentPersonaSheetRequest.duplicate(of: theirs).suggestedName, "planner")
    }
}
