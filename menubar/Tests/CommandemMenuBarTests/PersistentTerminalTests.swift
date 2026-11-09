import XCTest
import AppKit
import SwiftUI
@testable import CommandemMenuBar

final class PersistentTerminalTests: XCTestCase {
    func testFleetHasAnAppLevelRouteWithoutAProject() {
        XCTAssertEqual(WorkPane.forCommand("fleetTerminal")?.title, "Fleet terminal")
    }

    func testFleetAndProjectArgumentsKeepScopeAndNeverUseCreateForAttach() throws {
        XCTAssertEqual(PersistentTerminal.arguments("list", project: "@fleet"), ["open", "--shell-session", "list", "--fleet", "--json"])
        XCTAssertEqual(PersistentTerminal.arguments("attach", project: "A B", id: "epoch"), ["open", "--shell-session", "attach", "A B", "--session-id", "epoch"])
        let gone = try JSONDecoder().decode(PersistentTerminal.Reference.self, from: Data(#"{"id":"epoch","project":"P","working_directory":"/fixture","state":"gone"}"#.utf8))
        XCTAssertEqual(gone.state, "gone")
    }
    @MainActor func testFleetFixtureRenderDoesNotStartAShell() throws {
        let prior = ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT"]
        setenv("COMMANDEM_SNAPSHOT", "1", 1)
        defer { if let prior { setenv("COMMANDEM_SNAPSHOT", prior, 1) } else { unsetenv("COMMANDEM_SNAPSHOT") } }
        let before = TerminalRegistry.shared.ids(for: PersistentTerminal.fleet)
        let host = NSHostingView(rootView: TerminalTabView(project: PersistentTerminal.fleet, workingDir: "/fixture-home")
            .frame(width: 700, height: 420).background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 420)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 700, height: 420), styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        RunLoop.current.run(until: Date().addingTimeInterval(0.8)); host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds)); host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:])); XCTAssertGreaterThan(png.count, 4000)
        if let root = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
            try png.write(to: URL(fileURLWithPath: root).appendingPathComponent("unit4-fleet-terminal.png"))
        }
        XCTAssertEqual(TerminalRegistry.shared.ids(for: PersistentTerminal.fleet), before)
    }
}
