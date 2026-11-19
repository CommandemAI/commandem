import XCTest
@testable import CommandemMenuBar

/// 2026-09-26: reproduced live and by the owner in both directions --
/// switching the agent picker to Codex showed "Model set to Opus" (Claude's
/// OLD model) as what the NEXT message would use, and switching back to
/// Claude showed "Model set to gpt-5.6-sol" (Codex's OLD model). Root cause:
/// chatAgent's own didSet reassigns chatModel/chatEffort to the new agent's
/// remembered values, and that reassignment alone (never a user picking a
/// model) tripped `.onChange(of: chatModel)` -> queueModelSwitch(), arming a
/// spurious "applies on your next message" banner and pendingModelSwitch
/// flag for a switch nobody asked the model to make.
final class ModelSwitchSettlementTests: XCTestCase {
    private typealias Settled = (project: String, agent: String, model: String, effort: String)

    func testFreshPaneAbsorbsTheFirstFiringSilently() {
        let (settled, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: nil, project: "Commandem", agent: "claude", model: "opus", effort: "high")
        XCTAssertFalse(genuine, "the very first observation must never itself read as a user change")
        XCTAssertEqual(settled.project, "Commandem")
        XCTAssertEqual(settled.model, "opus")
    }

    func testAgentSwitchToCodexIsAbsorbedNotAnnounced() {
        // The exact reproduction: settled on Claude/opus, then chatAgent's
        // own didSet reassigns chatModel to Codex's remembered model.
        let previous: Settled = (project: "Commandem", agent: "claude", model: "opus", effort: "high")
        let (settled, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Commandem", agent: "codex", model: "gpt-5.6-sol", effort: "high")
        XCTAssertFalse(genuine, "an agent-switch side effect must not arm 'applies on your next message'")
        XCTAssertEqual(settled.agent, "codex")
        XCTAssertEqual(settled.model, "gpt-5.6-sol")
    }

    func testAgentSwitchBackToClaudeIsAlsoAbsorbed() {
        // The reverse direction the owner also reproduced.
        let previous: Settled = (project: "Commandem", agent: "codex", model: "gpt-5.6-sol", effort: "high")
        let (settled, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Commandem", agent: "claude", model: "opus", effort: "high")
        XCTAssertFalse(genuine)
        XCTAssertEqual(settled.agent, "claude")
    }

    func testSiblingOnChangeForTheSameSwitchSettlesRegardlessOfFiringOrder() {
        // chatAgent's didSet reassigns BOTH chatModel and chatEffort; SwiftUI
        // may fire either onChange first. Whichever fires first snapshots the
        // full new tuple, so the second sees no further mismatch and also
        // settles silently -- neither one may announce a switch.
        let previous: Settled = (project: "Commandem", agent: "claude", model: "opus", effort: "high")
        let (afterModel, modelGenuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Commandem", agent: "codex", model: "gpt-5.6-sol", effort: "high")
        XCTAssertFalse(modelGenuine)
        // chatEffort's onChange fires next, for the SAME switch: agent and
        // model already match what modelSwitchSettlement just snapshotted.
        let (_, effortGenuine) = ChatPaneView.modelSwitchSettlement(
            previous: afterModel, project: "Commandem", agent: "codex", model: "gpt-5.6-sol", effort: "high")
        XCTAssertFalse(effortGenuine, "the sibling firing for the same switch must not double-announce")
    }

    func testProjectSwitchIsAlsoAbsorbedNotJustAgentSwitch() {
        // Each project remembers its own model/effort, so switching PROJECTS
        // reassigns chatModel/chatEffort exactly the same way switching
        // agents does -- this must be covered too, not only the agent case.
        let previous: Settled = (project: "Commandem", agent: "claude", model: "opus", effort: "high")
        let (settled, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Samplehome", agent: "claude", model: "sonnet", effort: "low")
        XCTAssertFalse(genuine)
        XCTAssertEqual(settled.project, "Samplehome")
    }

    func testGenuineModelChangeOnASettledAgentIsAnnounced() {
        // The behavior this function must NOT break: a real, deliberate
        // model change with no project/agent transition involved.
        let previous: Settled = (project: "Commandem", agent: "claude", model: "opus", effort: "high")
        let (settled, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Commandem", agent: "claude", model: "sonnet", effort: "high")
        XCTAssertTrue(genuine, "a real model pick on an already-settled agent must still announce")
        XCTAssertEqual(settled.model, "sonnet")
    }

    func testGenuineEffortChangeOnASettledAgentIsAnnounced() {
        let previous: Settled = (project: "Commandem", agent: "claude", model: "opus", effort: "high")
        let (_, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Commandem", agent: "claude", model: "opus", effort: "low")
        XCTAssertTrue(genuine)
    }

    func testRedundantRefireWithNoActualChangeIsNotGenuine() {
        let previous: Settled = (project: "Commandem", agent: "claude", model: "opus", effort: "high")
        let (_, genuine) = ChatPaneView.modelSwitchSettlement(
            previous: previous, project: "Commandem", agent: "claude", model: "opus", effort: "high")
        XCTAssertFalse(genuine)
    }
}
