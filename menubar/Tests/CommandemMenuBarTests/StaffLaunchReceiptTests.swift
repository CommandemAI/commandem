import XCTest
import Foundation
@testable import CommandemMenuBar

/// Mission m-004f079c: the Admiral's seat launch. The URL is only a pointer to
/// an authority-verified intent FILE; the receipt is written only after the
/// exact proxy's FIRST successful ledger registration of that startup.
final class StaffLaunchReceiptTests: XCTestCase {
    private typealias Entry = ChatProcessLedger.Entry
    private typealias Metadata = ChatProcessLedger.Metadata
    private let intent = "0123456789abcdef0123456789abcdef"
    private let key = "Fixture\u{1}staff-auditor"
    private let birth = "Thu Dec  3 10:15:20 2026"
    private let pid: Int32 = 424242
    private let t0 = ISO8601DateFormatter().date(from: "2026-12-03T15:01:00Z")!
    private var roots: [URL] = []

    override func tearDown() {
        roots.forEach { try? FileManager.default.removeItem(at: $0) }
        roots = []
        super.tearDown()
    }

    private var fixtureDir: URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/fixtures/staff_launch_receipt")
    }

    private func fixture(_ name: String) throws -> Data { try Data(contentsOf: fixtureDir.appendingPathComponent(name)) }

    private func makeRoot() -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("staff-launch-\(UUID().uuidString)")
        roots.append(root)
        return root
    }

    /// Writes an intent file the way the Go verb does: dir 0700, file 0600.
    @discardableResult
    private func plant(_ root: URL, id: String? = nil, fileMode: Int = 0o600, dirMode: Int = 0o700,
                       edit: (inout [String: Any]) -> Void = { _ in }) throws -> String {
        let id = id ?? intent
        var object = try JSONSerialization.jsonObject(with: fixture("intent.json")) as! [String: Any]
        edit(&object)
        let dir = StaffLaunchIntentStore.directory(root: root)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: dirMode])
        try FileManager.default.setAttributes([.posixPermissions: dirMode], ofItemAtPath: dir.path)
        let file = dir.appendingPathComponent(id + ".json")
        try JSONSerialization.data(withJSONObject: object).write(to: file)
        try FileManager.default.setAttributes([.posixPermissions: fileMode], ofItemAtPath: file.path)
        return id
    }

    private final class FakeStarter: StaffSeatChatStarting {
        var calls: [StaffLaunchContext] = []
        var succeed = true
        func startSeatChat(intent: StaffLaunchIntentRecord, context: StaffLaunchContext) -> Bool {
            calls.append(context)
            return succeed
        }
    }

    private func url(_ s: String) -> URL { URL(string: s)! }

    /// Test-only: production code has no defaults; fixtures supply every field here.
    private func rcpt(_ id: String = "0123456789abcdef0123456789abcdef", key: String = "k", pid: Int = 5,
                      birth: String = "b", role: String = "auditor", auth: String = "a") -> StaffLaunchReceipt {
        StaffLaunchReceipt(intentID: id, laneKey: key, pid: pid, processBirth: birth, role: role, authorizingLaneKey: auth)
    }

    private func launch(_ link: String, root: URL, now: Date? = nil, starter: FakeStarter = FakeStarter())
        -> (result: Result<StaffLaunchContext, StaffLaunchRefusal>, starter: FakeStarter, notices: [String]) {
        var notices: [String] = []
        let result = StaffLaunchRouter.handle(url(link), root: root, now: now ?? t0, starter: starter) { notices.append($0) }
        return (result, starter, notices)
    }

    private func assertRefused(_ link: String, root: URL, _ reason: StaffLaunchRefusal, now: Date? = nil,
                               file: StaticString = #filePath, line: UInt = #line) {
        let out = launch(link, root: root, now: now)
        XCTAssertEqual(out.result, .failure(reason), file: file, line: line)
        XCTAssertTrue(out.starter.calls.isEmpty, "no chat may start", file: file, line: line)
        XCTAssertEqual(out.notices, [reason.message], "self-describing notice", file: file, line: line)
        XCTAssertFalse(FileManager.default.fileExists(atPath: StaffLaunchReceipt.directory(root: root).path),
                       "no receipt directory", file: file, line: line)
    }

    private var link: String { "commandem://staff/launch?intent=\(intent)" }

    // MARK: the URL handler and the intent file

    func testUnknownIntentStartsNoChat() {
        assertRefused(link, root: makeRoot(), .missing)
    }

    func testLinkMustCarryOnlyAValidIntentID() throws {
        let root = makeRoot()
        try plant(root)
        setenv("COMMANDEM_STAFF_INTENT", intent, 1)
        defer { unsetenv("COMMANDEM_STAFF_INTENT") }
        assertRefused("commandem://staff/launch", root: root, .badLink)
        assertRefused("commandem://staff/launch?intent=\(intent)&role=auditor", root: root, .badLink)
        assertRefused("commandem://staff/launch?id=\(intent)", root: root, .badLink)
        assertRefused("commandem://staff/other?intent=\(intent)", root: root, .badLink)
        assertRefused("commandem://staff/launch?intent=ABCDEF0123456789abcdef0123456789", root: root, .invalidID)
        assertRefused("commandem://staff/launch?intent=0123", root: root, .invalidID)
    }

    func testExpiredIntentStartsNoChatAndNowEqualsExpiryCountsAsExpired() throws {
        let root = makeRoot()
        try plant(root)
        let expires = ISO8601DateFormatter().date(from: "2026-12-03T15:05:00Z")!
        assertRefused(link, root: root, .expired, now: expires)
        assertRefused(link, root: root, .expired, now: expires.addingTimeInterval(60))
        XCTAssertNotNil(try? launch(link, root: root, now: expires.addingTimeInterval(-1)).result.get())
    }

    func testFileNameAndIDMismatchIsRefused() throws {
        let root = makeRoot()
        try plant(root) { $0["intent_id"] = "ffffffffffffffffffffffffffffffff" }
        assertRefused(link, root: root, .idMismatch)
    }

    func testUnknownSchemaMalformedAndMissingFieldsAreRefused() throws {
        for (label, edit, reason): (String, (inout [String: Any]) -> Void, StaffLaunchRefusal) in [
            ("schema 2", { $0["schema_version"] = 2 }, .unknownSchema),
            ("schema string", { $0["schema_version"] = "1" }, .unknownSchema),
            ("schema bool", { $0["schema_version"] = true }, .unknownSchema),
            ("schema missing", { $0["schema_version"] = nil }, .unknownSchema),
            ("role missing", { $0["role"] = nil }, .missingField("role")),
            ("role empty", { $0["role"] = "" }, .missingField("role")),
            ("lane key missing", { $0["expected_lane_key"] = nil }, .missingField("expected_lane_key")),
            ("authorizing missing", { $0["authorizing_lane_key"] = nil }, .missingField("authorizing_lane_key")),
            ("board missing", { $0["board_id"] = nil }, .missingField("board_id")),
            ("project missing", { $0["project"] = nil }, .missingField("project")),
            ("prior missing", { $0["expected_prior_lane_key"] = nil }, .missingField("expected_prior_lane_key")),
            ("expiry unparsable", { $0["expires_at"] = "soon" }, .missingField("expires_at")),
            ("created unparsable", { $0["created_at"] = 5 }, .missingField("created_at")),
        ] {
            let root = makeRoot()
            try plant(root, edit: edit)
            assertRefused(link, root: root, reason)
            _ = label
        }
        let root = makeRoot()
        try plant(root)
        try Data("{ not json".utf8).write(to: StaffLaunchIntentStore.directory(root: root).appendingPathComponent(intent + ".json"))
        assertRefused(link, root: root, .malformed)
    }

    func testIntentFileThatIsNotPrivateIsRefusedWithNoContext() throws {
        for mode in [0o666, 0o644, 0o640, 0o620] {
            let root = makeRoot()
            try plant(root, fileMode: mode)
            assertRefused(link, root: root, .unsafeFile)
        }
        let open = makeRoot()
        try plant(open, dirMode: 0o777)
        assertRefused(link, root: open, .unsafeFile)
        // A symlink to a good file is not an intent file.
        let linked = makeRoot()
        try plant(linked, id: "ffffffffffffffffffffffffffffffff")
        let dir = StaffLaunchIntentStore.directory(root: linked)
        try FileManager.default.createSymbolicLink(at: dir.appendingPathComponent(intent + ".json"),
                                                   withDestinationURL: dir.appendingPathComponent("ffffffffffffffffffffffffffffffff.json"))
        assertRefused(link, root: linked, .unsafeFile)
    }

    func testValidIntentStartsTheSeatChatWithTheExactContext() throws {
        let root = makeRoot()
        try plant(root)
        let out = launch(link, root: root)
        let expected = StaffLaunchContext(intentID: intent, role: "auditor", laneKey: key,
                                          authorizingLaneKey: "Fixture\u{1}admiral")
        XCTAssertEqual(try out.result.get(), expected)
        XCTAssertEqual(out.starter.calls, [expected])
        XCTAssertTrue(out.notices.isEmpty)
    }

    func testChatThatCannotStartIsRefusedAndWritesNothing() throws {
        let root = makeRoot()
        try plant(root)
        let starter = FakeStarter(); starter.succeed = false
        let out = launch(link, root: root, starter: starter)
        XCTAssertEqual(out.result, .failure(.notStarted))
        XCTAssertEqual(out.notices, [StaffLaunchRefusal.notStarted.message])
        XCTAssertFalse(FileManager.default.fileExists(atPath: StaffLaunchReceipt.directory(root: root).path))
    }

    // MARK: first registration and the receipt

    private struct Run {
        var receipts: [StaffLaunchReceipt] = []
        var writes = 0
    }

    private func context(role: String = "auditor", laneKey: String? = nil) -> StaffLaunchContext {
        StaffLaunchContext(intentID: intent, role: role, laneKey: laneKey ?? key, authorizingLaneKey: "Fixture\u{1}admiral")
    }

    /// The real Binding on a private queue with injected ledger I/O.
    private func register(attach: Bool = true, rowKey: String? = nil, failWrites: Bool = false,
                          generation: @escaping () -> Bool = { true }, child: @escaping () -> Bool = { true },
                          updates: [Metadata] = [], reattach: Bool = false) -> Run {
        let queue = DispatchQueue(label: "staff-receipt.\(UUID().uuidString)")
        var run = Run()
        var entries: [Entry] = []
        let attachment = attach ? StaffLaunchAttachment(context: context(), isCurrentGeneration: generation,
                                                       sink: { run.receipts.append($0); return true }) : nil
        let binding = ChatProcessLedger.Binding(
            pid: pid, project: "Fixture", agent: "claude", preferenceKey: rowKey ?? key, address: "claude@fixture",
            initialMetadata: Metadata(state: "idle", preview: "start"), ownerPID: 1001, queue: queue,
            birthLookup: { [birth] p in p == 1001 ? "Thu Dec  3 09:00:00 2026" : birth },
            read: { entries }, write: { rows in
                run.writes += 1
                if failWrites { return false }
                entries = rows
                return true
            }, stillCurrent: child, staffLaunch: attachment)
        defer { binding.close(); queue.sync {} }
        func settle(_ b: ChatProcessLedger.Binding) {
            let done = expectation(description: "drained")
            b.drainForTesting { done.fulfill() }
            wait(for: [done], timeout: 5)
        }
        settle(binding)
        for update in updates { binding.update(update); settle(binding) }
        if reattach {
            // A reattach or adoption binds the same pid again with no launch context.
            let again = ChatProcessLedger.Binding(
                pid: pid, project: "Fixture", agent: "claude", preferenceKey: key, address: "claude@fixture",
                ownerPID: 1001, queue: queue, birthLookup: { [birth] _ in birth },
                read: { entries }, write: { rows in entries = rows; return true }, stillCurrent: { true })
            settle(again)
            again.update(Metadata(state: "busy", preview: "again")); settle(again)
        }
        return queue.sync { run }
    }

    func testLaunchWithNoContextWritesNoReceipt() {
        let run = register(attach: false, updates: [Metadata(state: "busy", preview: "x")])
        XCTAssertTrue(run.receipts.isEmpty)
        XCTAssertGreaterThan(run.writes, 0, "the ledger row itself still registers")
    }

    func testFirstRegistrationWritesExactlyOneReceiptWithLedgerPidAndBirth() {
        let run = register()
        XCTAssertEqual(run.receipts, [rcpt(intent, key: key, pid: Int(pid), birth: birth, role: "auditor", auth: "Fixture\u{1}admiral")])
    }

    func testMetadataUpdatesAndReattachWriteNothingMore() {
        let run = register(updates: [Metadata(state: "busy", preview: "a"), Metadata(state: "idle", preview: "b")],
                           reattach: true)
        XCTAssertEqual(run.receipts.count, 1)
    }

    func testFailedLedgerWriteStartupFailureAndGenerationChangeWriteNothing() {
        XCTAssertTrue(register(failWrites: true, updates: [Metadata(state: "busy", preview: "a")]).receipts.isEmpty)
        XCTAssertTrue(register(child: { false }).receipts.isEmpty, "startup failure: the child is gone")
        XCTAssertTrue(register(generation: { false }).receipts.isEmpty, "generation changed before registration")
    }

    func testRowForADifferentLaneKeyWritesNoReceipt() {
        XCTAssertTrue(register(rowKey: "Fixture\u{1}other").receipts.isEmpty)
        XCTAssertTrue(register(rowKey: nil).receipts.count == 1)
    }

    func testReceiptFromTheFixtureIntentIsByteIdenticalToTheSharedFixture() throws {
        let root = makeRoot()
        try plant(root)
        let loaded = try StaffLaunchIntentStore.load(id: intent, root: root, now: t0).get()
        let queue = DispatchQueue(label: "staff-receipt.fixture")
        var entries: [Entry] = []
        let binding = ChatProcessLedger.Binding(
            pid: pid, project: "Fixture", agent: "claude", preferenceKey: loaded.expectedLaneKey, address: "claude@fixture",
            ownerPID: 1001, queue: queue,
            birthLookup: { [birth] p in p == 1001 ? "Thu Dec  3 09:00:00 2026" : birth },
            read: { entries }, write: { entries = $0; return true }, stillCurrent: { true },
            staffLaunch: StaffLaunchAttachment(context: loaded.context, sink: { StaffLaunchReceipt.write($0, root: root) }))
        defer { binding.close(); queue.sync {} }
        let done = expectation(description: "drained")
        binding.drainForTesting { done.fulfill() }
        wait(for: [done], timeout: 5)
        let dir = StaffLaunchReceipt.directory(root: root)
        let file = dir.appendingPathComponent(intent + ".json")
        func mode(_ url: URL) throws -> Int {
            (try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? NSNumber)?.intValue ?? -1
        }
        XCTAssertEqual(try mode(dir), 0o700)
        XCTAssertEqual(try mode(file), 0o600)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir.path), [intent + ".json"], "no temp file left")
        XCTAssertEqual(try Data(contentsOf: file), try fixture("valid.json"))
    }

    func testReceiptValidation() {
        XCTAssertTrue(rcpt().isValid)
        for bad in ["", "ABCDEF0123456789abcdef0123456789", "0123456789abcdef0123456789abcde", "0123456789abcdef0123456789abcdefg"] {
            XCTAssertFalse(rcpt(bad).isValid, bad)
        }
        XCTAssertFalse(rcpt(pid: 0).isValid); XCTAssertFalse(rcpt(key: " ").isValid); XCTAssertFalse(rcpt(birth: "").isValid)
        XCTAssertFalse(rcpt(role: "").isValid); XCTAssertFalse(rcpt(auth: "").isValid)
        let root = makeRoot()
        XCTAssertFalse(StaffLaunchReceipt.write(rcpt("bad"), root: root))
        XCTAssertFalse(FileManager.default.fileExists(atPath: StaffLaunchReceipt.directory(root: root).path))
    }

    // MARK: security review 2026-12-03

    func testIntentLifetimeIsCappedAndCreatedAtCannotBeInTheFuture() throws {
        // expires - created: exactly 5 minutes passes (the fixture); one second more is refused.
        let long = makeRoot()
        try plant(long) { $0["expires_at"] = "2026-12-03T15:05:01Z" }
        assertRefused(link, root: long, .badLifetime)
        let backwards = makeRoot()
        try plant(backwards) { $0["created_at"] = "2026-12-03T15:06:00Z" }
        assertRefused(link, root: backwards, .badLifetime)
        // created_at more than 30 s after now is refused; within 30 s is allowed.
        let future = makeRoot()
        try plant(future) { $0["created_at"] = "2026-12-03T15:01:31Z"; $0["expires_at"] = "2026-12-03T15:04:00Z" }
        assertRefused(link, root: future, .badLifetime)
        let skewed = makeRoot()
        try plant(skewed) { $0["created_at"] = "2026-12-03T15:01:30Z"; $0["expires_at"] = "2026-12-03T15:04:00Z" }
        XCTAssertNotNil(try? launch(link, root: skewed).result.get())
    }

    func testIntentIsOneShotAndAReplayStartsNothing() throws {
        let root = makeRoot()
        try plant(root)
        let starter = FakeStarter()
        XCTAssertNotNil(try? launch(link, root: root, starter: starter).result.get())
        let replay = launch(link, root: root, starter: starter)
        XCTAssertEqual(replay.result, .failure(.missing))
        XCTAssertEqual(starter.calls.count, 1, "the second open starts no chat")
        // Renamed back before expiry: still refused once a receipt exists for the id.
        let dir = StaffLaunchIntentStore.directory(root: root)
        XCTAssertTrue(StaffLaunchReceipt.write(rcpt(intent), root: root))
        try plant(root)
        XCTAssertEqual(launch(link, root: root, starter: starter).result, .failure(.alreadyUsed))
        XCTAssertEqual(starter.calls.count, 1)
        _ = dir
    }

    func testReceiptIsNeverOverwrittenAndLeavesNoTempFile() throws {
        let root = makeRoot()
        XCTAssertTrue(StaffLaunchReceipt.write(rcpt(intent, pid: 111), root: root))
        let file = StaffLaunchReceipt.directory(root: root).appendingPathComponent(intent + ".json")
        let first = try Data(contentsOf: file)
        XCTAssertFalse(StaffLaunchReceipt.write(rcpt(intent, pid: 222), root: root), "a second receipt for the same intent")
        XCTAssertEqual(try Data(contentsOf: file), first)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: file.deletingLastPathComponent().path), [intent + ".json"])
    }

    func testReceiptWriteRefusesASymlinkedDirectoryAndNeverFollowsIt() throws {
        let root = makeRoot()
        let target = makeRoot()
        try FileManager.default.createDirectory(at: target, withIntermediateDirectories: true)
        let staff = root.appendingPathComponent("orchestration/staff", isDirectory: true)
        try FileManager.default.createDirectory(at: staff, withIntermediateDirectories: true)
        try FileManager.default.createSymbolicLink(at: staff.appendingPathComponent("launch-receipts"), withDestinationURL: target)
        XCTAssertFalse(StaffLaunchReceipt.write(rcpt(intent), root: root))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: target.path), [], "nothing written through the link")
    }

    func testIntentLoadRefusesHardLinksAndSymlinkedParents() throws {
        let root = makeRoot()
        try plant(root)
        let dir = StaffLaunchIntentStore.directory(root: root)
        try FileManager.default.linkItem(at: dir.appendingPathComponent(intent + ".json"),
                                         to: root.appendingPathComponent("elsewhere.json"))
        assertRefused(link, root: root, .unsafeFile)   // st_nlink == 2
        let swapped = makeRoot()
        let real = makeRoot()
        try plant(real)
        let staff = swapped.appendingPathComponent("orchestration/staff", isDirectory: true)
        try FileManager.default.createDirectory(at: staff, withIntermediateDirectories: true)
        try FileManager.default.createSymbolicLink(at: staff.appendingPathComponent("launch-intents"),
                                                   withDestinationURL: StaffLaunchIntentStore.directory(root: real))
        assertRefused(link, root: swapped, .unsafeFile)
        let readable = makeRoot()
        try plant(readable, fileMode: 0o400)
        assertRefused(link, root: readable, .unsafeFile)   // exactly 0600
    }

    func testLinkAcceptsOnlyTheExactForm() {
        let good = url(link)
        XCTAssertEqual(try? StaffLaunchRouter.intentID(from: good).get(), intent)
        for bad in [
            "commandem://staff/launch?intent=\(intent)#frag",
            "commandem://staff:8080/launch?intent=\(intent)",
            "commandem://user@staff/launch?intent=\(intent)",
            "commandem://user:pw@staff/launch?intent=\(intent)",
            "commandem://staff/launch/?intent=\(intent)",
            "commandem://staff//launch?intent=\(intent)",
            "commandem://staff/launch/extra?intent=\(intent)",
            "commandem://staff/launch?intent=\(intent)&intent=\(intent)",
            "commandem://staff/launch?intent=\(intent)&x=1",
            "commandem://staff/launch?intent=%30123456789abcdef0123456789abcdef",
            "commandem://staff/launch?intent=\(intent)%20",
            "commandem://staff/launch?intent=\(intent)?",
            "commandem://STAFF/launch?intent=\(intent)",
            "COMMANDEM://staff/launch?intent=\(intent)",
            "commandem://staff/launch?",
            "commandem://staff/launch",
        ] {
            XCTAssertThrowsError(try StaffLaunchRouter.intentID(from: url(bad)).get(), bad)
        }
    }

    func testSharedFixtureMismatchesDifferFromTheLedgerRow() throws {
        struct Receipt: Decodable { let pid: Int; let process_birth: String }
        struct Row: Decodable { let pid: Int; let lstart: String }
        let dec = JSONDecoder()
        let row = try dec.decode(Row.self, from: fixture("ledger_row.json"))
        let valid = try dec.decode(Receipt.self, from: fixture("valid.json"))
        let badPID = try dec.decode(Receipt.self, from: fixture("mismatch_pid.json"))
        let badBirth = try dec.decode(Receipt.self, from: fixture("mismatch_birth.json"))
        XCTAssertEqual(valid.pid, row.pid); XCTAssertEqual(valid.process_birth, row.lstart)
        XCTAssertNotEqual(badPID.pid, row.pid); XCTAssertEqual(badPID.process_birth, row.lstart)
        XCTAssertEqual(badBirth.pid, row.pid); XCTAssertNotEqual(badBirth.process_birth, row.lstart)
    }
}
