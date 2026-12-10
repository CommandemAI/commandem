import Foundation
import SQLite3
import XCTest
@testable import CommandemMenuBar

/// Roadmap 778 S1: the pure permission machine, the read-only TCC reader and
/// the off-main, cached, prompt-free probe.
final class PermissionStateTests: XCTestCase {
    private let launched = Date(timeIntervalSince1970: 1_800_000_000)

    private func inputs(api: Bool?, row: TCCRow? = nil, matches: Bool? = nil,
                        need: PermissionNeed = .recommended) -> PermissionInputs {
        PermissionInputs(apiTrusted: api, row: row, rowMatchesSelf: matches,
                         processLaunchedAt: launched, need: need)
    }

    private func row(_ auth: Int, modified: Date? = nil) -> TCCRow {
        TCCRow(service: "kTCCServiceAccessibility", authValue: auth, lastModified: modified)
    }

    func testDeriveTable() {
        let before = launched.addingTimeInterval(-60), after = launched.addingTimeInterval(60)
        let cases: [(String, PermissionInputs, PermissionState)] = [
            ("not needed wins", inputs(api: false, need: .notNeeded), .notNeeded),
            ("api trusted", inputs(api: true), .granted),
            ("api false, no row", inputs(api: false), .needsGrant),
            ("no preflight api, no row", inputs(api: nil), .promptOnUse),
            ("explicit deny row", inputs(api: false, row: row(0)), .denied),
            // The real 2026-10-13 case: Accessibility row auth_value=2 whose
            // csreq names the Apple Development identity, while the running
            // app is Developer ID signed. The row says allowed; it is stale.
            ("2026-10-13 CN-pinned row", inputs(api: false, row: row(2, modified: before), matches: false), .stale),
            ("granted after launch", inputs(api: false, row: row(2, modified: after), matches: true), .needsRelaunch),
            ("granted before launch but api false", inputs(api: false, row: row(2, modified: before), matches: true), .needsGrant),
            ("unreadable requirement is not stale", inputs(api: false, row: row(2, modified: before), matches: nil), .needsGrant),
        ]
        for (name, given, want) in cases {
            XCTAssertEqual(PermissionState.derive(given), want, name)
        }
        var polling = inputs(api: false); polling.awaitingUser = true
        XCTAssertEqual(PermissionState.derive(polling), .awaitingUser)
        var timedOut = inputs(api: false); timedOut.pollTimedOut = true
        XCTAssertEqual(PermissionState.derive(timedOut), .timedOut)
        var refused = inputs(api: false); refused.apiDenied = true
        XCTAssertEqual(PermissionState.derive(refused), .denied)
        var failed = inputs(api: true); failed.probeFailed = true
        XCTAssertEqual(PermissionState.derive(failed), .unknown)
    }

    /// The wire strings must equal contract/vocab.json permission_states.
    func testStatesMatchSharedVocabulary() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract/vocab.json")
        let object = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any]
        let go = try XCTUnwrap(object?["permission_states"] as? [String], "vocab.json lost permission_states")
        XCTAssertEqual(PermissionState.allCases.map(\.rawValue).sorted(), go.sorted())
    }

    // MARK: TCC reader over a fixture database

    private func fixtureDB(_ rows: [(client: String, type: Int32, service: String, auth: Int32, csreq: [UInt8]?, modified: Int64)]) throws -> String {
        let path = FileManager.default.temporaryDirectory
            .appendingPathComponent("tcc-\(UUID().uuidString).db").path
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        var db: OpaquePointer?
        XCTAssertEqual(sqlite3_open(path, &db), SQLITE_OK)
        defer { sqlite3_close(db) }
        XCTAssertEqual(sqlite3_exec(db, "CREATE TABLE access (service TEXT, client TEXT, client_type INTEGER, auth_value INTEGER, csreq BLOB, last_modified INTEGER)", nil, nil, nil), SQLITE_OK)
        let transient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)
        for r in rows {
            var stmt: OpaquePointer?
            XCTAssertEqual(sqlite3_prepare_v2(db, "INSERT INTO access VALUES (?,?,?,?,?,?)", -1, &stmt, nil), SQLITE_OK)
            sqlite3_bind_text(stmt, 1, r.service, -1, transient)
            sqlite3_bind_text(stmt, 2, r.client, -1, transient)
            sqlite3_bind_int(stmt, 3, r.type)
            sqlite3_bind_int(stmt, 4, r.auth)
            if let blob = r.csreq { sqlite3_bind_blob(stmt, 5, blob, Int32(blob.count), transient) } else { sqlite3_bind_null(stmt, 5) }
            sqlite3_bind_int64(stmt, 6, r.modified)
            XCTAssertEqual(sqlite3_step(stmt), SQLITE_DONE)
            sqlite3_finalize(stmt)
        }
        return path
    }

    func testReaderKeepsOnlyThisAppsSystemRows() throws {
        let me = "com.example.fixture"
        let path = try fixtureDB([
            (me, 0, "kTCCServiceAccessibility", 2, [1, 2, 3], 1_800_000_100),
            (me, 0, "kTCCServiceScreenCapture", 0, nil, 1_800_000_000),
            (me, 1, "kTCCServiceListenEvent", 2, [9], 1_800_000_000),        // path client: ignored
            ("com.other.app", 0, "kTCCServiceListenEvent", 2, [9], 1_800_000_000),
            (me, 0, "kTCCServiceMicrophone", 2, nil, 1_800_000_000),         // not a system service we read
        ])
        var seenBlobs: [Data] = []
        let rows = TCCRowReader.read(bundleID: me, path: path) { blob in seenBlobs.append(blob); return false }
        XCTAssertEqual(Set(rows.keys), ["kTCCServiceAccessibility", "kTCCServiceScreenCapture"])
        XCTAssertEqual(rows["kTCCServiceAccessibility"]?.row.authValue, 2)
        XCTAssertEqual(rows["kTCCServiceAccessibility"]?.matchesSelf, false)
        XCTAssertNil(rows["kTCCServiceScreenCapture"]?.matchesSelf, "no csreq means unknown, not a mismatch")
        XCTAssertEqual(seenBlobs, [Data([1, 2, 3])])
    }

    func testReaderDropsAmbiguousDuplicatesAndToleratesMissingDB() throws {
        let me = "com.example.fixture"
        let path = try fixtureDB([
            (me, 0, "kTCCServiceAccessibility", 2, nil, 1),
            (me, 0, "kTCCServiceAccessibility", 0, nil, 2),
        ])
        XCTAssertTrue(TCCRowReader.read(bundleID: me, path: path).isEmpty)
        XCTAssertTrue(TCCRowReader.read(bundleID: me, path: "/nonexistent/TCC.db").isEmpty)
    }

    // MARK: probe: off main, cached, prompt-free

    private final class Recorder: @unchecked Sendable {
        let lock = NSLock()
        var calls = 0
        var onMain = false
        func note() { lock.lock(); calls += 1; if Thread.isMainThread { onMain = true }; lock.unlock() }
    }

    @MainActor
    func testProbeRunsOffMainAndCaches() async {
        let recorder = Recorder()
        let sources = PermissionProbe.Sources(
            preflight: { _ in recorder.note(); return false },
            rows: { _ in
                ["kTCCServiceAccessibility": .init(row: TCCRow(service: "kTCCServiceAccessibility", authValue: 2, lastModified: nil),
                                                   matchesSelf: false)]
            },
            bundleID: { "com.example.fixture" },
            launchedAt: { Date() })
        let probe = PermissionProbe(sources: sources, ttl: 3600)
        XCTAssertTrue(probe.cached.isEmpty, "reading the cache must never probe")
        XCTAssertEqual(recorder.calls, 0)
        let states = await probe.refresh()
        XCTAssertFalse(recorder.onMain, "permission probes must run off the main thread")
        XCTAssertEqual(states[.accessibility], .stale)
        XCTAssertEqual(states[.screenCapture], .needsGrant)
        let calls = recorder.calls
        _ = await probe.refresh()
        XCTAssertEqual(recorder.calls, calls, "a fresh cache must not probe again")
        _ = await probe.refresh(force: true)
        XCTAssertGreaterThan(recorder.calls, calls)
        XCTAssertEqual(probe.cached[.accessibility], .stale)
    }

    /// The probe must never prompt: no Request API and no prompting AX option
    /// may appear in its source.
    func testProbeSourceNeverPrompts() throws {
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        for file in ["PermissionProbe.swift", "TCCRowReader.swift", "PermissionState.swift"] {
            let source = try String(contentsOf: dir.appendingPathComponent(file), encoding: .utf8)
            for banned in ["CGRequestScreenCaptureAccess", "CGRequestListenEventAccess",
                           "AXIsProcessTrustedWithOptions", "kAXTrustedCheckOptionPrompt",
                           "requestAuthorization", "askUserIfNeeded: true", "SQLITE_OPEN_READWRITE"] {
                XCTAssertFalse(source.contains(banned), "\(file) uses prompting or writing API \(banned)")
            }
        }
    }
}
