import Foundation
import XCTest
@testable import CommandemMenuBar

// App side of internal/outbox. Pure file + policy tests: no notification
// center, no osascript, no real support dir (every file is a temp URL and the
// delivery sink is injected).
final class NotificationOutboxTests: XCTestCase {
    private var dir: URL!
    private var file: URL!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    override func setUpWithError() throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("outbox-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        file = dir.appendingPathComponent(NotificationOutbox.fileName)
        NotificationOutboxWatch.fileOverride = file
        NotificationOutboxWatch.resetForTesting()
    }

    override func tearDown() {
        NotificationOutboxWatch.fileOverride = nil
        NotificationOutboxWatch.resetForTesting()
        try? FileManager.default.removeItem(at: dir)
    }

    private func iso(_ d: Date) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.string(from: d)
    }

    private func noteLine(id: String, kind: String, level: String, age: TimeInterval = 5,
                          destination: String = "notifications", project: String = "") -> String {
        var o: [String: Any] = ["v": 1, "type": "note", "id": id, "ts": iso(now.addingTimeInterval(-age)),
                                "kind": kind, "level": level, "title": "T-\(id)", "body": "B-\(id)",
                                "destination": destination]
        if !project.isEmpty { o["project"] = project }
        return String(data: try! JSONSerialization.data(withJSONObject: o, options: [.sortedKeys]), encoding: .utf8)!
    }

    private func write(_ lines: [String], torn: String? = nil) throws {
        var s = lines.joined(separator: "\n") + "\n"
        if let torn { s += torn }
        try s.write(to: file, atomically: true, encoding: .utf8)
    }

    private func drain(_ defaults: any NotificationPreferenceStore = MemoryDefaults()) -> [OutboxPost] {
        var posts: [OutboxPost] = []
        NotificationOutboxWatch.tick(now: now, defaults: defaults) { posts.append($0) }
        return posts
    }

    // Exactly once, including across a relaunch.
    func testNoteIsPostedOnceAndNotAgainAfterRelaunch() throws {
        try write([noteLine(id: "a", kind: "cli_health", level: "quiet")])
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:a"])
        XCTAssertTrue(drain().isEmpty, "second tick")
        NotificationOutboxWatch.resetForTesting() // a relaunch has no memory but the file
        XCTAssertTrue(drain().isEmpty, "relaunch must not repost a claimed note")
    }

    func testNoteGoClaimedViaOsascriptIsNeverPostedByTheApp() throws {
        let claim = #"{"by":"osascript","id":"a","ts":"2026-11-04T12:00:00Z","type":"claim","v":1}"#
        try write([noteLine(id: "a", kind: "sign_in_expired", level: "alert"), claim])
        XCTAssertTrue(drain().isEmpty)
    }

    func testTwoConsumersCannotBothClaimTheSameNote() throws {
        try write([noteLine(id: "a", kind: "cli_health", level: "quiet")])
        let first = NotificationOutbox.claimPending(file: file, now: now)
        let second = NotificationOutbox.claimPending(file: file, now: now)
        XCTAssertEqual(first.map(\.id), ["a"])
        XCTAssertTrue(second.isEmpty)
    }

    func testTornTailIsSkippedAndTheClaimStartsAFreshLine() throws {
        try write([noteLine(id: "a", kind: "cli_health", level: "quiet")], torn: #"{"v":1,"type":"note","id":"b","tit"#)
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:a"])
        // The claim line must be parseable (not glued to the torn fragment).
        let data = try Data(contentsOf: file)
        XCTAssertTrue(NotificationOutbox.unclaimed(in: data).isEmpty)
        // A note Go appends later is still seen.
        var s = String(data: data, encoding: .utf8)!
        s += noteLine(id: "c", kind: "cli_health", level: "quiet") + "\n"
        try s.write(to: file, atomically: true, encoding: .utf8)
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:c"])
    }

    // Policy.
    func testAlertLevelBannersAndQuietLevelIsPassiveUnderTheDefaultPolicy() throws {
        try write([noteLine(id: "s", kind: "sign_in_expired", level: "alert"),
                   noteLine(id: "c", kind: "deployment_cap", level: "alert"),
                   noteLine(id: "h", kind: "cli_health", level: "quiet"),
                   noteLine(id: "v", kind: "claude_version", level: "quiet"),
                   noteLine(id: "d", kind: "directive_sync", level: "quiet"),
                   noteLine(id: "x", kind: "screenshot", level: "quiet", destination: "")])
        let byID = Dictionary(uniqueKeysWithValues: drain().map { ($0.identifier, $0) })
        for id in ["s", "c"] {
            XCTAssertEqual(byID["commandem-outbox:" + id]?.presentation.passive, false, "\(id) must banner")
        }
        for id in ["h", "v", "d", "x"] {
            XCTAssertEqual(byID["commandem-outbox:" + id]?.presentation.passive, true, "\(id) must be quiet")
        }
        XCTAssertNil(byID["commandem-outbox:x"]?.destination, "no destination means a click only activates the app")
        XCTAssertEqual(byID["commandem-outbox:s"]?.destination, "notifications")
    }

    func testInterruptsAllRestoresBannersForQuietKinds() {
        let note = OutboxNote(type: "note", id: "d", ts: iso(now), kind: "directive_sync", level: "quiet", title: "T")
        let before = PrefsSync.interruptsMode
        defer { PrefsSync.interruptsMode = before }
        PrefsSync.interruptsMode = "approvals"
        XCTAssertEqual(NotificationOutbox.post(for: note, now: now, defaults: MemoryDefaults())?.presentation.passive, true)
        PrefsSync.interruptsMode = "all"
        XCTAssertEqual(NotificationOutbox.post(for: note, now: now, defaults: MemoryDefaults())?.presentation.passive, false,
                       "the ordinary interrupt policy applies to quiet-level notes")
    }

    func testExplicitOffMutesEvenAnAlert() {
        let note = OutboxNote(type: "note", id: "s", ts: iso(now), kind: "sign_in_expired", level: "alert", title: "T")
        let defaults = MemoryDefaults()
        defaults.set("off", forKey: NotificationPreferences.deliveryKey(.update))
        XCTAssertNil(NotificationOutbox.post(for: note, now: now, defaults: defaults))
    }

    func testBannerMasterSwitchOffDowngradesAnAlertToQuiet() {
        let note = OutboxNote(type: "note", id: "s", ts: iso(now), kind: "sign_in_expired", level: "alert", title: "T")
        let defaults = MemoryDefaults()
        defaults.set(false, forKey: NotificationPreferences.bannerKey)
        XCTAssertEqual(NotificationOutbox.post(for: note, now: now, defaults: defaults)?.presentation.passive, true)
    }

    // Age bounds.
    func testStaleNotesAreQuietAndAncientNotesAreDroppedButBothAreClaimed() throws {
        try write([noteLine(id: "old", kind: "sign_in_expired", level: "alert", age: NotificationOutbox.staleAfter + 60),
                   noteLine(id: "ancient", kind: "sign_in_expired", level: "alert", age: NotificationOutbox.dropAfter + 60),
                   noteLine(id: "fresh", kind: "sign_in_expired", level: "alert", age: 30)])
        let byID = Dictionary(uniqueKeysWithValues: drain().map { ($0.identifier, $0) })
        XCTAssertEqual(byID["commandem-outbox:old"]?.presentation.passive, true, "stale alert must not banner on relaunch")
        XCTAssertNil(byID["commandem-outbox:ancient"], "dropped by the age rule")
        XCTAssertEqual(byID["commandem-outbox:fresh"]?.presentation.passive, false)
        XCTAssertTrue(NotificationOutbox.unclaimed(in: try Data(contentsOf: file)).isEmpty,
                      "a dropped note must still be claimed, or it would be reconsidered forever")
    }

    // Destination routing: the destination Go wrote reaches the manager, and the
    // existing router maps it to the right place.
    func testDestinationsRouteToTheRightWindowCommand() throws {
        try write([noteLine(id: "n", kind: "claude_version", level: "quiet", destination: "notifications")])
        let post = try XCTUnwrap(drain().first)
        XCTAssertEqual(NotificationDestination.route(destination: post.destination, reference: post.reference, project: post.project),
                       .windowCommand("notifications"))
        let withProject = OutboxNote(type: "note", id: "p", ts: iso(now), kind: "cli_health", level: "quiet",
                                     title: "T", destination: "project-diff", project: "api")
        let p2 = try XCTUnwrap(NotificationOutbox.post(for: withProject, now: now, defaults: MemoryDefaults()))
        XCTAssertEqual(NotificationDestination.route(destination: p2.destination, reference: p2.reference, project: p2.project),
                       .projectTab("api", .diff))
    }

    func testBatchLeavesTheRestForTheNextTick() throws {
        let lines = (0..<(NotificationOutbox.batch + 5)).map { noteLine(id: "n\($0)", kind: "cli_health", level: "quiet") }
        try write(lines)
        XCTAssertEqual(drain().count, NotificationOutbox.batch)
        XCTAssertEqual(drain().count, 5)
        XCTAssertTrue(drain().isEmpty)
    }

    // The presence signal Go reads.
    func testAppPresenceHoldsALockGoCanSee() throws {
        let fd = AppPresence.acquire(in: dir, retries: 1)
        XCTAssertGreaterThanOrEqual(fd, 0)
        let probe = open(dir.appendingPathComponent(NotificationOutbox.presenceFileName).path, O_RDONLY)
        defer { close(probe) }
        XCTAssertNotEqual(flock(probe, LOCK_EX | LOCK_NB), 0, "held: a Go probe must fail to take it")
        close(fd) // process exit drops the lock
        XCTAssertEqual(flock(probe, LOCK_EX | LOCK_NB), 0, "released: the app no longer looks running")
        flock(probe, LOCK_UN)
    }
}

private final class MemoryDefaults: NotificationPreferenceStore {
    private var values: [String: Any] = [:]
    func object(forKey key: String) -> Any? { values[key] }
    func string(forKey key: String) -> String? { values[key] as? String }
    func bool(forKey key: String) -> Bool { values[key] as? Bool ?? false }
    func set(_ value: Any?, forKey key: String) { values[key] = value }
}
