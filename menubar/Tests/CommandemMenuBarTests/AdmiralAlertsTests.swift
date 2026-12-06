import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AdmiralAlertsTests: XCTestCase {
    func testStepRefreshRemovesResolvedAlertsAndPreservesSteps() async throws {
        let frames = Frames()
        let store = AdmiralStepsStore(runner: { _ in await frames.next() })
        _ = await store.pollOnce()
        let alert = try XCTUnwrap(store.queue.alerts.first)
        XCTAssertEqual(alert.title, "Account at its limit")
        XCTAssertEqual(alert.lane, "builder")
        XCTAssertEqual(alert.project, "Commandem")
        XCTAssertNotNil(alert.since)
        XCTAssertEqual(alert.actions.map(\.destination), [.accounts])
        let link = try XCTUnwrap(AdmiralAlertsSection.actionLink(alertID: alert.id, action: try XCTUnwrap(alert.actions.first)))
        XCTAssertNotNil(AdmiralAlertsSection.resolveAction(link, in: store.queue.alerts))
        let section = AdmiralAlertsSection(alerts: store.queue.alerts, onAction: { _ in })
        XCTAssertTrue(String(section.document.characters).contains("builder · Commandem"))
        XCTAssertTrue(String(section.document.characters).contains("Open accounts"))
        let image = ImageRenderer(content: section.frame(width: 390, height: 110))
        image.scale = 1
        XCTAssertEqual(try XCTUnwrap(image.cgImage).width, 390)
        _ = await store.pollOnce()
        XCTAssertEqual(store.queue.rows.map(\.id), ["step"])
        XCTAssertTrue(store.queue.alerts.isEmpty)
        XCTAssertNil(AdmiralAlertsSection.resolveAction(link, in: store.queue.alerts))
    }

    func testHandleWithAdmiralSendsConditionSubjectAndEvidence() async throws {
        let alert = AdmiralAlertRow(id: "gate", title: "Push gate blocked", detail: "Release checks need attention.",
                                    lane: "builder", project: "Commandem", since: nil, actions: [])
        var sent: [String] = []
        let section = AdmiralAlertsSection(alerts: [alert], onAction: { _ in }, onHandle: { text in
            sent.append(text)
            return .accepted
        })
        let link = try XCTUnwrap(AdmiralAlertsSection.handleLink(alertID: alert.id))
        let selected = try XCTUnwrap(AdmiralAlertsSection.resolveHandle(link, in: [alert]))
        let outcome = await section.submit(selected)
        XCTAssertEqual(outcome, .accepted)
        XCTAssertEqual(sent, ["""
            Handle this alert.
            Condition: Push gate blocked
            Subject: Commandem / builder
            Evidence: Release checks need attention.
            """])
        XCTAssertNil(AdmiralAlertsSection.resolveHandle(link, in: []))
    }

    func testAlertSnapshotCasesCoverOneFiveAndExpandedInLightAndDark() {
        for variant in ["", "-five", "-expanded"] {
            for scheme in ["light", "dark"] {
                XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-alerts\(variant)-\(scheme).png"))
            }
        }
    }

    private actor Frames {
        private var calls = 0

        func next() -> CommandemExec.Result {
            calls += 1
            let alerts = calls == 1 ? #"[{"id":"account:builder","kind":"account_limit","title":"Account at its limit","lane":"builder","project":"Commandem","since":"2026-12-05T18:00:00Z","actions":[{"id":"open-accounts","label":"Open accounts"},{"id":"run-arbitrary-command","label":"Unknown action"}]}]"# : "[]"
            let output = #"{"admiral_steps":{"steps":[{"id":"step","title":"Review the release"}],"alerts":\#(alerts)}}"#
            return .init(ok: true, output: output, stderr: "", exitCode: 0)
        }
    }
}
