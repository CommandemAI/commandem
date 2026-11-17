import XCTest
@testable import CommandemMenuBar

/// The app records which provider account a chat is on, so Go can answer
/// "which chats sit on an account at its limit". Both writers are additive.
final class ChatLaneAccountWriterTests: XCTestCase {
    func testLedgerEntryCarriesTheAccountAndOldRowsStillDecode() throws {
        var entry = ChatProcessLedger.Entry(pid: 4101, lstart: "birth", project: "Harbor", agent: "codex")
        entry.account = "work"
        let data = try JSONEncoder().encode([entry])
        let rows = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [[String: Any]])
        XCTAssertEqual(rows.first?["account"] as? String, "work")

        let legacy = Data(#"[{"pid":4102,"lstart":"b","project":"Harbor","agent":"claude"}]"#.utf8)
        let decoded = try JSONDecoder().decode([ChatProcessLedger.Entry].self, from: legacy)
        XCTAssertNil(decoded.first?.account, "an old row has no account; it is not read as default")
    }

    func testWriterAcceptsARowThatAlreadyHasAnAccount() throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("lane-account-\(UUID().uuidString).json")
        defer { try? FileManager.default.removeItem(at: url) }
        try Data(#"[{"pid":4103,"lstart":"b","project":"Harbor","agent":"claude","account":"work"}]"#.utf8).write(to: url)
        let entries = try XCTUnwrap(ChatProcessLedger.loadWriterEntries(at: url),
                                    "the read-modify-write ceiling must know the account key")
        XCTAssertEqual(entries.first?.account, "work")
    }

    func testBindingRegistersTheAccount() {
        var stored: [ChatProcessLedger.Entry] = []
        let queue = DispatchQueue(label: "lane-account.binding")
        let binding = ChatProcessLedger.Binding(
            pid: 4104, project: "Harbor", agent: "codex", preferenceKey: "Harbor",
            address: "codex@11111111-1111-4111-8111-111111111111", account: "work",
            ownerPID: 4105, queue: queue, birthLookup: { "birth-\($0)" },
            read: { stored }, write: { stored = $0; return true })
        binding.update(ChatProcessLedger.Metadata(state: "idle"))
        queue.sync {}
        XCTAssertEqual(stored.first?.account, "work")
        XCTAssertEqual(stored.first?.state, "idle")
    }

    func testOpenTabPresenceReportsTheAccountTheTabWouldStartOn() throws {
        let suite = "lane-account-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: suite) }
        AgentAccountPrefs.setGlobal("work", agent: "codex")

        let root = FileManager.default.temporaryDirectory.appendingPathComponent("lane-account-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let dir = root.appendingPathComponent("presence")
        let tabs = [
            OpenChatTabMount(project: "Harbor", preferenceKey: "Harbor\u{1}tab:1", agent: "codex",
                             chatStarted: false, ephemeral: false, fileTab: false),
            OpenChatTabMount(project: "Harbor", preferenceKey: "Harbor\u{1}tab:2", agent: "antigravity",
                             chatStarted: false, ephemeral: false, fileTab: false),
            OpenChatTabMount(project: "Harbor", preferenceKey: "Harbor\u{1}tab:3", agent: "local",
                             chatStarted: false, ephemeral: false, fileTab: false),
        ]
        XCTAssertTrue(OpenChatTabPresence.write(tabs, directory: dir, pid: getpid(), birth: "owned fixture",
                                                token: "fixture", now: Date(timeIntervalSince1970: 1_800_000_000)))
        let raw = try Data(contentsOf: dir.appendingPathComponent("\(getpid()).fixture.json"))
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: raw) as? [String: Any])
        let rows = try XCTUnwrap(obj["tabs"] as? [[String: Any]])
        XCTAssertEqual(rows.first { $0["agent"] as? String == "codex" }?["account"] as? String, "work")
        let antigravity = try XCTUnwrap(rows.first { $0["agent"] as? String == "antigravity" })
        XCTAssertEqual(antigravity["account"] as? String, "default",
                       "Antigravity now reports the default account the tab would start on")
        let local = try XCTUnwrap(rows.first { $0["agent"] as? String == "local" })
        XCTAssertNil(local["account"],
                     "a provider without accounts reports none")
    }
}
