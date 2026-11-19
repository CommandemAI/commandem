import Foundation
import XCTest

/// F1 menus. The agent pill, a sidebar project row and a chat tab each open a
/// real menu on screen, with a hover card showing beforehand (the state the
/// owner was in on 2026-11-18), and choosing an item takes effect.
///
/// On-screen evidence is the app's own MENU-TRACK breadcrumb in chat_events.log:
/// at +250ms an NSPopupMenuWindow is visible=true and every hover card in
/// `cards=[...]` is visible=false. Effects are asserted from the hook's
/// `menuState` (toast, pill label, tab order). Red control: revert fe4897304
/// (`make your-day-control CONTROL=hover-cards-over-menus`).
final class F1MenusTests: YourDayTestCase {
    private var evidence: [String] = []

    func testMenusOpenAndChoicesTakeEffect() throws {
        let app = try YourDayApp(name: "f1-menus")
        var recorded = false
        defer {
            // An XCTAssert failure (continueAfterFailure = false) aborts the test without reaching
            // the catch below; record it so the runner and the red control see a failed flow.
            if !recorded {
                YourDayReport.record(flow: "F1-menus", pass: false, evidence: evidence,
                                     failure: "an assertion failed; see swift-test.log")
            }
            app.quit()
        }
        do {
            try app.launch()
            try app.perform(.selectProject("soak-alpha"))
            try app.perform(.raw("addTab", ["project": "soak-alpha"])) // two tabs, so "Move Right" is possible
            Thread.sleep(forTimeInterval: 2.5) // let the strip lay out

            // 1. Agent pill: toggle "Show thinking updates" (a pill-menu item every agent has);
            //    proof is the MENU-ACTION breadcrumb plus the pref flipping in menuState.
            try openAndCheck(app, "agent pill", .openMenu("pill"))
            let pillBefore = try menuState(app)
            let offset = app.logOffset
            let pillItem = ProcessInfo.processInfo.environment["F1_PILL_ITEM"] ?? "Show thinking updates"
            let picked = try app.perform(.chooseMenuItem(pillItem))
            XCTAssertTrue(picked.ok, "pill item '\(pillItem)' not found: \(picked.detail)")
            _ = try app.waitFor(logLine: "MENU-ACTION \(NSRegularExpression.escapedPattern(for: pillItem))", timeout: 8, since: offset)
            let pillAfter = try pollState(app) { ($0["showThinking"] as? Bool) != (pillBefore["showThinking"] as? Bool) }
            evidence.append("agent pill: '\(pillItem)' fired (MENU-ACTION), showThinking \(pillBefore["showThinking"] ?? "?") -> \(pillAfter["showThinking"] ?? "?")")

            // 2. Sidebar row right-click: Dismiss flashes "Dismissed <project>".
            try openAndCheck(app, "sidebar row", .openMenu("row", index: 0))
            XCTAssertTrue(try app.perform(.chooseMenuItem("Dismiss")).ok, "row item Dismiss not found")
            let afterRow = try pollState(app) { ($0["toast"] as? String ?? "").hasPrefix("Dismissed ") }
            evidence.append("sidebar row: Dismiss took effect, toast \"\(afterRow["toast"] ?? "")\"")

            // 3. Tab right-click: Move Right reorders the strip.
            let tabsBefore = try menuState(app)["tabIds"] as? [Int] ?? []
            XCTAssertGreaterThanOrEqual(tabsBefore.count, 2, "need two tabs: \(tabsBefore)")
            try openAndCheck(app, "chat tab", .openMenu("tab", index: 0))
            XCTAssertTrue(try app.perform(.chooseMenuItem("Move Right")).ok, "tab item 'Move Right' not found")
            let afterTab = try pollState(app) { ($0["tabIds"] as? [Int] ?? []) != tabsBefore }
            evidence.append("chat tab: Move Right reordered tab ids \(tabsBefore) -> \(afterTab["tabIds"] ?? [])")

            app.capture(name: "f1-menus-done")
            recorded = true
            YourDayReport.record(flow: "F1-menus", pass: true, evidence: evidence)
        } catch {
            recorded = true
            YourDayReport.record(flow: "F1-menus", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }

    /// Shows a hover card, opens the menu, and asserts the +250ms MENU-TRACK line.
    private func openAndCheck(_ app: YourDayApp, _ name: String, _ action: YourDayAction) throws {
        let card = try app.perform(.raw("showHoverCard"))
        // Only the first surface must show the card: after a menu closes the fix suppresses
        // cards until the mouse moves, so later surfaces may legitimately show none.
        if name == "agent pill" {
            XCTAssertEqual(card.data["visible"] as? Bool, true, "\(name): the hover card did not show first (setup)")
        }
        let offset = app.logOffset
        let opened = try app.perform(action)
        XCTAssertTrue(opened.ok, "\(name): \(opened.detail)")
        let line = try app.waitFor(logLine: "MENU-TRACK \\+250ms", timeout: 12, since: offset)
        XCTAssertNotNil(line.range(of: "NSPopupMenuWindow\\([^)]*visible=true", options: .regularExpression),
                        "\(name): no visible NSPopupMenuWindow at +250ms: \(line)")
        let cards = line.components(separatedBy: "cards=[").last ?? ""
        XCTAssertFalse(cards.contains("visible=true"), "\(name): a hover card is visible while the menu is up: \(cards)")
        evidence.append("\(name): menu visible=true at +250ms, cards \(cards.components(separatedBy: "visible=").dropFirst().map { String($0.prefix(5)) })")
    }

    private func menuState(_ app: YourDayApp) throws -> [String: Any] { try app.perform(.raw("menuState")).data }

    private func pollState(_ app: YourDayApp, timeout: TimeInterval = 8, _ check: ([String: Any]) -> Bool) throws -> [String: Any] {
        let deadline = Date().addingTimeInterval(timeout)
        var last: [String: Any] = [:]
        while Date() < deadline {
            last = try menuState(app)
            if check(last) { return last }
            Thread.sleep(forTimeInterval: 0.3)
        }
        throw YourDayError.timeout("state condition; last \(last)")
    }
}
