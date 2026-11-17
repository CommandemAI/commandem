import Foundation
import XCTest
@testable import CommandemMenuBar

// App side of internal/outbox. Pure file + policy tests: no notification
// center, no osascript, no real support dir (every file is a temp URL and the
// delivery sink is injected).
@MainActor
final class NotificationOutboxTests: XCTestCase {
    private var dir: URL!
    private var file: URL!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private var nativeReady = true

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
        NotificationOutboxWatch.tick(now: now, defaults: defaults, nativeReady: { self.nativeReady }) { posts.append($0) }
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

    func testNoteAppendedAfterUnlockIsSeenOnNextTick() throws {
        try write([noteLine(id: "a", kind: "sign_in_expired", level: "alert")])
        var appendError: Error?
        NotificationOutboxWatch.afterClaimForTesting = {
            NotificationOutboxWatch.afterClaimForTesting = nil
            do {
                let lockFD = open(self.file.path + ".lck", O_CREAT | O_RDWR, 0o600)
                guard lockFD >= 0 else { throw CocoaError(.fileWriteUnknown) }
                defer { close(lockFD) }
                guard flock(lockFD, LOCK_EX) == 0 else { throw CocoaError(.fileWriteUnknown) }
                defer { flock(lockFD, LOCK_UN) }
                let handle = try FileHandle(forWritingTo: self.file)
                defer { try? handle.close() }
                try handle.seekToEnd()
                try handle.write(contentsOf: Data((self.noteLine(id: "b", kind: "deployment_cap", level: "alert") + "\n").utf8))
            } catch { appendError = error }
        }
        let first = drain()
        XCTAssertNil(appendError)
        XCTAssertEqual(first.map(\.identifier), ["commandem-outbox:a"])
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:b"], "new producer bytes cannot be included in the already-processed signature")
        XCTAssertTrue(drain().isEmpty, "both claims stay at most once")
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
        let note = OutboxNote(v: 1, type: "note", id: "d", ts: iso(now), kind: "directive_sync", level: "quiet", title: "T")
        let before = PrefsSync.interruptsMode
        defer { PrefsSync.interruptsMode = before }
        PrefsSync.interruptsMode = "approvals"
        XCTAssertEqual(NotificationOutbox.post(for: note, now: now, defaults: MemoryDefaults())?.presentation.passive, true)
        PrefsSync.interruptsMode = "all"
        XCTAssertEqual(NotificationOutbox.post(for: note, now: now, defaults: MemoryDefaults())?.presentation.passive, false,
                       "the ordinary interrupt policy applies to quiet-level notes")
    }

    // Updates set to Off (to silence screenshot and CLI noise) must not lose
    // sign-in expired or deployment cap, which share the Update kind.
    func testUpdatesOffMutesQuietNotesButNotAlerts() {
        let defaults = MemoryDefaults()
        defaults.set("off", forKey: NotificationPreferences.deliveryKey(.update))
        let alert = OutboxNote(v: 1, type: "note", id: "s", ts: iso(now), kind: "sign_in_expired", level: "alert", title: "T")
        let quiet = OutboxNote(v: 1, type: "note", id: "q", ts: iso(now), kind: "screenshot", level: "quiet", title: "T")
        XCTAssertEqual(NotificationOutbox.post(for: alert, now: now, defaults: defaults)?.presentation.passive, false)
        XCTAssertNil(NotificationOutbox.post(for: quiet, now: now, defaults: defaults))
    }

    func testBannerMasterSwitchOffDowngradesAnAlertToQuiet() {
        let note = OutboxNote(v: 1, type: "note", id: "s", ts: iso(now), kind: "sign_in_expired", level: "alert", title: "T")
        let defaults = MemoryDefaults()
        defaults.set(false, forKey: NotificationPreferences.bannerKey)
        XCTAssertEqual(NotificationOutbox.post(for: note, now: now, defaults: defaults)?.presentation.passive, true)
    }

    // Age bounds.
    func testStaleNotesAreQuietAndAncientNotesAreDroppedButBothAreClaimed() throws {
        try write([noteLine(id: "old", kind: "sign_in_expired", level: "alert", age: NotificationOutbox.alertStaleAfter + 60),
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
        let withProject = OutboxNote(v: 1, type: "note", id: "p", ts: iso(now), kind: "cli_health", level: "quiet",
                                     title: "T", destination: "project-diff", project: "api")
        let p2 = try XCTUnwrap(NotificationOutbox.post(for: withProject, now: now, defaults: MemoryDefaults()))
        XCTAssertEqual(NotificationDestination.route(destination: p2.destination, reference: p2.reference, project: p2.project),
                       .projectTab("api", .diff))
    }

    func testBatchLeavesTheRestForTheNextTick() throws {
        let lines = (0..<(NotificationOutbox.batch + 5)).map { noteLine(id: "n\($0)", kind: "cli_health", level: "quiet") }
        try write(lines)
        // The first tick claims `batch` notes: the first five stay individual
        // and the rest of that kind collapse to one summary.
        XCTAssertEqual(drain().count, NotificationOutbox.freshIndividualPerKind + 1)
        XCTAssertEqual(drain().count, 5, "the remainder is read on the next tick")
        XCTAssertTrue(drain().isEmpty)
    }

    // An alert-level note Go left for a running app that then exited keeps its
    // alert level far longer than a quiet note's 15 minutes.
    func testUnclaimedAlertKeepsItsLevelPastTheQuietBoundThenGoesQuiet() throws {
        try write([noteLine(id: "two-hours", kind: "sign_in_expired", level: "alert", age: 2 * 3600),
                   noteLine(id: "two-days", kind: "deployment_cap", level: "alert", age: 48 * 3600)])
        let byID = Dictionary(uniqueKeysWithValues: drain().map { ($0.identifier, $0) })
        XCTAssertEqual(byID["commandem-outbox:two-hours"]?.presentation.passive, false)
        XCTAssertEqual(byID["commandem-outbox:two-days"]?.presentation.passive, true)
    }

    // If native notifications are not authorized, a quiet note cannot be shown:
    // it must stay unclaimed (not claimed and lost). An alert still claims (the
    // manager falls back to a system banner).
    func testQuietNoteIsNotClaimedWhenNativeIsNotReadyButAlertIs() throws {
        try write([noteLine(id: "q", kind: "cli_health", level: "quiet"),
                   noteLine(id: "a", kind: "sign_in_expired", level: "alert")])
        nativeReady = false
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:a"])
        XCTAssertEqual(NotificationOutbox.unclaimed(in: try Data(contentsOf: file)).map(\.id), ["q"])
        nativeReady = true
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:q"], "retried once ready")
    }

    // A relaunch after a long absence must not flood Notification Center.
    func testStaleQuietNotesCollapseToOneSummaryPerKindAndAlertsStayIndividual() throws {
        var lines = (0..<300).map { noteLine(id: "h\($0)", kind: "cli_health", level: "quiet", age: 3600 + Double($0)) }
        lines += (0..<40).map { noteLine(id: "v\($0)", kind: "claude_version", level: "quiet", age: 7200 + Double($0)) }
        lines += [noteLine(id: "s1", kind: "sign_in_expired", level: "alert", age: 3600),
                  noteLine(id: "s2", kind: "sign_in_expired", level: "alert", age: 3700)]
        try write(lines)
        let posts = drain()
        XCTAssertEqual(posts.count, 4, "2 summaries + 2 individual alerts, got \(posts.map(\.title))")
        XCTAssertEqual(Set(posts.map(\.title)), ["300 older notes", "40 older notes", "T-s1", "T-s2"])
        for p in posts where p.title.hasSuffix("older notes") {
            XCTAssertTrue(p.presentation.passive, "a summary is always quiet")
            XCTAssertEqual(p.destination, "notifications", "latest stays reachable")
        }
        XCTAssertTrue(NotificationOutbox.unclaimed(in: try Data(contentsOf: file)).isEmpty)
    }

    func testMoreThanFiveFreshQuietNotesOfOneKindCollapseTheOverflow() throws {
        try write((0..<8).map { noteLine(id: "n\($0)", kind: "screenshot", level: "quiet", age: Double($0)) })
        let posts = drain()
        XCTAssertEqual(posts.count, NotificationOutbox.freshIndividualPerKind + 1)
        XCTAssertEqual(posts.filter { $0.title.hasSuffix("older notes") }.count, 1)
    }

    func testFutureSchemaAndUnversionedLinesAreSkipped() throws {
        let future = #"{"v":2,"type":"note","id":"f","ts":"2026-11-04T12:00:00Z","kind":"cli_health","title":"x"}"#
        let bare = #"{"type":"note","id":"b","kind":"cli_health","title":"x"}"#
        try write([future, bare, noteLine(id: "ok", kind: "cli_health", level: "quiet")])
        XCTAssertEqual(drain().map(\.identifier), ["commandem-outbox:ok"])
    }

    func testTitleAndBodyAreBoundedOnTheAppSideToo() {
        let note = OutboxNote(v: 1, type: "note", id: "big", ts: iso(now), kind: "cli_health", level: "quiet",
                              title: String(repeating: "t", count: 5000), body: String(repeating: "b", count: 50_000))
        let p = NotificationOutbox.post(for: note, now: now, defaults: MemoryDefaults())
        XCTAssertEqual(p?.title.count, NotificationOutbox.maxTitle)
        XCTAssertEqual(p?.body.count, NotificationOutbox.maxBody)
    }

    func testDevInstancesNeverClaimRealNotes() {
        XCTAssertFalse(NotificationOutboxWatch.isDevInstance([:]))
        for name in ["SNAPSHOT", "LIVE_SNAPSHOT", "SOAK"] {
            XCTAssertTrue(NotificationOutboxWatch.isDevInstance(["COMMANDEM_" + name: "1"]), name)
            XCTAssertTrue(NotificationOutboxWatch.isDevInstance(["POLARIS_" + name: "1"]), name)
        }
        XCTAssertTrue(NotificationOutboxWatch.isDevInstance(["XCTestConfigurationFilePath": "/x"]))
    }

    // Through the real stream handler: a plan awaiting approval interrupts, a
    // tool approval keeps its own path, and a failed deploy interrupts.
    private func streamFixture() -> (CommandemModel, CommandemStream) {
        let suite = "test.outbox-stream." + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        return (model, CommandemStream(model: model, diagnosticsSink: { _ in }))
    }

    private func snapshotLine(action: String?) -> Data {
        let act = action.map { #","action":{"kind":"\#($0)","ref":"api","label":"x"}"# } ?? ""
        return Data(#"{"event":"snapshot","projects":[{"name":"api","working_dir":"/tmp/api","bucket":"attention"\#(act)}]}"#.utf8)
    }

    func testPlanAwaitingApprovalPostsThePlanKindAndInterruptsByDefault() {
        let (_, stream) = streamFixture()
        var seen: [NotificationManager.PostRequest] = []
        NotificationManager.postInterceptor = { seen.append($0) }
        defer { NotificationManager.postInterceptor = nil }
        stream.handle(line: snapshotLine(action: "approve"))
        stream.handle(line: Data(#"{"event":"attention_enter","project":"api"}"#.utf8))
        XCTAssertEqual(seen.map(\.kind), [.plan])
        XCTAssertEqual(seen.first?.destination, NotificationDestination.inbox)
        let before = PrefsSync.interruptsMode
        defer { PrefsSync.interruptsMode = before }
        PrefsSync.interruptsMode = "approvals"
        XCTAssertTrue(NotificationPreferences.interrupts(.plan, defaults: MemoryDefaults()))
        XCTAssertFalse(NotificationPreferences.interrupts(.attention, defaults: MemoryDefaults()))
    }

    private func planSnapshotLine(phase: String, run: String = "r1", stale: Bool = false) throws -> Data {
        try JSONSerialization.data(withJSONObject: ["event": "snapshot", "stale": stale,
            "projects": [["name": "api", "working_dir": "/tmp/api", "bucket": "attention",
                "action": ["kind": "check", "ref": "api", "label": "Check"],
                "agent": ["phase": phase, "run_id": run, "task": "synthetic plan"]]]])
    }

    func testPlanPhaseWinsOverUnrelatedSuggestedAction() throws {
        let (_, stream) = streamFixture()
        var seen: [NotificationManager.PostRequest] = []
        NotificationManager.postInterceptor = { seen.append($0) }
        defer { NotificationManager.postInterceptor = nil }
        stream.handle(line: try planSnapshotLine(phase: "awaiting-approval"))
        XCTAssertTrue(seen.isEmpty, "first snapshot seeds the reconnect baseline without alerting")
        stream.handle(line: Data(#"{"event":"attention_enter","project":"api"}"#.utf8))
        XCTAssertEqual(seen.map(\.kind), [.plan])
        XCTAssertTrue(seen.first?.body.contains("plan awaiting approval") == true)
    }

    func testNewPlanNotifiesInsideExistingAttentionEpisodeOncePerRun() throws {
        let (_, stream) = streamFixture()
        var seen: [NotifKind] = []
        NotificationManager.postInterceptor = { seen.append($0.kind) }
        defer { NotificationManager.postInterceptor = nil }
        stream.handle(line: try planSnapshotLine(phase: "planning"))
        stream.handle(line: Data(#"{"event":"attention_enter","project":"api"}"#.utf8))
        XCTAssertEqual(seen, [.attention])
        stream.handle(line: try planSnapshotLine(phase: "awaiting-approval"))
        stream.handle(line: try planSnapshotLine(phase: "awaiting-approval"))
        stream.handle(line: Data(#"{"event":"attention_enter","project":"api"}"#.utf8))
        XCTAssertEqual(seen, [.attention, .plan], "pending plan is separate from the unrelated attention episode")
        stream.handle(line: try planSnapshotLine(phase: "awaiting-approval", run: "r2"))
        XCTAssertEqual(seen, [.attention, .plan, .plan], "another run genuinely needs review")
        stream.handle(line: try planSnapshotLine(phase: "awaiting-approval", run: "r3", stale: true))
        XCTAssertEqual(seen.count, 3, "cached evidence cannot cause a new alert")
        stream.handle(line: try planSnapshotLine(phase: "awaiting-approval", run: "r3"))
        XCTAssertEqual(seen.count, 4)
    }

    func testOtherAttentionKindsStayQuiet() {
        for action in ["open", "review", "check", "monitor"] {
            let (_, stream) = streamFixture()
            var seen: [NotifKind] = []
            NotificationManager.postInterceptor = { seen.append($0.kind) }
            stream.handle(line: snapshotLine(action: action))
            stream.handle(line: Data(#"{"event":"attention_enter","project":"api"}"#.utf8))
            NotificationManager.postInterceptor = nil
            XCTAssertEqual(seen, [.attention], action)
        }
    }

    func testFailedDeployInterruptsThroughTheStreamHandler() {
        let (_, stream) = streamFixture()
        var seen: [NotifKind] = []
        NotificationManager.postInterceptor = { seen.append($0.kind) }
        defer { NotificationManager.postInterceptor = nil }
        stream.handle(line: Data(#"{"event":"deploy_failed","project":"api","version":"v1","receipt_ts":"2026-11-04T01:00:00Z"}"#.utf8))
        XCTAssertEqual(seen, [.deployFailed])
        let before = PrefsSync.interruptsMode
        defer { PrefsSync.interruptsMode = before }
        PrefsSync.interruptsMode = "approvals"
        XCTAssertTrue(NotificationPreferences.interrupts(.deployFailed, defaults: MemoryDefaults()))
    }

    // The presence signal Go reads.
    func testPresenceLockIsCloseOnExecAndNotInheritedByAChild() throws {
        let fd = AppPresence.acquire(in: dir, retries: 1)
        XCTAssertGreaterThanOrEqual(fd, 0)
        XCTAssertNotEqual(fcntl(fd, F_GETFD) & FD_CLOEXEC, 0, "FD_CLOEXEC must be set explicitly")
        // A real child spawned while the lock is held (posix_spawn inherits
        // every descriptor that is not close-on-exec).
        var pid: pid_t = 0
        let argv: [UnsafeMutablePointer<CChar>?] = [strdup("/bin/sleep"), strdup("30"), nil]
        defer { argv.forEach { free($0) } }
        XCTAssertEqual(posix_spawn(&pid, "/bin/sleep", nil, nil, argv, environ), 0)
        defer { kill(pid, SIGKILL); var st: Int32 = 0; waitpid(pid, &st, 0) }
        close(fd) // the "app" exits; the child is still alive
        let probe = open(dir.appendingPathComponent(NotificationOutbox.presenceFileName).path, O_RDONLY)
        defer { close(probe) }
        XCTAssertEqual(flock(probe, LOCK_EX | LOCK_NB), 0,
                       "a surviving child must not keep the lock, or Go would think the app is open forever")
        flock(probe, LOCK_UN)
    }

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
