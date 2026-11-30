import Foundation
import XCTest
@testable import CommandemMenuBar

/// Actual watcher -> registry -> CommandemChat.send -> local fixture stdin.
/// The advertised API identities are synthetic; no API profile or credential
/// store is needed, and the executable never invokes a provider or network.
@MainActor
final class AnnounceProfileRoutingTests: XCTestCase {
    private let upper = "api:TeamCase.v2"
    private let lower = "api:teamcase.v2"
    private var available: [String] { [upper, lower, "claude", "codex"] }

    private struct Lane {
        let chat: CommandemChat
        let received: URL
        let script: URL

        func lines() -> [String] {
            (try? String(contentsOf: received, encoding: .utf8))?
                .split(separator: "\n").map(String.init) ?? []
        }
    }

    private func awaitCondition(_ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        while !condition() {
            guard Date() < deadline else {
                throw NSError(domain: "AnnounceProfileRoutingFixture", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "Local IPC fixture did not reach the expected boundary."])
            }
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    private func start(project: String, agent: String, slot: Int, root: URL) async throws -> Lane {
        let chat = ChatRegistry.shared.chat(for: project, secondary: slot == 1,
                                            agent: slot == 2 ? "claude" : "codex")
        let received = root.appendingPathComponent("received-\(slot).jsonl")
        let script = root.appendingPathComponent("fixture-\(slot)")
        let body = """
        #!/bin/sh
        printf '{"event":"hello"}\\n'
        printf '{"event":"session","session_id":"synthetic-routing-\(slot)"}\\n'
        printf '{"event":"ready"}\\n'
        while IFS= read -r line; do
          printf '%s\\n' "$line" >> '\(received.path)'
        done
        """
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        chat.start(commandemPath: script.path, project: project, mode: "default", resume: nil, agent: agent,
                   privacyMode: .strict)
        try await awaitCondition { chat.isRunning && chat.sessionID == "synthetic-routing-\(slot)" && !chat.loading }
        // Exercise ordinary mid-turn announce delivery. A busy send writes to
        // the real stdin queue without invoking a fresh tier-selection turn.
        chat.busy = true
        return Lane(chat: chat, received: received, script: script)
    }

    private func directory() throws -> URL {
        let result = FileManager.default.temporaryDirectory
            .appendingPathComponent("announce-profile-routing-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: result, withIntermediateDirectories: true)
        return result
    }

    private func text(_ line: String) throws -> String {
        let value = try JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any]
        return try XCTUnwrap(value?["text"] as? String)
    }

    private func persist(_ label: String, lanes: [Lane], results: [AnnounceWatch.Resolution]) throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_ANNOUNCE_ROUTING_EVIDENCE"] else { return }
        let receipt: [String: Any] = [
            "label": label,
            "lanes": lanes.map { ["address": $0.chat.announceAddress, "received": $0.lines()] as [String: Any] },
            "results": results.map { ["outcome": $0.outcome.rawValue, "matching_lanes": $0.matchingLanes] as [String: Any] },
            "synthetic_local_ipc_only": true,
        ]
        let target = URL(fileURLWithPath: path).appendingPathComponent(label + ".json")
        try JSONSerialization.data(withJSONObject: receipt, options: [.prettyPrinted, .sortedKeys]).write(to: target, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
    }

    private func record(project: String, message: String, to: String? = nil,
                        from: String? = nil, draft: Bool = false) -> AnnounceRecord {
        AnnounceRecord(id: UUID().uuidString, project: project, message: message,
                       draft: draft, created_at: nil, to: to, from: from)
    }

    func testActualBareProfileDeliveryDoesNotReachCaseDistinctLane() async throws {
        let root = try directory()
        defer { try? FileManager.default.removeItem(at: root) }
        let project = "announce-case-bare-" + UUID().uuidString
        var lanes: [Lane] = []
        defer { lanes.forEach { $0.chat.stop() } }
        lanes.append(try await start(project: project, agent: upper, slot: 0, root: root))
        lanes.append(try await start(project: project, agent: lower, slot: 1, root: root))
        lanes.append(try await start(project: project, agent: "claude", slot: 2, root: root))

        let result = AnnounceWatch.deliverResolved(record(project: project, message: "bare witness", to: upper),
                                                  availableAgents: available)
        try await awaitCondition { !lanes[0].lines().isEmpty }
        try await Task.sleep(for: .milliseconds(50))
        try persist("bare", lanes: lanes, results: [result])
        XCTAssertEqual(result.matchingLanes, 1)
        XCTAssertEqual(lanes.map { $0.lines().count }, [1, 0, 0], "Actual per-lane received stdin is the routing oracle.")
        XCTAssertEqual(try text(lanes[0].lines()[0]), "⟳ commandem automatic v1: operator_note\n\n[note] bare witness")
        print("ANNOUNCE_RECEIVE bare upper=\(lanes[0].lines().count) lower=\(lanes[1].lines().count) ordinary=\(lanes[2].lines().count)")
    }

    func testActualSenderExclusionPreservesOtherCaseProfileAndReplyIdentity() async throws {
        let root = try directory()
        defer { try? FileManager.default.removeItem(at: root) }
        let project = "announce-case-sender-" + UUID().uuidString
        var lanes: [Lane] = []
        defer { lanes.forEach { $0.chat.stop() } }
        lanes.append(try await start(project: project, agent: upper, slot: 0, root: root))
        lanes.append(try await start(project: project, agent: lower, slot: 1, root: root))
        lanes.append(try await start(project: project, agent: "claude", slot: 2, root: root))

        let result = AnnounceWatch.deliverResolved(record(project: project, message: "sender witness", from: upper),
                                                  availableAgents: available)
        // The ordinary provider opposite receives under either algorithm, so
        // an intentionally missing lower-case receive is an assertion RED,
        // never an observer timeout mistaken for routing evidence.
        try await awaitCondition { !lanes[2].lines().isEmpty }
        try await Task.sleep(for: .milliseconds(50))
        try persist("sender", lanes: lanes, results: [result])
        XCTAssertEqual(result.matchingLanes, 2)
        XCTAssertEqual(lanes.map { $0.lines().count }, [0, 1, 1])
        let delivered = try text(lanes[2].lines()[0])
        XCTAssertTrue(delivered.contains("[note from \(upper)] " + AnnounceWatch.peerNotice + "\n\nsender witness"), delivered)
        XCTAssertTrue(delivered.contains("--to \(AnnounceWatch.shellArgument(upper)) --draft"), delivered)
        print("ANNOUNCE_RECEIVE sender upper=\(lanes[0].lines().count) lower=\(lanes[1].lines().count) ordinary=\(lanes[2].lines().count)")
    }

    func testActualCaseOnlyLiveSwitchRefusesOldExactAddress() async throws {
        let root = try directory()
        defer { try? FileManager.default.removeItem(at: root) }
        let project = "announce-case-switch-" + UUID().uuidString
        let lane = try await start(project: project, agent: upper, slot: 0, root: root)
        defer { lane.chat.stop() }
        let old = lane.chat.announceAddress
        lane.chat.setLastStartArgsForTesting(commandemPath: lane.script.path, project: project,
                                             agent: lower, privacyMode: .strict)
        let current = lane.chat.announceAddress
        XCTAssertNotEqual(old, current)
        let stale = AnnounceWatch.deliverResolved(record(project: project, message: "stale identity", to: old),
                                                 availableAgents: available)
        let fresh = AnnounceWatch.deliverResolved(record(project: project, message: "current identity", to: current),
                                                 availableAgents: available)
        try await awaitCondition { lane.lines().contains { $0.contains("current identity") } }
        try persist("switched", lanes: [lane], results: [stale, fresh])
        XCTAssertEqual(stale.outcome, .skipped)
        XCTAssertEqual(stale.matchingLanes, 0)
        XCTAssertEqual(fresh.outcome, .delivered)
        XCTAssertEqual(lane.lines().count, 1, "Old profile identity cannot alias the case-only replacement.")
        print("ANNOUNCE_RECEIVE switched count=\(lane.lines().count) stale=\(stale.outcome.rawValue) current=\(fresh.outcome.rawValue)")
    }

    func testActualLiveRemovedProfileRemainsAddressedAndUnknownSenderGetsNoReplyAlias() async throws {
        let root = try directory()
        defer { try? FileManager.default.removeItem(at: root) }
        let project = "announce-case-retained-" + UUID().uuidString
        let lane = try await start(project: project, agent: upper, slot: 0, root: root)
        defer { lane.chat.stop() }
        // A different exact UUID avoids exercising bare-provider exclusion
        // here; this probe isolates case-sensitive reply-profile admission.
        let unavailableSender = lower + "@00000000-0000-0000-0000-000000000000"
        let result = AnnounceWatch.deliverResolved(record(project: project, message: "retained lane", to: lane.chat.announceAddress,
                                                          from: unavailableSender), availableAgents: [upper, "claude", "codex"])
        try await awaitCondition { !lane.lines().isEmpty }
        XCTAssertEqual(result.outcome, .delivered, "Live exact identity is independent of a current profile lookup.")
        let delivered = try text(lane.lines()[0])
        XCTAssertTrue(delivered.contains("not a chat address"), delivered)
        XCTAssertFalse(delivered.contains("commandem announce --to"), "An unavailable case-distinct sender must not acquire its sibling's reply authority.")
        let retained = AnnounceWatch.deliverResolved(record(project: project, message: "removed profile still live", to: lane.chat.announceAddress),
                                                    availableAgents: ["claude", "codex"])
        try await awaitCondition { lane.lines().count == 2 }
        try persist("retained", lanes: [lane], results: [result, retained])
        XCTAssertEqual(retained.outcome, .delivered)
        XCTAssertTrue(try text(lane.lines()[1]).contains("removed profile still live"))
    }

    func testActualUnknownProfileDraftCannotFallBackToPreferredProvider() {
        let project = "announce-case-unknown-" + UUID().uuidString
        let count = ChatRegistry.shared.allChats().count
        let result = AnnounceWatch.deliverResolved(record(project: project, message: "unknown draft", to: "api:Missing.v3", draft: true),
                                                  availableAgents: available)
        XCTAssertEqual(result.outcome, .skipped)
        XCTAssertEqual(result.reason, .noMatchingLiveLane)
        XCTAssertEqual(ChatRegistry.shared.allChats().count, count)
        XCTAssertNil(ChatRegistry.shared.existingChat(for: project)?.pendingAnnounceNote)
    }

    func testActualOrdinaryProviderCaseAndLegacyRecordStillDeliver() async throws {
        let root = try directory()
        defer { try? FileManager.default.removeItem(at: root) }
        let project = "announce-ordinary-control-" + UUID().uuidString
        let lane = try await start(project: project, agent: "claude", slot: 2, root: root)
        defer { lane.chat.stop() }
        let addressed = AnnounceWatch.deliverResolved(record(project: project, message: "ordinary control", to: "CLAUDE", from: "Codex"),
                                                      availableAgents: available)
        let legacy = AnnounceWatch.deliverResolved(record(project: project, message: "legacy control"), availableAgents: available)
        try await awaitCondition { lane.lines().count == 2 }
        try persist("ordinary", lanes: [lane], results: [addressed, legacy])
        XCTAssertEqual(addressed.outcome, .delivered)
        XCTAssertEqual(legacy.outcome, .delivered)
        XCTAssertTrue(try text(lane.lines()[0]).contains("ordinary control"))
        XCTAssertEqual(try text(lane.lines()[1]), "⟳ commandem automatic v1: operator_note\n\n[note] legacy control")
    }
}
