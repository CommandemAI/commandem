import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Audit P1: the Table document must be usable without a mouse and by VoiceOver.
/// Space toggles the Operation tick on the selected line; every Mission line is an
/// accessibility child with a label (title and state words) and custom actions.
@MainActor
final class PlanTableAccessibilityTests: XCTestCase {
    private func cards() -> [CommandemRoadmapBoard.Mission] {
        (1...3).map { n in
            var m = CommandemRoadmapBoard.Mission(
                project: "P", workingDir: "/tmp/P", missionID: String(format: "m-%08x", n), index: n,
                title: "Mission \(n)", status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil)
            m.gateReadiness = n == 1 ? "failed" : nil
            return m
        }
    }

    private func mount() -> (NSHostingView<AnyView>, NSWindow, PlanMissionsTextView) {
        let hosting = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: CommandemModel(), previewCards: cards(), previewPlanMode: "Table")
                .frame(width: 1100, height: 700)))
        hosting.frame = NSRect(x: 0, y: 0, width: 1100, height: 700)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = hosting
        settle(hosting)
        return (hosting, window, PlanDocProbe.textViews(in: hosting)[0])
    }
    private func settle(_ h: NSView) {
        for _ in 0..<8 { h.layoutSubtreeIfNeeded(); RunLoop.current.run(until: Date().addingTimeInterval(0.03)) }
    }
    private func key(_ code: UInt16, chars: String, to tv: NSView) {
        let e = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
                                 windowNumber: tv.window?.windowNumber ?? 0, context: nil,
                                 characters: chars, charactersIgnoringModifiers: chars,
                                 isARepeat: false, keyCode: code)!
        tv.keyDown(with: e)
    }

    func testSpaceTogglesTheOperationTickOnTheSelectedLine() {
        let (host, window, tv) = mount()
        defer { window.contentView = nil }
        XCTAssertFalse(tv.string.contains("\u{2611}"))
        key(49, chars: " ", to: tv)
        settle(host)
        let tv2 = PlanDocProbe.textViews(in: host)[0]
        XCTAssertEqual(tv2.string.components(separatedBy: "\u{2611}").count - 1, 1, "one line ticked: \(tv2.string)")
        key(49, chars: " ", to: tv2)
        settle(host)
        XCTAssertFalse(PlanDocProbe.textViews(in: host)[0].string.contains("\u{2611}"), "Space again removes it")
    }

    func testArrowsStillMoveAndSpaceOnNoSelectionDoesNothing() {
        let (host, window, tv) = mount()
        defer { window.contentView = nil }
        key(125, chars: "", to: tv)       // down
        settle(host)
        key(49, chars: " ", to: PlanDocProbe.textViews(in: host)[0])
        settle(host)
        let ticked = PlanDocProbe.textViews(in: host)[0].string.split(separator: "\n").filter { $0.contains("\u{2611}") }
        XCTAssertEqual(ticked.count, 1)
        XCTAssertTrue(ticked[0].contains("Mission 2"), "the tick follows the moved selection: \(ticked)")
    }

    func testEveryMissionLineIsAnAccessibilityChildWithLabelAndActions() throws {
        let (_, window, tv) = mount()
        defer { window.contentView = nil }
        let children = try XCTUnwrap(tv.accessibilityChildren() as? [NSAccessibilityElement],
                                     "the table must expose rows to VoiceOver")
        XCTAssertEqual(children.count, 3)
        let first = children[0]
        XCTAssertTrue((first.accessibilityLabel() ?? "").contains("Mission 1"))
        XCTAssertTrue((first.accessibilityLabel() ?? "").contains("Check failed"), "state words are in the label")
        let names = (first.accessibilityCustomActions() ?? []).map(\.name)
        XCTAssertTrue(names.contains("Add to Operation preview"), "\(names)")
        XCTAssertTrue(names.contains("Open Mission"))
        XCTAssertTrue(names.contains { $0 == "Pin" })
        XCTAssertEqual(first.accessibilityRole(), .row)
    }
}
