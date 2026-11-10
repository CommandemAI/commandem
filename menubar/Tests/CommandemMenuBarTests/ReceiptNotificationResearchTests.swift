import CryptoKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Explicit research only. Traverses the production refresh/capture/adapter/
/// merge/visibility/count path. No pane mount, OS delivery, or provider claim.
/// Captured Go Inbox bytes came from `inbox --json`; this replays those bytes
/// through actual background `inbox --json --no-prs` adapter invocation. It
/// does not claim Go emitted them in response to the latter argv.
@MainActor
final class ReceiptNotificationResearchTests: XCTestCase {
    private struct SavedCall: Decodable {
        let surface: String
        let exit: Int32
        let stdout: String
        let stderr: String
    }
    private struct SavedRow: Decodable { let calls: [SavedCall] }
    private struct Reply: Codable {
        var stdout: String
        var stderr: String = ""
        var exit: Int32 = 0
    }
    private struct Frame: Encodable {
        let ordinal: Int
        let replies: [String: Reply]
    }
    private struct Invocation: Decodable {
        let ordinal: Int
        let argv: [String]
        let matched: Bool
        let stdout_sha256: String
        let stderr_sha256: String
        let exit: Int32
    }
    private final class Memory: NotificationPreferenceStore {
        private var values: [String: Any] = [:]
        init() {
            // signature() enumerates every kind. Explicitly seed every key so
            // no defaultDelivery() fallback reads PrefsSync.interruptsMode.
            for kind in NotifKind.allCases {
                values[NotificationPreferences.deliveryKey(kind)] = NotificationDelivery.silent.rawValue
            }
            for key in [NotificationPreferences.feedKey, NotificationPreferences.badgeKey,
                        NotificationPreferences.bannerKey, NotificationPreferences.soundKey] {
                values[key] = true
            }
        }
        func object(forKey key: String) -> Any? { values[key] }
        func string(forKey key: String) -> String? { values[key] as? String }
        func bool(forKey key: String) -> Bool { values[key] as? Bool ?? false }
        func set(_ value: Any?, forKey key: String) { values[key] = value }
    }

    @MainActor
    private final class Fixture {
        let root: URL
        let payloads: URL
        let executable: URL
        let memory: Memory
        let store: NotificationCenterStore
        let model: CommandemModel
        private var ordinal = 0

        init() throws {
            let env = ProcessInfo.processInfo.environment
            guard env["COMMANDEM_RECEIPT_NOTIFICATION_RESEARCH"] == "1" else {
                throw XCTSkip("explicit private notification research only")
            }
            // These are process launch requirements, not setenv mutations.
            // Snapshot suppresses all native/fallback side effects if a trap
            // is accidentally removed. Private-demo disables the exec perf
            // marker lookup and any owner-home perf logging.
            guard env["COMMANDEM_SNAPSHOT"] == "1", env["COMMANDEM_PRIVATE_DEMO"] == "1",
                  let source = env["COMMANDEM_RECEIPT_RESEARCH_OUTPUT"],
                  let destination = env["COMMANDEM_RECEIPT_NOTIFICATION_OUTPUT"] else {
                throw NSError(domain: "ReceiptNotificationResearch", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "missing isolated caller contract"])
            }
            payloads = URL(fileURLWithPath: source).appendingPathComponent("surface-payloads")
            let fixtureRoot = URL(fileURLWithPath: destination).appendingPathComponent("case-" + UUID().uuidString)
            root = fixtureRoot
            try FileManager.default.createDirectory(at: fixtureRoot, withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
            let replayURL = fixtureRoot.appendingPathComponent("replay.py")
            executable = replayURL
            guard FileManager.default.isExecutableFile(atPath: "/usr/bin/python3") else {
                throw NSError(domain: "ReceiptNotificationResearch", code: 2,
                              userInfo: [NSLocalizedDescriptionKey: "private replay requires /usr/bin/python3"])
            }
            try Data(Self.replay.utf8).write(to: replayURL)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: replayURL.path)
            let fixtureMemory = Memory()
            memory = fixtureMemory
            let center = NotificationCenterStore(defaults: fixtureMemory)
            store = center
            center.directiveSyncModeForTesting = "off" // sole proposed DEBUG seam
            let fixtureModel = CommandemModel(notificationCenter: center, synchronizeManifestPreferences: false,
                                              manifestMirrorSync: { _ in })
            model = fixtureModel
            fixtureModel.commandemPath = replayURL.path
        }

        func saved(_ name: String) throws -> Reply {
            let row = try JSONDecoder().decode(SavedRow.self,
                from: Data(contentsOf: payloads.appendingPathComponent(name + ".json")))
            let call = try XCTUnwrap(row.calls.first { $0.surface == "inbox" })
            return Reply(stdout: call.stdout, stderr: call.stderr, exit: call.exit)
        }

        func changed(_ original: Reply, _ change: (inout [String: Any]) -> Void) throws -> Reply {
            var report = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(original.stdout.utf8)) as? [String: Any])
            var items = try XCTUnwrap(report["items"] as? [[String: Any]])
            XCTAssertEqual(items.count, 1, "controlled derivative requires one actual source row")
            var first = try XCTUnwrap(items.first)
            change(&first)
            items[0] = first
            report["items"] = items
            var result = original
            result.stdout = String(decoding: try JSONSerialization.data(withJSONObject: report, options: [.sortedKeys]), as: UTF8.self)
            return result
        }

        @discardableResult
        func refresh(_ inbox: Reply, board: Reply = Reply(stdout: #"{"scope":"fixture","messages":[]}"#),
                     denial: Reply = Reply(stdout: #"{"audit":[]}"#)) async throws -> [NotifItem] {
            ordinal += 1
            let replies = ["inbox --json --no-prs": inbox, "board --unread --json": board,
                           "policy audit 20 --json": denial]
            let frame = Frame(ordinal: ordinal, replies: replies)
            let manifest = root.appendingPathComponent("frame.json")
            try JSONEncoder().encode(frame).write(to: manifest, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: manifest.path)
            await store.refresh(model: model, force: true, includePRs: false)
            let lines = try String(contentsOf: root.appendingPathComponent("calls.jsonl"), encoding: .utf8)
            let calls = try lines.split(separator: "\n").map {
                try JSONDecoder().decode(Invocation.self, from: Data($0.utf8))
            }.filter { $0.ordinal == ordinal }
            XCTAssertEqual(calls.count, 3, "exactly one real adapter call per declared source")
            XCTAssertEqual(Set(calls.map { $0.argv.joined(separator: " ") }), Set(replies.keys))
            for call in calls {
                XCTAssertTrue(call.matched, "undeclared subprocess argv invalidates the study")
                let expected = try XCTUnwrap(replies[call.argv.joined(separator: " ")])
                XCTAssertEqual(call.stdout_sha256, Self.hash(expected.stdout))
                XCTAssertEqual(call.stderr_sha256, Self.hash(expected.stderr))
                XCTAssertEqual(call.exit, expected.exit)
            }
            XCTAssertFalse(store.loading)
            XCTAssertEqual(model.notificationCount, store.count(model: model), "root badge projection must agree")
            return store.items(model: model)
        }

        static func hash(_ text: String) -> String {
            SHA256.hash(data: Data(text.utf8)).map { String(format: "%02x", $0) }.joined()
        }

        // Pure replay only: no shell, PATH lookup, owner state, provider, or CLI.
        // Each child writes one bounded O_APPEND receipt; refresh joins all
        // three children before the next frame is installed.
        private static let replay = #"""
        #!/usr/bin/python3
        import hashlib, json, os, pathlib, sys
        root = pathlib.Path(__file__).resolve().parent
        frame = json.loads((root / "frame.json").read_text())
        argv = sys.argv[1:]
        reply = frame["replies"].get(" ".join(argv))
        matched = reply is not None and argv in [["inbox","--json","--no-prs"], ["board","--unread","--json"], ["policy","audit","20","--json"]]
        if not matched:
            reply = {"stdout":"", "stderr":"undeclared replay argv", "exit":78}
        out, err = reply["stdout"].encode(), reply["stderr"].encode()
        row = {"ordinal":frame["ordinal"], "argv":argv, "matched":matched,
               "stdout_sha256":hashlib.sha256(out).hexdigest(), "stderr_sha256":hashlib.sha256(err).hexdigest(), "exit":reply["exit"]}
        fd = os.open(root / "calls.jsonl", os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
        try: os.write(fd, (json.dumps(row, separators=(",",":")) + "\n").encode())
        finally: os.close(fd)
        os.write(1, out)
        os.write(2, err)
        sys.exit(reply["exit"])
        """#
    }

    private func run(_ body: (Fixture, () -> [NotificationManager.PostRequest]) async throws -> Void) async throws {
        // Serialize this exact class (SwiftPM default); never run with --parallel.
        guard NotificationManager.postInterceptor == nil else {
            throw NSError(domain: "ReceiptNotificationResearch", code: 3,
                          userInfo: [NSLocalizedDescriptionKey: "another producer trap makes this study invalid"])
        }
        let f = try Fixture()
        var posts: [NotificationManager.PostRequest] = []
        NotificationManager.postInterceptor = { posts.append($0) }
        defer { NotificationManager.postInterceptor = nil }
        try await body(f, { posts })
        // Scratch results intentionally remain for caller review; no owner state.
    }

    func testActualHealthyAndFailurePayloadsReachRefreshFeedAndBadge() async throws {
        try await run { f, posts in
            let healthyRows = try await f.refresh(f.saved("healthy"))
            XCTAssertTrue(healthyRows.isEmpty)
            XCTAssertEqual(f.model.notificationCount, 0)
            for name in ["provider-death", "failed-verifier", "is-error", "lost-result"] {
                let original = try f.saved(name)
                let expected = try JSONDecoder().decode(CommandemInbox.Report.self, from: Data(original.stdout.utf8))
                let rows = try await f.refresh(original)
                XCTAssertEqual(rows.count, 1, name)
                XCTAssertEqual(rows.first?.title, expected.items.first?.title, name)
                XCTAssertEqual(rows.first?.detail, expected.items.first?.detail, name)
                XCTAssertEqual(rows.first?.revision, expected.items.first?.episode, name)
                XCTAssertEqual(rows.first?.kind, .run, name)
                XCTAssertEqual(rows.first?.notify, true, name)
                XCTAssertEqual(f.model.notificationCount, 1, name)
            }
            XCTAssertTrue(posts().isEmpty, ".run native requests belong to ProgressWatch, not this refresh producer")
        }
    }

    func testActualEpisodeSurvivesCopyChangeAndNewEpisodeResurfaces() async throws {
        try await run { f, _ in
            let source = try f.saved("provider-death")
            let rows = try await f.refresh(source)
            let originalKey = NotificationCenterStore.observationKey(try XCTUnwrap(rows.first))
            XCTAssertEqual(f.store.markSeen(rows), Set([originalKey]))
            XCTAssertTrue(f.store.items(model: f.model).isEmpty)
            XCTAssertEqual(f.model.notificationCount, 0)
            let copy = try f.changed(source) { $0["title"] = "Controlled copy variation"; $0["detail"] = "Controlled detail variation" }
            let copyRows = try await f.refresh(copy)
            XCTAssertTrue(copyRows.isEmpty)
            XCTAssertTrue(f.store.seenObservationKeys.contains(originalKey))
            let episode = try f.changed(copy) { $0["episode"] = "controlled-new-episode" }
            let episodeRows = try await f.refresh(episode)
            XCTAssertEqual(episodeRows.count, 1)
            XCTAssertEqual(f.model.notificationCount, 1)
        }
    }

    func testMemorySwitchesAndNotifyClassificationAreIndependent() async throws {
        try await run { f, _ in
            let source = try f.saved("provider-death")
            let sourceRows = try await f.refresh(source)
            XCTAssertEqual(sourceRows.count, 1)
            f.memory.set(false, forKey: NotificationPreferences.feedKey)
            f.store.preferencesDidChange()
            XCTAssertTrue(f.store.items(model: f.model).isEmpty)
            XCTAssertEqual(f.model.notificationCount, 1, "feed master does not turn badges off")
            f.memory.set(false, forKey: NotificationPreferences.badgeKey)
            f.store.preferencesDidChange()
            XCTAssertEqual(f.model.notificationCount, 0)
            f.memory.set(true, forKey: NotificationPreferences.feedKey)
            f.store.preferencesDidChange()
            XCTAssertEqual(f.store.items(model: f.model).count, 1, "badge master does not hide feed")
            f.memory.set(true, forKey: NotificationPreferences.badgeKey)
            f.memory.set(NotificationDelivery.off.rawValue, forKey: NotificationPreferences.deliveryKey(.run))
            f.store.preferencesDidChange()
            XCTAssertTrue(f.store.items(model: f.model).isEmpty)
            XCTAssertEqual(f.model.notificationCount, 0)
            f.memory.set(NotificationDelivery.silent.rawValue, forKey: NotificationPreferences.deliveryKey(.run))
            f.store.preferencesDidChange()
            XCTAssertEqual(f.model.notificationCount, 1)
            let nonnotifying = try f.changed(source) { $0["notify"] = false }
            let nonnotifyingRows = try await f.refresh(nonnotifying)
            XCTAssertTrue(nonnotifyingRows.isEmpty)
            XCTAssertEqual(f.store.rawItems(model: f.model).count, 1, "excluded activity remains source data")
            XCTAssertEqual(f.model.notificationCount, 0)
        }
    }

    func testNativeProducerTrapSeesOpposingControlAfterBaselineButNeverRun() async throws {
        try await run { f, posts in
            let source = try f.saved("provider-death")
            _ = try await f.refresh(source)
            XCTAssertTrue(posts().isEmpty, "initial complete refresh seeds baseline")
            _ = try await f.refresh(source)
            XCTAssertTrue(posts().isEmpty, "run excluded independently of repetition")
            // Explicitly synthetic kind control; not a captured provider event.
            let review = try f.changed(source) { $0["kind"] = "review"; $0["episode"] = "controlled-review-episode" }
            _ = try await f.refresh(review)
            XCTAssertEqual(posts().count, 1, "trap must see a producer that is actually eligible")
            XCTAssertEqual(posts().first?.kind, .review)
            XCTAssertTrue(posts().first?.body.contains("failed:") == true)
            _ = try await f.refresh(review)
            XCTAssertEqual(posts().count, 1, "same active observation is not requested twice")
        }
    }

    func testMalformedRetentionAndValidJSONNonzeroExitCharacterization() async throws {
        try await run { f, _ in
            let source = try f.saved("provider-death")
            let rows = try await f.refresh(source)
            let keys = f.store.markSeen(rows)
            XCTAssertFalse(keys.isEmpty)
            // Isolate decoding failure: zero exit, malformed stdout only.
            let failedRows = try await f.refresh(Reply(stdout: "not JSON", exit: 0))
            XCTAssertTrue(failedRows.isEmpty)
            XCTAssertEqual(f.store.inboxItems.count, 1, "decode failure must keep last source")
            XCTAssertEqual(f.store.seenObservationKeys, keys, "partial refresh cannot prove disappearance")
            let recoveredRows = try await f.refresh(source)
            XCTAssertTrue(recoveredRows.isEmpty)
            // Separate controlled derivative: actual healthy JSON bytes with
            // nonzero exit. Current Inbox.fetch ignores exit status and uses
            // this as empty data, allowing reconciliation to remove seen keys.
            // This is a characterized safety gap, not successful retention.
            var nonzero = try f.saved("healthy")
            nonzero.exit = 1
            nonzero.stderr = "controlled nonzero exit with valid empty inbox JSON"
            let nonzeroRows = try await f.refresh(nonzero)
            XCTAssertTrue(nonzeroRows.isEmpty)
            XCTAssertTrue(f.store.inboxItems.isEmpty, "characterization: valid JSON was accepted despite exit 1")
            XCTAssertTrue(f.store.seenObservationKeys.isEmpty, "characterization: nonzero exit did not protect seen observations")
            XCTAssertEqual(f.model.notificationCount, 0)
            let absentRows = try await f.refresh(f.saved("healthy"))
            XCTAssertTrue(absentRows.isEmpty)
            XCTAssertTrue(f.store.seenObservationKeys.isEmpty)
            let recurringRows = try await f.refresh(source)
            XCTAssertEqual(recurringRows.count, 1, "complete absence rearms a later recurrence")
        }
    }

    func testActualWarningEmptyInboxIsObservedAsEmptyWithoutHealthClaim() async throws {
        try await run { f, _ in
            let warning = try f.saved("corrupt-run-store")
            XCTAssertEqual(warning.exit, 0)
            XCTAssertFalse(warning.stderr.isEmpty, "opposition must contain actual reader warning")
            let rows = try await f.refresh(warning)
            XCTAssertTrue(rows.isEmpty)
            XCTAssertEqual(f.model.notificationCount, 0)
            // This characterizes the current stdout-only inbox adapter. It
            // explicitly does not certify healthy storage or no underlying runs.
        }
    }
}
