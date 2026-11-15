import AppKit
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class StoredPlanApprovalFeedbackTests: XCTestCase {
    func testNotificationPlanRefusalKeepsTheRealInboxRow() async throws { try await receive(inbox: false) }
    func testInboxPlanRefusalKeepsTheRealInboxRow() async throws { try await receive(inbox: true) }

    func testLegacyExecutionRecordProgressDoesNotHideTheNamedRefusal() async throws {
        try await receive(inbox: false, lateRecordFailure: true)
    }

    private func receive(inbox: Bool, lateRecordFailure: Bool = false) async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("stored-plan-refusal-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let argv = root.appendingPathComponent("argv.json")
        let child = root.appendingPathComponent("owned-commandem")
        let refusal = lateRecordFailure ? "execute failed: owned record write refused" : "Harbor has failing checks: git clean (use --force to override)"
        let script = """
        #!/usr/bin/python3 -I
        import json,sys
        from pathlib import Path
        with Path(\(String(reflecting: argv.path))).open('a') as log: log.write(json.dumps(sys.argv[1:]) + '\\n')
        sys.stdout.write('commandem: executing approved plan for Harbor (write permission)...\\n')
        if \(lateRecordFailure ? "True" : "False"):
            sys.stdout.write('commandem: approval run owned-plan-run recorded (execution outcome 1; branch disposition unknown).\\n')
        sys.stderr.write(\(String(reflecting: "commandem: " + refusal + "\n")))
        sys.exit(1)
        """
        try script.write(to: child, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: child.path)
        let suite = "stored-plan-refusal-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = NotificationCenterStore(defaults: defaults)
        let model = CommandemModel(notificationCenter: store, synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in })
        model.commandemPath = child.path
        let reference = lateRecordFailure ? "" : "owned-plan-run"
        let row = CommandemInbox.Item(kind: "plan", urgency: 1, project: "Harbor", title: "Plan ready",
            detail: "Compare existing options", ref: reference, action: "approve --run owned-plan-run",
            url: nil, age: nil, node: nil)
        store.inboxItems = [row]
        XCTAssertTrue(model.privacyRecoveryInbox.accept(.report(.init(items: [row], total: 1))))
        let item = NotifItem(id: row.id, kind: .plan, urgency: 1, project: row.project,
            title: row.title, detail: row.detail ?? "", age: "now", ref: row.ref,
            url: nil, node: nil, pattern: nil)
        if inbox {
            await InboxView(model: model, refreshOnMount: false).approvePlanForTesting(row).value
        } else {
            let pane = NotificationCenterView(model: model, onOpenProject: { _ in }, onOpenReview: { _, _ in })
            await pane.approvePlanForTesting(item).value
        }
        let lines = try String(contentsOf: argv, encoding: .utf8).split(separator: "\n")
        let actual = try lines.map { try JSONDecoder().decode([String].self, from: Data($0.utf8)) }
        let expected = lateRecordFailure ? [["approve", "Harbor"]]
            : [["approve", "--run", "owned-plan-run"], ["queue", "--run", "owned-plan-run", "--json"]]
        XCTAssertEqual(actual, expected, "the actual handler must await its owned CLI refusal")
        let outcome = try XCTUnwrap(model.agentPlanApprovalResult(runID: item.ref, project: item.project))
        XCTAssertFalse(outcome.accepted)
        XCTAssertTrue(outcome.output.contains(lateRecordFailure ? "owned record write refused" : "git clean"))
        if !lateRecordFailure { XCTAssertTrue(outcome.output.contains("--force")) }
        let rows = inbox ? model.effectiveReviewProjection.items : store.inboxItems
        XCTAssertEqual(rows.map(\.id), [row.id], "a refused plan must stay on the card; delivery is not approval")
    }
}
