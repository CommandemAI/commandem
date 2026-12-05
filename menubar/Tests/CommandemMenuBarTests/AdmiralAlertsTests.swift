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

    func testAlertSnapshotCasesCoverLightAndDark() {
        XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-alerts-light.png"))
        XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-alerts-dark.png"))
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
