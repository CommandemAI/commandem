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
        XCTAssertNil(CommanderSummon.parse("@Commander fix the build", agentName: "Rex"))
    }

    func testDelegationPromptTargetsTheSubagentSlug() {
        let p = CommanderSummon.delegationPrompt(task: "run health", agentName: "Commander")
        XCTAssertTrue(p.contains("commander subagent"), "delegation must name the subagent slug: \(p)")
        XCTAssertTrue(p.contains("run health"))
        // Multi-word name slugs to kebab-case (matches Go normalizeAgentName).
        XCTAssertEqual(CommanderSummon.slug("HAL 9000"), "hal-9000")
    }
}
