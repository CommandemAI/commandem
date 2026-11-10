import XCTest
@testable import CommandemMenuBar

/// Pure environment value controls. No Chat/Process/App/defaults/provider use.
final class ChatHistoryClientCapabilityTests: XCTestCase {
    private let key = "COMMANDEM_CHAT_HISTORY_DISPLAY"

    func testNonEphemeralExactCodexDeclaresPagesV1() {
        let result = ChatHistoryClientCapability.applying(to: [:], agent: "codex",
                                                         usesEphemeralRetention: false)
        XCTAssertEqual(result, [key: "pages-v1"])
    }

    func testCodexOverridesUnrecognizedInheritedValueWithExactSupportedToken() {
        for inherited in ["", "1", "true", "pages-v2", "PAGES-V1", " pages-v1 "] {
            let result = ChatHistoryClientCapability.applying(to: [key: inherited], agent: "codex",
                                                             usesEphemeralRetention: false)
            XCTAssertEqual(result[key], "pages-v1")
        }
    }

    func testEphemeralCodexRemovesInheritedCapability() {
        for inherited in ["pages-v1", "pages-v2", "1", ""] {
            let result = ChatHistoryClientCapability.applying(to: [key: inherited, "KEEP": "same"],
                                                             agent: "codex", usesEphemeralRetention: true)
            XCTAssertNil(result[key])
            XCTAssertEqual(result["KEEP"], "same")
        }
    }

    func testEveryOtherAgentRemovesInheritedCapability() {
        for agent in ["", "gemini", "antigravity", "local", "unknown", "Codex", "codex "] {
            for ephemeral in [false, true] {
                let result = ChatHistoryClientCapability.applying(to: [key: "pages-v1", "KEEP": "same"],
                                                                 agent: agent, usesEphemeralRetention: ephemeral)
                XCTAssertNil(result[key], "Only exact retained Codex declares this display wire")
                XCTAssertEqual(result["KEEP"], "same")
            }
        }
    }

    func testOmittedInheritedKeyStaysOmittedForIneligibleLaunch() {
        let input = ["KEEP": "same", "COMMANDEM_CHAT_APPROVE": "1"]
        XCTAssertEqual(ChatHistoryClientCapability.applying(to: input, agent: "gemini",
                                                           usesEphemeralRetention: false), input)
        XCTAssertEqual(ChatHistoryClientCapability.applying(to: input, agent: "codex",
                                                           usesEphemeralRetention: true), input)
    }

    func testInputAndEveryUnrelatedEnvironmentEntryRemainUnchanged() {
        let input = [key: "old", "PATH": "/fixture/bin", "COMMANDEM_CHAT_APPROVE": "1",
                     "COMMANDEM_CHAT_ALLOW_OVERRIDE": "0", "COMMANDEM_PRIVACY_MODE": "normal",
                     "FIXTURE_EMPTY": ""]
        let snapshot = input
        for agent in ["codex", "claude"] {
            let result = ChatHistoryClientCapability.applying(to: input, agent: agent,
                                                             usesEphemeralRetention: false)
            XCTAssertEqual(input, snapshot)
            for (name, value) in input where name != key { XCTAssertEqual(result[name], value) }
            XCTAssertEqual(result.count, input.count - (["codex", "claude"].contains(agent) ? 0 : 1))
        }
    }

    func testDeterministicRepeatedApplicationDoesNotBroadenCapability() {
        let first = ChatHistoryClientCapability.applying(to: ["KEEP": "same"], agent: "codex",
                                                        usesEphemeralRetention: false)
        let second = ChatHistoryClientCapability.applying(to: first, agent: "codex",
                                                         usesEphemeralRetention: false)
        XCTAssertEqual(first, second)
        let removed = ChatHistoryClientCapability.applying(to: second, agent: "local",
                                                          usesEphemeralRetention: false)
        XCTAssertEqual(removed, ["KEEP": "same"])
    }
}
