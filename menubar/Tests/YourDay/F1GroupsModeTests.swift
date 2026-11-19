import Foundation
import XCTest

/// F1 in Groups grouping (regression, 2026-11-19). The owner reported the sidebar ignoring clicks
/// and menus while chat typing worked, with `commandem.sidebarGroup = groups`; the group section
/// headers (drag handle, drop target, context menu) were the suspect. Real left clicks go through
/// NSWindow.sendEvent: a row click must select the project, and the sidebar options button must
/// open its menu, with two or more groups on screen.
final class F1GroupsModeTests: YourDayTestCase {
    private var evidence: [String] = []

    private func seedGroups(_ app: YourDayApp) throws {
        let reg = app.support.appendingPathComponent("projects")
        for (name, group) in [("soak-alpha", "Games"), ("soak-beta", "Work"), ("soak-gamma", "Work")] {
            let url = reg.appendingPathComponent("\(name).toml")
            let text = try String(contentsOf: url, encoding: .utf8)
            try (text + "group = \"\(group)\"\n").write(to: url, atomically: true, encoding: .utf8)
        }
    }

    func testSidebarClicksAndMenusWorkInGroupsMode() throws { try run(mode: "groups") }

    /// Control: the same clicks in the default Status grouping. If this fails too the harness's
    /// synthetic click is the problem, not the group headers.
    func testSidebarClicksAndMenusWorkInStatusMode() throws { try run(mode: "status") }

    private func run(mode: String) throws {
        let flow = "F1-\(mode)-clicks"
        let app = try YourDayApp(name: "f1-\(mode)")
        var recorded = false
        defer {
            if !recorded {
                YourDayReport.record(flow: flow, pass: false, evidence: evidence,
                                     failure: "an assertion failed; see swift-test.log")
            }
            app.quit()
        }
        do {
            try seedGroups(app)
            try app.launch()
            let set = try app.perform(.raw("setPref", ["key": "commandem.sidebarGroup", "value": mode]))
            XCTAssertTrue(set.ok, set.detail)
            Thread.sleep(forTimeInterval: 3)

            // Row click selects the project (selection persists as commandem.lastSelection).
            var selected = ""
            for index in [2, 0] { // last row first, so a stale default selection cannot pass
                let click = try app.perform(.raw("clickRow", ["index": index]))
                XCTAssertTrue(click.ok, "row click \(index): \(click.detail)")
                let before = selected
                let deadline = Date().addingTimeInterval(6)
                repeat {
                    Thread.sleep(forTimeInterval: 0.3)
                    selected = (try app.perform(.raw("readPref", ["key": "commandem.lastSelection"])).data["value"] as? String) ?? ""
                } while selected == before && Date() < deadline
                XCTAssertNotEqual(selected, before, "row \(index) click did not change the selection; hit \(click.data["hit"] ?? "?") key \(click.data["key"] ?? "?") active \(click.data["active"] ?? "?")")
                evidence.append("row \(index) click (hit \(click.data["hit"] ?? "?")) selected \(selected)")
            }

            // Sidebar options (...) menu opens.
            let offset = app.logOffset
            let opt = try app.perform(.raw("clickSidebarOptions"))
            XCTAssertTrue(opt.ok, "options click: \(opt.detail)")
            let line = try app.waitFor(logLine: "MENU-TRACK \\+250ms", timeout: 12, since: offset)
            XCTAssertNotNil(line.range(of: "NSPopupMenuWindow\\([^)]*visible=true", options: .regularExpression),
                            "options menu not visible: \(line)")
            evidence.append("sidebar options: \(opt.data["control"] ?? "?") opened a menu (hit \(opt.data["hit"] ?? "?"))")

            recorded = true
            YourDayReport.record(flow: flow, pass: true, evidence: evidence)
        } catch {
            recorded = true
            YourDayReport.record(flow: flow, pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }
}
