import XCTest
@testable import CommandemMenuBar

/// The shared persona library in the persona editor: shared rows come from
/// `agents <project> --with-shared`, are labeled Shared, and every write verb
/// for one points at `agents --shared`, never at a project's .claude/agents.
final class AgentPersonaSharedTests: XCTestCase {
    func testListAsksForSharedRowsAlongsideTheProject() {
        XCTAssertEqual(AgentPersonaSettingsModel.listArgs(project: "alpha"),
                       ["agents", "alpha", "--with-shared", "--json"])
    }

    func testSharedRowDecodesAndIsDistinctFromVSCode() throws {
        let json = """
        [{"project":"alpha","dir":"/a","agents":[
          {"path":"/s/agents/planner.md","name":"planner","description":"d","source":"shared","read_only":true},
          {"path":"/a/.github/agents/x.agent.md","name":"x","description":"d","source":"github","read_only":true},
          {"path":"/a/.claude/agents/mine.md","name":"mine","description":"d"}]}]
        """
        let rows = try JSONDecoder().decode([AgentPersonaProjectEntry].self, from: Data(json.utf8))
        let agents = try XCTUnwrap(rows.first?.agents)
        XCTAssertTrue(agents[0].isShared)
        XCTAssertFalse(agents[0].isVSCode)
        XCTAssertTrue(agents[1].isVSCode)
        XCTAssertFalse(agents[1].isShared)
        XCTAssertFalse(agents[2].isShared || agents[2].isVSCode)
    }

    func testSharedWritesTargetTheLibraryNotTheProject() {
        let original = AgentPersonaDraft(name: "planner", description: "d", model: "opus",
                                         tools: [], instructions: "x")
        var edited = original
        edited.model = "sonnet"
        XCTAssertEqual(AgentPersonaSettingsModel.saveArgs(project: "alpha", original: original,
                                                          draft: edited, shared: true),
                       ["agents", "--shared", "--edit", "planner", "--model", "sonnet"])
        XCTAssertEqual(AgentPersonaSettingsModel.saveArgs(project: "alpha", original: original,
                                                          draft: edited, shared: false),
                       ["agents", "alpha", "--edit", "planner", "--model", "sonnet"])
        XCTAssertEqual(AgentPersonaSettingsModel.saveArgs(project: "alpha", original: nil,
                                                          draft: original, shared: true)?.prefix(3).map { $0 },
                       ["agents", "--shared", "--create"])
        XCTAssertEqual(AgentPersonaSettingsModel.showArgs(project: "alpha", name: "planner", shared: true),
                       ["agents", "--shared", "--show", "planner"])
        XCTAssertEqual(AgentPersonaSettingsModel.showArgs(project: "alpha", name: "planner", shared: false),
                       ["agents", "alpha", "--show", "planner"])
    }

    func testSharedDeleteAnswersThePromptProjectDeleteDoesNot() {
        XCTAssertEqual(AgentPersonaSettingsModel.deleteArgs(project: "alpha", name: "planner", shared: true),
                       ["agents", "--shared", "--delete", "planner", "--yes"])
        XCTAssertEqual(AgentPersonaSettingsModel.deleteArgs(project: "alpha", name: "planner", shared: false),
                       ["agents", "alpha", "--delete", "planner"])
    }
}
