import Foundation
import XCTest
@testable import CommandemMenuBar

final class SquadronChatIdentityTests: XCTestCase {
    private func squadron(member id: String, coordinator: String = "another-lane") throws -> SquadronJSON {
        let member = BridgeFixtures.squadronMember(id: id, task: "Fixture")
        return try XCTUnwrap(BridgeFixtures.squadron(id: "sq-12345678", title: "Fixture",
                                                    coordinator: coordinator, members: [member], summary: "{}"))
    }

    func testOneChatFindsEveryMatchingSquadron() throws {
        var first = try squadron(member: "alpha")
        first.members[0].chat_address = "codex@fixture"
        var second = try XCTUnwrap(BridgeFixtures.squadron(
            id: "sq-abcdef12", title: "Second", coordinator: "beta",
            members: [BridgeFixtures.squadronMember(id: "beta", task: "Fixture")], summary: "{}"))
        second.members[0].session_id = "session-fixture"
        let matches = SquadronChatMatch.resolveAll(.init(address: "codex@fixture", session: "session-fixture"),
                                                   in: [second, first, first])
        XCTAssertEqual(matches.map(\.squadron.id), [first.id, second.id])
    }

    func testChatUpdatesReportBlockersAndCompletionOnce() throws {
        let original = try squadron(member: "builder")
        var blocked = original
        blocked.members[0].status = "blocked"
        blocked.members[0].blocked_reason = "Waiting on fixture"
        XCTAssertEqual(SquadronChatUpdates.notices(previous: original, current: blocked),
                       ["Squadron Fixture · builder is blocked · Waiting on fixture"])
        XCTAssertTrue(SquadronChatUpdates.notices(previous: blocked, current: blocked).isEmpty)
        var finished = blocked
        finished.members[0].status = "done"
        finished.members[0].left_at = "fixture-time"
        XCTAssertTrue(SquadronChatUpdates.notices(previous: blocked, current: finished).isEmpty)
        var closed = finished
        closed.open = false
        XCTAssertTrue(SquadronChatUpdates.notices(previous: finished, current: closed).isEmpty)
        finished.finished_at = "2026-11-24T00:00:00Z"
        XCTAssertEqual(SquadronChatUpdates.notices(previous: blocked, current: finished),
                       ["Squadron Fixture · 1 finished, 0 stopped."])
        closed = finished
        closed.open = false
        XCTAssertTrue(SquadronChatUpdates.notices(previous: finished, current: closed).isEmpty)
    }

    func testNoticesStayWithOriginAfterItLeaves() throws {
        var group = try squadron(member: "builder")
        group.origin_chat = "codex@origin"
        group.members[0].chat_address = "codex@member"
        group.members[0].session_id = "session-member"
        var origin = try XCTUnwrap(squadron(member: "origin").members.first)
        origin.chat_address = "codex@origin"
        origin.left_at = "2026-11-24T00:00:00Z"
        group.members.append(origin)

        XCTAssertEqual(SquadronChatUpdates.matches(.init(address: "codex@origin"), in: [group]).keys.sorted(), [group.id])
        XCTAssertTrue(SquadronChatUpdates.matches(.init(address: "codex@member", session: "session-member"), in: [group]).isEmpty)
        group.origin_chat = nil
        XCTAssertTrue(SquadronChatUpdates.matches(.init(address: "codex@origin"), in: [group]).isEmpty)
    }

    func testChatUpdatesPreferenceIsPerTabAndDefaultsOn() throws {
        let suite = "squadron-chat-updates-\(UUID())"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        XCTAssertTrue(SquadronChatUpdates.enabled(tab: "first", defaults: defaults))
        SquadronChatUpdates.setEnabled(false, tab: "first", defaults: defaults)
        XCTAssertFalse(SquadronChatUpdates.enabled(tab: "first", defaults: defaults))
        XCTAssertTrue(SquadronChatUpdates.enabled(tab: "second", defaults: defaults))
        SquadronChatUpdates.setEnabled(true, tab: "first", defaults: defaults)
        XCTAssertTrue(SquadronChatUpdates.enabled(tab: "first", defaults: defaults))
    }

    func testAddressBeatsSessionAndSessionBeatsWorkbenchAcrossTheList() throws {
        var address = try squadron(member: "address")
        var session = try squadron(member: "session")
        var workbench = try squadron(member: "workbench")
        address.members[0].chat_address = "codex@fixture"
        session.members[0].session_id = "session-fixture"
        workbench.members[0].workbench_dir = "/fixture/workbench"
        let identity = SquadronChatIdentity(address: "codex@fixture", session: "session-fixture", workbench: "/fixture/workbench")
        let ordered = [workbench, session, address]
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: ordered)?.member.id, "address", "SQUADRON_CHAT_ADDRESS_PRIORITY")
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: Array(ordered.dropLast()))?.member.id, "session",
                       "SQUADRON_CHAT_SESSION_PRIORITY")
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: [workbench])?.source, .workbench)
    }

    func testCoordinatorWinsOverInProcessMembersWithTheSameAddress() throws {
        var group = try squadron(member: "helper", coordinator: "owner")
        group.members[0].in_process = true
        group.members[0].chat_address = "codex@fixture"
        var coordinator = try XCTUnwrap(squadron(member: "owner").members.first)
        coordinator.chat_address = "codex@fixture"
        group.members.append(coordinator)
        let identity = SquadronChatIdentity(address: "codex@fixture")
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: [group])?.role, .coordinator, "SQUADRON_CHAT_COORDINATOR")
        group.members.removeLast()
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: [group])?.role, .host, "SQUADRON_CHAT_HOST")
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: [group])?.hostedMembers, 1)
    }

    func testDetailResponseMustMatchTheRequestedProjectAndSquadron() {
        let payload = #"{"squadron":{"id":"sq-0827e9d4","project":"Fixture","title":"Fixture","open":true}}"#
        XCTAssertEqual(SquadronStore.decodeDetail(payload, project: "Fixture", id: "sq-0827e9d4")?.id, "sq-0827e9d4")
        XCTAssertNil(SquadronStore.decodeDetail(payload, project: "Other", id: "sq-0827e9d4"))
        XCTAssertNil(SquadronStore.decodeDetail(payload, project: "Fixture", id: "sq-00000000"))
        XCTAssertNil(SquadronStore.decodeDetail(payload.replacingOccurrences(of: "true", with: "false"),
                                               project: "Fixture", id: "sq-0827e9d4"))
    }

    func testSessionCanHoldLaneAddressAndClosedOrDepartedGroupsHide() throws {
        var group = try squadron(member: "named")
        group.members[0].session_id = "codex@fixture"
        let identity = SquadronChatIdentity(address: "codex@fixture")
        XCTAssertEqual(SquadronChatMatch.resolve(identity, in: [group])?.source, .session, "SQUADRON_CHAT_ADDRESS_IN_SESSION")
        XCTAssertNil(SquadronChatMatch.resolve(.init(address: "codex@other"), in: [group]))
        group.open = false
        XCTAssertNil(SquadronChatMatch.resolve(identity, in: [group]))
        group.open = true
        group.members[0].left_at = "2026-11-20T00:00:00Z"
        XCTAssertNil(SquadronChatMatch.resolve(identity, in: [group]))
    }
}
