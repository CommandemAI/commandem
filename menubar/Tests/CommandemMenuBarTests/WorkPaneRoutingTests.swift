import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Scaffolding for the WorkPane super-pane helper (SuperPane.swift). Each
/// converted view adds its case to `WorkPane` and extends the entry-point
/// scan below. The window wiring is pinned by source scans because
/// CommandemWindow.body is at the type-check ceiling and cannot be hosted.
final class WorkPaneRoutingTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testEveryPresentablePaneHasAUniqueCommandAndTheCloseCommandIsDistinct() {
        let commands = WorkPane.presentable.map(\.command)
        XCTAssertEqual(Set(commands).count, commands.count)
        XCTAssertFalse(commands.contains(WorkPane.closeCommand))
        for pane in WorkPane.presentable {
            XCTAssertEqual(WorkPane.forCommand(pane.command), pane)
            XCTAssertFalse(pane.title.isEmpty)
            XCTAssertFalse(pane.icon.isEmpty)
        }
        XCTAssertNil(WorkPane.forCommand("not-a-pane"))
        XCTAssertNil(WorkPane.forCommand(WorkPane.closeCommand))
    }

    func testThePlaceholderIsNeverRoutable() {
        XCTAssertNil(WorkPane.forCommand(WorkPane._placeholderNeverPresented.command))
        XCTAssertFalse(WorkPane.presentable.contains(._placeholderNeverPresented))
    }

    func testSelectingAProjectLeavesAPaneButNothingElseDoes() {
        let any = WorkPane._placeholderNeverPresented
        XCTAssertTrue(WorkPane.shouldDismiss(onSelection: "Commandem", current: any))
        XCTAssertFalse(WorkPane.shouldDismiss(onSelection: nil, current: any))
        XCTAssertFalse(WorkPane.shouldDismiss(onSelection: "Commandem", current: nil))
    }

    @MainActor
    func testPaneHostIsAStableReferenceThatCloses() {
        let host = WorkPaneHost()
        var closed = 0
        host.close = { closed += 1 }
        host.close(); host.close()
        XCTAssertEqual(closed, 2)
    }

    /// One state, mounted once inside the EXISTING overlay, opened only through
    /// openWorkPane, closed by every sibling opener, routed by pendingWindowCommand.
    func testWindowWiringIsSingleInstanceAndExclusive() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertEqual(w.components(separatedBy: "@State private var workPane: WorkPane?").count - 1, 1)
        XCTAssertEqual(w.components(separatedBy: "@State private var workPaneHost = WorkPaneHost()").count - 1, 1)
        XCTAssertEqual(w.components(separatedBy: "workPaneContent(workPane)").count - 1, 1)
        XCTAssertTrue(w.contains("if let workPane { workPaneContent(workPane) }"))
        XCTAssertTrue(w.contains("case WorkPane.closeCommand: closeWorkPane()"))
        XCTAssertTrue(w.contains("case let c where WorkPane.forCommand(c) != nil:"))
        XCTAssertTrue(w.contains("WorkPane.shouldDismiss(onSelection: sel, current: workPane)"))
        let open = try XCTUnwrap(w.range(of: "private func openWorkPane"))
        let openBody = String(w[open.lowerBound...].prefix(420))
        for flag in ["homeActive = false", "weekActive = false", "settingsActive = false", "needsYouActive = false"] {
            XCTAssertTrue(openBody.contains(flag), flag)
        }
        for opener in ["private func openHome", "private func showSettingsPane",
                       "private func openWeek", "private func openNeedsYou"] {
            let r = try XCTUnwrap(w.range(of: opener), opener)
            XCTAssertTrue(String(w[r.lowerBound...].prefix(420)).contains("workPane = nil"), opener)
        }
        // The Home toggle also clears a pane.
        XCTAssertTrue(w.contains("workPane = nil\n                model.cancelCreatedProjectOpen()"))
    }

    /// The helper adds no modifier to the window body: only an `if` inside the
    /// existing overlay closure and state declarations.
    func testHelperIsNotAnExtraOverlayOrSheetOnTheWindow() throws {
        let w = try source("CommandemWindow.swift")
        XCTAssertFalse(w.contains(".sheet(isPresented: Binding(get: { workPane"))
        XCTAssertFalse(w.contains(".overlay { workPane") )
        XCTAssertFalse(w.contains("if let workPane { workPaneContent(workPane) }\n                }\n                .overlay"))
    }

    func testChromeHasNoContainerAccessibilityIdentifier() throws {
        let c = try source("SuperPane.swift")
        XCTAssertTrue(c.contains(#".accessibilityIdentifier("workpane.close")"#))
        XCTAssertFalse(c.contains(#".accessibilityIdentifier("workpane.\(title"#))
    }
}
