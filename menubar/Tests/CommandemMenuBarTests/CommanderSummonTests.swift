import XCTest
@testable import CommandemMenuBar

/// CommanderSummon is the pure routing core: address the super-agent by name
/// (typed @Commander or spoken "Commander,") -> a subagent-delegation wire
/// prompt, while the composer bubble keeps the raw text. Pinned so the
/// detection boundaries (and the non-summon negatives) can't silently drift.
final class CommanderSummonTests: XCTestCase {
    func testTypedAtMentionSummons() {
        XCTAssertEqual(CommanderSummon.parse("@Commander what's broken?", agentName: "Commander"),
                       "what's broken?")
        // Case-insensitive on the name.
        XCTAssertEqual(CommanderSummon.parse("@commander ship it", agentName: "Commander"), "ship it")
        // Leading whitespace tolerated.
        XCTAssertEqual(CommanderSummon.parse("   @Commander go", agentName: "Commander"), "go")
    }

    func testSpokenNameSummons() {
        XCTAssertEqual(CommanderSummon.parse("Commander, status across the fleet", agentName: "Commander"),
                       "status across the fleet")
        XCTAssertEqual(CommanderSummon.parse("Commander: deploy pathem", agentName: "Commander"),
                       "deploy pathem")
        XCTAssertEqual(CommanderSummon.parse("Commander do a health pass", agentName: "Commander"),
                       "do a health pass")
    }

    func testNegativesAreNotSummons() {
        // Bare address with no task -> not a summon (nothing to delegate).
        XCTAssertNil(CommanderSummon.parse("@Commander", agentName: "Commander"))
        XCTAssertNil(CommanderSummon.parse("Commander", agentName: "Commander"))
        // A longer word that merely starts with the name.
        XCTAssertNil(CommanderSummon.parse("Commanders are great", agentName: "Commander"))
        // Mid-sentence mention is not an address.
        XCTAssertNil(CommanderSummon.parse("ask the Commander about it", agentName: "Commander"))
        // Empty / whitespace.
        XCTAssertNil(CommanderSummon.parse("   ", agentName: "Commander"))
    }

    func testRespectsAConfiguredName() {
        // A renamed agent is addressed by ITS name, not the default.
        XCTAssertEqual(CommanderSummon.parse("@Rex fix the build", agentName: "Rex"), "fix the build")
        // The old name stays a hidden alias of the Admiral whatever name is configured.
        XCTAssertEqual(CommanderSummon.parse("@Commander fix the build", agentName: "Rex"), "fix the build")
        XCTAssertNil(CommanderSummon.parse("@Bob fix the build", agentName: "Rex"))
    }

    func testDelegationPromptTargetsTheSubagentSlug() {
        let p = CommanderSummon.delegationPrompt(task: "run health", agentName: "Commander")
        XCTAssertTrue(p.contains("admiral subagent"), "Commander is the old name of the Admiral persona: \(p)")
        XCTAssertTrue(p.contains("run health"))
        // Multi-word name slugs to kebab-case (matches Go normalizeAgentName).
        XCTAssertEqual(CommanderSummon.slug("HAL 9000"), "hal-9000")
    }

    /// In the Admiral's own chat the session IS the Admiral persona, so the
    /// wire carries the owner's words bare: "Use the admiral subagent" there
    /// told the model to treat the Admiral as someone else (third person).
    func testAdmiralTabWireIsTheBareTask() {
        XCTAssertEqual(CommanderSummon.outgoing(typed: "@Admiral run health", agentName: "Admiral", inAdmiralTab: true), "run health")
        XCTAssertEqual(CommanderSummon.outgoing(typed: "hello", agentName: "Admiral", inAdmiralTab: true), "hello")
        XCTAssertTrue(CommanderSummon.outgoing(typed: "@Admiral run health", agentName: "Admiral").contains("admiral subagent"),
                      "a summon from another project chat still delegates")
    }

    // Stage 6 (Mission m-004f079c): @admiral and @commander are one agent.
    func testAdmiralAndCommanderResolveToTheSameTarget() {
        for typed in ["@admiral", "@Admiral", "@commander", "@Commander"] {
            XCTAssertEqual(CommanderSummon.parse("\(typed) run health", agentName: "Commander"), "run health", typed)
            XCTAssertEqual(CommanderSummon.parse("\(typed) run health", agentName: "Admiral"), "run health", typed)
        }
        let viaAdmiral = CommanderSummon.delegationPrompt(task: "t", agentName: "Admiral")
        let viaCommander = CommanderSummon.delegationPrompt(task: "t", agentName: "Commander")
        XCTAssertEqual(viaAdmiral, viaCommander, "one target for both names")
        XCTAssertTrue(viaAdmiral.contains("admiral subagent"))
        XCTAssertEqual(CommanderSummon.target(forName: "Admiral"), CommanderSummon.target(forName: "commander"))
    }

    func testACustomNameKeepsItsOwnTarget() {
        XCTAssertEqual(CommanderSummon.target(forName: "Rex"), "rex")
        XCTAssertTrue(CommanderSummon.delegationPrompt(task: "t", agentName: "Rex").contains("rex subagent"))
    }
}
