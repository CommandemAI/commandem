import XCTest
import UserNotifications
@testable import CommandemMenuBar

final class NotificationResponseTests: XCTestCase {
    private var directory: URL!
    private var project: String!

    override func setUp() {
        super.setUp()
        project = "notification-response-" + UUID().uuidString
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        InteractionEventJournal.pathOverride = directory.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
    }

    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = nil
        InteractionEventJournal.resetForTesting()
        try? FileManager.default.removeItem(at: directory)
        super.tearDown()
    }

    private func info(destination: String? = "approval") -> [AnyHashable: Any] {
        NotificationManager.content(
            title: "TITLE_CANARY", body: "BODY_CANARY", destination: destination,
            reference: "REFERENCE_CANARY", project: project, kind: .approval,
            attempt: 3).userInfo
    }

    private final class Probe {
        var rows: [InteractionEventRecord] = []
        var routes: [(String, String)] = []
        var activations = 0
        var completions = 0
        var sequence: [String] = []

        var effects: NotificationManager.ResponseEffects {
            NotificationManager.ResponseEffects(
                privacyMode: { _ in .standard },
                record: { self.rows.append($0); self.sequence.append("record") },
                openApproval: { self.routes.append(($0, $1)); self.sequence.append("route") },
                activate: { self.activations += 1; self.sequence.append("activate") })
        }

        func complete() { completions += 1; sequence.append("complete") }
    }

    func testDismissRecordsOutcomeWithoutRoutingOrActivating() throws {
        let probe = Probe()
        NotificationManager.handleResponse(
            identifier: "request-canary", actionIdentifier: UNNotificationDismissActionIdentifier,
            info: info(), effects: probe.effects, completion: probe.complete)

        XCTAssertEqual(probe.rows.count, 1)
        let row = try XCTUnwrap(probe.rows.first)
        XCTAssertEqual(row.stage, "acted")
        XCTAssertEqual(row.action_class, "dismiss")
        XCTAssertEqual(row.notification_id, NotificationEvidence.token("request-canary"))
        XCTAssertEqual(row.event_id, row.notification_id)
        XCTAssertEqual(row.source, "approval")
        XCTAssertEqual(row.surface, "native")
        XCTAssertEqual(row.attempt, 3)
        XCTAssertEqual(probe.routes.count, 0, "dismissal must not open an approval")
        XCTAssertEqual(probe.activations, 0, "dismissal must not focus the app")
        XCTAssertEqual(probe.completions, 1)
        XCTAssertEqual(probe.sequence, ["record", "complete"])
    }

    func testDefaultApprovalClickPreservesExactRouteAndActivation() throws {
        let probe = Probe()
        NotificationManager.handleResponse(
            identifier: "request-canary", actionIdentifier: UNNotificationDefaultActionIdentifier,
            info: info(), effects: probe.effects, completion: probe.complete)

        XCTAssertEqual(probe.rows.count, 1)
        let row = try XCTUnwrap(probe.rows.first)
        XCTAssertEqual(row.stage, "opened")
        XCTAssertEqual(row.action_class, "default")
        XCTAssertEqual(row.notification_id, NotificationEvidence.token("request-canary"))
        XCTAssertEqual(row.attempt, 3)
        XCTAssertEqual(probe.routes.count, 1)
        XCTAssertEqual(probe.routes.first?.0, "REFERENCE_CANARY")
        XCTAssertEqual(probe.routes.first?.1, project)
        XCTAssertEqual(probe.activations, 1)
        XCTAssertEqual(probe.completions, 1)
        XCTAssertEqual(probe.sequence, ["record", "route", "activate", "complete"])
    }

    func testNonApprovalClickActivatesWithoutApprovalRoute() {
        let probe = Probe()
        NotificationManager.handleResponse(
            identifier: "request-canary", actionIdentifier: UNNotificationDefaultActionIdentifier,
            info: info(destination: "home"), effects: probe.effects, completion: probe.complete)
        XCTAssertEqual(probe.rows.first?.stage, "opened")
        XCTAssertTrue(probe.routes.isEmpty)
        XCTAssertEqual(probe.activations, 1)
        XCTAssertEqual(probe.completions, 1)
    }

    func testLegacyMetadataStillCompletesWithoutApprovalRoute() {
        let probe = Probe()
        NotificationManager.handleResponse(
            identifier: "legacy-request", actionIdentifier: UNNotificationDefaultActionIdentifier,
            info: [:], effects: probe.effects, completion: probe.complete)
        XCTAssertEqual(probe.rows.first?.source, "system")
        XCTAssertEqual(probe.rows.first?.attempt, 1)
        XCTAssertTrue(probe.routes.isEmpty)
        XCTAssertEqual(probe.activations, 1)
        XCTAssertEqual(probe.completions, 1)
    }

    func testResponseRowsUsePrivateJournalAndKeepDismissDistinctFromOpen() throws {
        var effects = Probe().effects
        effects.record = { row in
            InteractionEventJournal.append(
                row, incognito: PrivacyMode(rawValue: row.privacy_mode ?? "")?
                    .usesEphemeralRetention ?? true)
        }
        for action in [UNNotificationDismissActionIdentifier, UNNotificationDefaultActionIdentifier] {
            NotificationManager.handleResponse(
                identifier: "request-canary", actionIdentifier: action,
                info: info(), effects: effects, completion: {})
        }
        InteractionEventJournal.flushForTesting()
        let text = try String(contentsOf: InteractionEventJournal.target(forFamily: "notification"), encoding: .utf8)
        let rows = try text.split(separator: "\n").map {
            try JSONDecoder().decode(InteractionEventRecord.self, from: Data($0.utf8))
        }
        XCTAssertEqual(rows.map(\.stage), ["acted", "opened"])
        XCTAssertEqual(rows.map(\.action_class), ["dismiss", "default"])
        XCTAssertEqual(Set(rows.compactMap(\.notification_id)).count, 1)
        XCTAssertEqual(rows.map(\.attempt), [3, 3])
        for canary in ["request-canary", project!, "REFERENCE_CANARY", "TITLE_CANARY", "BODY_CANARY"] {
            XCTAssertFalse(text.contains(canary), canary)
        }
        let attrs = try FileManager.default.attributesOfItem(atPath: InteractionEventJournal.target(forFamily: "notification").path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)

        // Optional, synthetic-only receipt for the bounded compiled-CLI check.
        // No export is performed during the normal suite.
        if let export = ProcessInfo.processInfo.environment["COMMANDEM_TEST_NOTIFICATION_EXPORT"] {
            try FileManager.default.copyItem(at: InteractionEventJournal.target(forFamily: "notification"),
                                            to: URL(fileURLWithPath: export))
        }
    }

    private func assertPrivateResponsesWriteNoJournalRows(
        mode: PrivacyMode, file: StaticString = #filePath, line: UInt = #line
    ) {
        let probe = Probe()
        var rows: [InteractionEventRecord] = []
        var effects = probe.effects
        effects.privacyMode = { _ in mode }
        effects.record = { row in
            rows.append(row)
            InteractionEventJournal.append(
                row, incognito: PrivacyMode(rawValue: row.privacy_mode ?? "")?
                    .usesEphemeralRetention ?? true)
        }
        for action in [UNNotificationDismissActionIdentifier, UNNotificationDefaultActionIdentifier] {
            NotificationManager.handleResponse(
                identifier: "private-request", actionIdentifier: action,
                info: info(), effects: effects, completion: probe.complete)
        }
        InteractionEventJournal.flushForTesting()
        XCTAssertEqual(rows.map(\.stage), ["acted", "opened"], file: file, line: line)
        XCTAssertEqual(rows.map(\.privacy_mode), [mode.rawValue, mode.rawValue], file: file, line: line)
        XCTAssertTrue(rows.allSatisfy { $0.line() != nil }, file: file, line: line)
        XCTAssertEqual(probe.completions, 2, file: file, line: line)
        XCTAssertFalse(FileManager.default.fileExists(atPath: InteractionEventJournal.target(forFamily: "notification").path),
                       file: file, line: line)
    }

    func testStrictResponseWritesNoJournalRow() {
        assertPrivateResponsesWriteNoJournalRows(mode: .strict)
    }

    func testIncognitoResponseWritesNoJournalRow() {
        assertPrivateResponsesWriteNoJournalRows(mode: .incognito)
    }
}
