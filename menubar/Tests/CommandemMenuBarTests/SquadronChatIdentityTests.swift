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
        var blocked = try squadron(member: "builder")
        blocked.origin_chat = "codex@origin"
        blocked.members[0].status = "blocked"
        blocked.members[0].blocked_reason = "Waiting on fixture"
        let origin = SquadronChatIdentity(address: "codex@origin")
        var cursor = SquadronChatUpdates.Cursor()
        XCTAssertEqual(SquadronChatUpdates.queueNotices(current: blocked, identity: origin,
                                                        catchingUp: true, cursor: &cursor),
                       ["Squadron Fixture · While this chat was closed: 0 blockers raised, 1 still open"])
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: blocked, identity: origin,
                                                       catchingUp: true, cursor: &cursor).isEmpty)
        var finished = blocked
        finished.members[0].status = "done"
        finished.members[0].left_at = "fixture-time"
        finished.open = false
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: finished, identity: origin,
                                                       catchingUp: true, cursor: &cursor).isEmpty)
        finished.finished_at = "2026-11-24T00:00:00Z"
        let summary = SquadronChatUpdates.queueNotices(current: finished, identity: origin,
                                                       catchingUp: true, cursor: &cursor)
        XCTAssertEqual(summary.count, 1)
        XCTAssertTrue(summary[0].hasPrefix("Squadron Fixture · While this chat was closed: 0 blockers raised, 0 still open · finished at "))
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: finished, identity: origin,
                                                       catchingUp: true, cursor: &cursor).isEmpty)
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

    func testQueueNoticesResumeFromSavedCursorInOriginTab() async throws {
        let group = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"""
            {
                "id": "sq-12345678", "title": "Fixture", "origin_chat": "codex@old-address",
                "origin_chat_tab": "fixture-origin", "queue": {"enabled": true},
                "members": [{"id":"builder","chat_address":"codex@other"}],
                "planned_tasks": [
                    {"ref":"1", "title":"Check fixture", "state":"done", "result":"verified"},
                    {"ref":"2", "title":"Review fixture", "state":"claimed", "claimed_by":"builder","attempts":2},
                    {"ref":"3", "title":"Publish fixture"}
                ],
                "events": [
                    {"seq": 3, "kind": "queue_completion", "detail": "builder finished 1, took 2: Review fixture"},
                    {"seq": 1, "kind": "queue_claim", "detail": "builder took 1: Check fixture"}
                ]
            }
            """#.utf8))
        let reopened = SquadronChatIdentity(address: "codex@new-address", tab: "fixture-origin")
        XCTAssertTrue(SquadronChatUpdates.isOrigin(reopened, of: group))
        XCTAssertFalse(SquadronChatUpdates.isOrigin(.init(address: "codex@other", tab: "fixture-member"), of: group))
        XCTAssertEqual(group.planned_tasks.map(\.boardState), [.done, .claimed, .pending])

        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let key = SquadronChatUpdates.cursorKey(reopened, for: group)
        let file = SquadronNoticeCursorFile(directory: directory)
        await file.save([key: .init(seq: 1)])
        let loaded = await SquadronNoticeCursorFile(directory: directory).load()
        var cursor = try XCTUnwrap(loaded[key])
        XCTAssertEqual(SquadronChatUpdates.queueNotices(current: group, identity: reopened,
                                                        catchingUp: true, cursor: &cursor),
                       ["Squadron Fixture · While this chat was closed: 0 blockers raised, 0 still open · 0 claimed, 1 completed"])
        XCTAssertEqual(cursor.seq, 3)
        await file.save([key: cursor])
        let reloaded = await SquadronNoticeCursorFile(directory: directory).load()
        cursor = try XCTUnwrap(reloaded[key])
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: group, identity: reopened,
                                                       catchingUp: true, cursor: &cursor).isEmpty)
    }

    func testQueueFinishUsesBoardMarkerAndTaskOutcomes() throws {
        let group = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"""
            {"id":"sq-12345678","title":"Fixture","origin_chat":"codex@origin","open":false,
             "created_at":"2026-11-24T00:00:00Z",
             "queue":{"enabled":true,"finished_at":"2026-11-24T00:02:03Z"},
             "planned_tasks":[
                 {"ref":"1","title":"Check fixture","state":"done","result":"verified"},
                 {"ref":"2","title":"Review fixture","state":"failed"},
                 {"ref":"3","title":"Inspect fixture","state":"done","result":"claimed"}
             ],"events":[{"seq":1,"kind":"queue_finish","detail":"Raw finish event"}]}
            """#.utf8))
        let origin = SquadronChatIdentity(address: "codex@origin")
        var cursor = SquadronChatUpdates.Cursor()
        let summary = SquadronChatUpdates.queueNotices(current: group, identity: origin,
                                                       catchingUp: false, cursor: &cursor)
        XCTAssertEqual(summary.count, 1)
        XCTAssertTrue(summary.last?.contains("2 done (1 verified by check, 1 claimed), 1 failed, 0 unclaimed. Finished at ") == true)
        XCTAssertTrue(summary.last?.contains("Elapsed 2m 3s. Failed tasks: Review fixture.") == true)
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: group, identity: origin,
                                                       catchingUp: false, cursor: &cursor).isEmpty)
    }

    func testCatchUpIsOneNumericLineWithUnseenBlockersAndFinish() throws {
        let group = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"""
            {"id":"sq-12345678","title":"Fixture","origin_chat_tab":"owner","open":true,
             "queue":{"enabled":true,"finished_at":"2026-11-24T00:00:00Z"},
             "members":[{"id":"worker","status":"waiting_owner"}],
             "events":[{"seq":1,"kind":"queue_blocked","detail":"Usage limit"},
                       {"seq":2,"kind":"status_changed","detail":"waiting_owner"},
                       {"seq":3,"kind":"status_changed","detail":"running"}]}
            """#.utf8))
        let owner = SquadronChatIdentity(address: "codex@owner", tab: "owner")
        var cursor = SquadronChatUpdates.Cursor()
        let summary = SquadronChatUpdates.queueNotices(current: group, identity: owner,
                                                       catchingUp: true, cursor: &cursor)
        let date = try XCTUnwrap(ISODateCache.parse("2026-11-24T00:00:00Z"))
        XCTAssertEqual(summary, [
            "Squadron Fixture · While this chat was closed: 2 blockers raised, 1 still open · finished at \(date.formatted(date: .abbreviated, time: .shortened))"
        ])
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: group, identity: owner,
                                                       catchingUp: true, cursor: &cursor).isEmpty)
    }

    func testOwnerMoveGivesFormerTabOneNoticeAndNewTabCurrentBoard() throws {
        let group = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"""
            {"id":"sq-12345678","title":"Fixture","origin_chat":"codex@old","origin_chat_tab":"new-tab",
             "queue":{"enabled":true,"paused_at":"2026-11-24T00:00:00Z","pause_reason":"Owner paused"},
             "planned_tasks":[{"ref":"1","title":"Inspect"}],
             "events":[{"seq":1,"kind":"queue_claim","detail":"Former owner history"},
                       {"seq":2,"kind":"origin_chat_move","origin_move":{
                         "from_address":"codex@old","from_tab":"old-tab","to_tab":"new-tab","to_label":"Planning"}}]}
            """#.utf8))
        let old = SquadronChatIdentity(address: "codex@old", tab: "old-tab")
        let new = SquadronChatIdentity(address: "codex@new", tab: "new-tab")
        let bystander = SquadronChatIdentity(address: "codex@old", tab: "unrelated")
        XCTAssertFalse(SquadronChatUpdates.isOrigin(old, of: group))
        XCTAssertTrue(SquadronChatUpdates.isOrigin(new, of: group))
        XCTAssertFalse(SquadronChatUpdates.receives(bystander, row: group))
        var formerCursor = SquadronChatUpdates.Cursor()
        XCTAssertEqual(SquadronChatUpdates.queueNotices(current: group, identity: old,
                                                        catchingUp: true, cursor: &formerCursor),
                       ["Squadron Fixture · Updates moved to Planning."])
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: group, identity: old,
                                                       catchingUp: true, cursor: &formerCursor).isEmpty)

        var newCursor = SquadronChatUpdates.Cursor()
        let catchUp = SquadronChatUpdates.queueNotices(current: group, identity: new,
                                                       catchingUp: false, cursor: &newCursor)
        XCTAssertEqual(catchUp, ["Squadron Fixture · Updates moved here: 0 blockers raised, 2 still open · board: 1 pending, 0 claimed, 0 done, 0 failed"])
        XCTAssertFalse(catchUp.joined().contains("Former owner history"))
        XCTAssertTrue(SquadronChatUpdates.queueNotices(current: group, identity: new,
                                                       catchingUp: true, cursor: &newCursor).isEmpty)
    }

    func testChatUpdatesPreferenceIsPerTabAndDefaultsOn() throws {
        let suite = "squadron-chat-updates-\(UUID())"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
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
