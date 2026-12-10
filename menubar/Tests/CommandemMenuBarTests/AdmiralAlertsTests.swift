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

@MainActor
final class AdmiralAlertHideTests: XCTestCase {
    func testMenuActionsDispatchTheAgreedVerbShapes() {
        XCTAssertEqual(AdmiralAlertHide.dismiss("a:1").arguments, ["admiral", "alerts", "--dismiss", "a:1"])
        XCTAssertEqual(AdmiralAlertHide.snooze("a:1", .quarterHour).arguments,
                       ["admiral", "alerts", "--snooze", "a:1", "--for", "15m"])
        XCTAssertEqual(AdmiralAlertHide.snooze("a:1", .hour).arguments,
                       ["admiral", "alerts", "--snooze", "a:1", "--for", "1h"])
        XCTAssertEqual(AdmiralAlertHide.snooze("a:1", .tomorrow).arguments,
                       ["admiral", "alerts", "--snooze", "a:1", "--for", "tomorrow"])
        // Ids are condition/subject/episode with slashes and spaces: one argv element, verbatim.
        let slashed = "wake-frequency/lookout/2026-12-06T10:00:00Z"
        XCTAssertEqual(AdmiralAlertHide.snooze(slashed, .hour).arguments,
                       ["admiral", "alerts", "--snooze", slashed, "--for", "1h"])
        XCTAssertEqual(AdmiralAlertHide.restore("a:1").arguments, ["admiral", "alerts", "--restore", "a:1"])
        XCTAssertEqual(AdmiralAlertHide.muteTrigger("T12").arguments, ["admiral", "mute", "T12", "--for", "1h"])
        XCTAssertEqual(AdmiralAlertHide.listHidden, ["admiral", "alerts", "--hidden", "--json"])
    }

    func testHiddenFixtureDecodesAndKeepsOnlyHiddenStates() {
        let payload = #"""
        {"admiral_alerts":{"hidden_count":2,"alerts":[
          {"id":"a:1","condition":"Account at its limit","subject":"codex/x","episode":"e1","state":"snoozed","until":"2026-12-06T18:00:00Z"},
          {"id":"a:2","condition":"Gate blocked","subject":"sq-1","episode":"e2","state":"dismissed"},
          {"id":"a:3","condition":"Policy","subject":"global","episode":"e3","state":"active"}]}}
        """#
        let rows = AdmiralHiddenAlert.decode(.init(ok: true, output: payload, stderr: "", exitCode: 0))
        XCTAssertEqual(rows.map(\.id), ["a:1", "a:2"])
        XCTAssertTrue(rows[0].snoozed)
        XCTAssertNotNil(rows[0].until)
        XCTAssertEqual(rows[1].note, "Dismissed")
        XCTAssertEqual(rows[0].title, "Account at its limit · codex/x")
        XCTAssertTrue(AdmiralHiddenAlert.decode(.init(ok: false, output: payload, stderr: "x", exitCode: 1)).isEmpty)
        XCTAssertTrue(AdmiralHiddenAlert.decode(.init(ok: true, output: "{", stderr: "", exitCode: 0)).isEmpty)
    }

    /// Captured from `commandem admiral alerts --hidden --json` built at main fd1b082c2
    /// (a fixture support dir with one snoozed wake-frequency alert), compacted to one line.
    func testDecodesRealGoOutputAndKeepsSlashIDsVerbatim() throws {
        let real = #"{"admiral_alerts":{"alerts":[{"id":"wake-frequency/lookout/1","condition":"wake-frequency","subject":"lookout","episode":"1","state":"snoozed","until":"2026-12-06T13:29:46-05:00"}],"hidden_count":1}}"#
        let rows = AdmiralHiddenAlert.decode(.init(ok: true, output: real, stderr: "", exitCode: 0))
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows[0].id, "wake-frequency/lookout/1")
        XCTAssertTrue(rows[0].snoozed)
        XCTAssertNotNil(rows[0].until)
        XCTAssertEqual(AdmiralAlertHide.restore(rows[0].id).arguments.last, "wake-frequency/lookout/1")
        let wire = try JSONDecoder().decode(AdmiralHiddenAlert.Wire.self, from: Data(real.utf8))
        XCTAssertEqual(wire.admiral_alerts.hiddenCount, 1)
    }

    func testHiddenCountAndRestoreLink() throws {
        let hidden = [AdmiralHiddenAlert(id: "a:1", title: "Gate blocked", snoozed: false, until: nil)]
        let alert = AdmiralAlertRow(id: "b:1", title: "Other", detail: nil, lane: nil, project: nil, since: nil, actions: [])
        let section = AdmiralAlertsSection(alerts: [alert], hidden: hidden, startShowingHidden: true, onAction: { _ in })
        XCTAssertTrue(String(section.hiddenDocument.characters).contains("Restore"))
        let restore = try XCTUnwrap(AdmiralAlertsSection.hideLink(op: "restore", id: "a:1"))
        XCTAssertEqual(AdmiralAlertsSection.resolveHide(restore, alerts: [alert], hidden: hidden), .restore("a:1"))
        // A stale or foreign id resolves to nothing, so it dispatches nothing.
        XCTAssertNil(AdmiralAlertsSection.resolveHide(restore, alerts: [alert], hidden: []))
        let dismiss = try XCTUnwrap(AdmiralAlertsSection.hideLink(op: "dismiss", id: "b:1"))
        XCTAssertEqual(AdmiralAlertsSection.resolveHide(dismiss, alerts: [alert], hidden: hidden), .dismiss("b:1"))
        XCTAssertNil(AdmiralAlertsSection.resolveHide(dismiss, alerts: [], hidden: hidden))
    }

    func testStoreDispatchesHideThenRefreshes() async {
        let log = ArgLog()
        let store = AdmiralStepsStore(runner: { args in
            await log.add(args)
            return .init(ok: true, output: #"{"admiral_steps":{"steps":[],"alerts":[]},"admiral_alerts":{"alerts":[]}}"#, stderr: "", exitCode: 0)
        })
        await store.hide(.dismiss("a:1"))
        let calls = await log.calls
        XCTAssertEqual(calls.first, ["admiral", "alerts", "--dismiss", "a:1"])
        XCTAssertTrue(calls.contains(["admiral", "steps", "--json"]))
    }

    func testMenuSnapshotCasesExistInLightAndDark() {
        for scheme in ["light", "dark"] {
            XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-alerts-hide-menu-\(scheme).png"))
        }
    }

    private actor ArgLog {
        var calls: [[String]] = []
        func add(_ a: [String]) { calls.append(a) }
    }

    func testHiddenAlertsStayRestorableWhenEveryAlertIsHidden() {
        let h = AdmiralHiddenAlert(id: "a1", title: "t", snoozed: false, until: nil)
        XCTAssertTrue(AdmiralAlertsSection.showsSection(alerts: [], hidden: [h]))
        XCTAssertTrue(AdmiralAlertsSection.isSlim(alerts: [], hidden: [h]))
        XCTAssertFalse(AdmiralAlertsSection.showsSection(alerts: [], hidden: []))
    }
}
