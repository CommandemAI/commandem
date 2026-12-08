import XCTest
import Foundation
@testable import CommandemMenuBar

/// XP-1: the ledger row carries the chat's real mode and autonomy so the
/// server's GET /api/chat/state reports it. Uses the XCTest-private ledger
/// file and a throwaway defaults suite; no app launch.
@MainActor
final class ChatLaneLedgerModeStateTests: XCTestCase {
    private var children: [Process] = []

    override func tearDown() {
        for p in children { p.terminate(); ChatProcessLedger.remove(pid: p.processIdentifier) }
        children = []
        super.tearDown()
    }

    private func sleeper() throws -> (Process, Pipe, Pipe) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/cat")
        let i = Pipe(), o = Pipe()
        p.standardInput = i; p.standardOutput = o
        try p.run()
        children.append(p)
        return (p, i, o)
    }

    private func waitForEntry(pid: Int32, where ok: @escaping (ChatProcessLedger.Entry) -> Bool) -> ChatProcessLedger.Entry? {
        let deadline = Date().addingTimeInterval(10)
        while Date() < deadline {
            if case .available(let entries) = ChatProcessLedger.observedSnapshot(),
               let e = entries.first(where: { $0.pid == pid }), ok(e) { return e }
            RunLoop.current.run(until: Date().addingTimeInterval(0.05))
        }
        if case .available(let entries) = ChatProcessLedger.observedSnapshot() {
            return entries.first { $0.pid == pid }
        }
        return nil
    }

    func testSpawnBindRecordsModeAndAutonomy() throws {
        let (p, _, _) = try sleeper()
        let chat = CommandemChat()
        chat.bindLaneLedgerForTesting(process: p, project: "P", agent: "claude",
                                      address: "claude@xp1-spawn", mode: "bypassPermissions")
        let e = try XCTUnwrap(waitForEntry(pid: p.processIdentifier) { $0.mode != nil })
        XCTAssertEqual(e.mode, "bypassPermissions")
        XCTAssertEqual(e.autonomy, CommandemChat.ledgerAutonomy(mode: "bypassPermissions", agent: "claude"))
        XCTAssertNotNil(e.autonomy, "bypassPermissions carries the tier")
    }

    func testNonBypassModeStillRecordsEffectiveTier() throws {
        let (p, _, _) = try sleeper()
        let chat = CommandemChat()
        chat.bindLaneLedgerForTesting(process: p, project: "P", agent: "claude",
                                      address: "claude@xp1-plan", mode: "plan")
        let e = try XCTUnwrap(waitForEntry(pid: p.processIdentifier) { $0.mode != nil })
        XCTAssertEqual(e.mode, "plan")
        XCTAssertEqual(e.autonomy, CommandemChat.launchAutonomy(agent: "claude", defaults: TestPrefsOverride.defaults),
                       "the effective tier is recorded whatever the mode")
        XCTAssertNotNil(e.autonomy)
    }

    func testModeSurvivesALaterLifecycleEvent() throws {
        let (p, _, _) = try sleeper()
        let chat = CommandemChat()
        chat.bindLaneLedgerForTesting(process: p, project: "P", agent: "claude",
                                      address: "claude@xp1-carry", mode: "acceptEdits")
        _ = waitForEntry(pid: p.processIdentifier) { $0.mode != nil }
        chat.handle(Data(#"{"event":"session","session_id":"s-xp1"}"#.utf8))
        let e = try XCTUnwrap(waitForEntry(pid: p.processIdentifier) { $0.sessionID == "s-xp1" })
        XCTAssertEqual(e.mode, "acceptEdits", "a publish for another field must not wipe the mode")
    }

    func testReplaceAdoptedCarriesModeAndAutonomy() {
        var old = ChatProcessLedger.Entry(pid: 999_002, lstart: "Fri May 23 10:00:00 2026",
                                          project: "P", agent: "claude", preferenceKey: "P")
        old.mode = "bypassPermissions"; old.autonomy = "guarded"
        ChatProcessLedger.append(old)
        let newPID = getpid()
        ChatProcessLedger.replaceAdopted(old: old, newPID: newPID, transportDir: "/tmp/x", generation: 1)
        defer { ChatProcessLedger.remove(pid: newPID) }
        guard case .available(let entries) = ChatProcessLedger.observedSnapshot(),
              let r = entries.first(where: { $0.pid == newPID }) else { return XCTFail("no adopted row") }
        XCTAssertEqual(r.mode, "bypassPermissions")
        XCTAssertEqual(r.autonomy, "guarded")
    }

    func testAdoptTransportProcessRecordsMode() throws {
        let (p, i, o) = try sleeper()
        let chat = CommandemChat()
        chat.adoptTransportProcess(p, inPipe: i, outPipe: o, project: "P", agent: "claude",
                                   transportDir: "/tmp/xp1-adopt", transportGeneration: 2,
                                   commandemPath: nil)
        let e = try XCTUnwrap(waitForEntry(pid: p.processIdentifier) { $0.mode != nil })
        XCTAssertEqual(e.mode, ChatModePrefs.mode(for: "P", agent: "claude", preferenceKey: "P"))
        XCTAssertEqual(e.transportDir, "/tmp/xp1-adopt")
    }

    func testOldLedgerWithoutModeFieldsStillDecodes() throws {
        let json = #"[{"pid":5,"lstart":"x","project":"P","agent":"claude","ownerPid":1,"ownerLstart":"y","model":"m"}]"#
        let rows = try JSONDecoder().decode([ChatProcessLedger.Entry].self, from: Data(json.utf8))
        XCTAssertEqual(rows.count, 1)
        XCTAssertNil(rows[0].mode)
        XCTAssertNil(rows[0].autonomy)
        XCTAssertEqual(rows[0].model, "m")
    }

    func testEncodedKeysMatchTheGoReader() throws {
        var e = ChatProcessLedger.Entry(pid: 5, lstart: "x", project: "P", agent: "claude")
        e.mode = "plan"; e.autonomy = "full"
        let obj = try JSONSerialization.jsonObject(with: JSONEncoder().encode(e)) as? [String: Any]
        XCTAssertEqual(obj?["mode"] as? String, "plan")
        XCTAssertEqual(obj?["autonomy"] as? String, "full")
    }
}
