import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor final class ChatSavedHistoryHeaderTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    func testSavedReaderHeaderIsPlainAndTechnicalDetailsStartCollapsed() {
        for state in [ChatSavedHistoryHeaderState(browsing: true, older: true),
                      .init(browsing: true, detail: "Loading earlier messages"),
                      .init(browsing: true, retry: true, detail: "Cursor unavailable"),
                      .init(browsing: true, available: false, detail: "History unavailable")] {
            XCTAssertEqual(state.title, "Viewing saved messages")
            XCTAssertEqual(state.latestTitle, "Back to latest")
            XCTAssertTrue(state.collapsesDetails)
            XCTAssertFalse(state.title.contains("interrupted"))
            XCTAssertFalse(state.title.contains("Continue"))
        }
    }
    func testHeaderStateSnapshots() throws {
        guard let directory = ProcessInfo.processInfo.environment["COMMANDEM_HISTORY_HEADER_SNAPSHOTS"] else {
            throw XCTSkip("Explicit private snapshot directory required")
        }
        let root = URL(fileURLWithPath: directory)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let states: [(String, ChatSavedHistoryHeaderState)] = [
            ("latest", .init(browsing: false)),
            ("reading", .init(browsing: true, older: true, newer: true)),
            ("loading", .init(browsing: true, detail: "Loading earlier messages…")),
            ("warning", .init(browsing: true, older: true, retry: true, detail: "The source limited some saved records.")),
            ("unavailable", .init(browsing: true, available: false, detail: "The history page could not be loaded.")),
            ("start", .init(browsing: true, detail: "Start of retained saved messages."))]
        for (name, state) in states {
            for dark in [false, true] {
                let view = NSHostingView(rootView: ChatSavedHistoryHeader(state: state)
                    .frame(width: 650, height: 90, alignment: .top)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .environment(\.colorScheme, dark ? .dark : .light))
                view.frame = NSRect(x: 0, y: 0, width: 650, height: 90)
                let window = Window(contentRect: NSRect(x: -12000, y: -12000, width: 650, height: 90), styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false
                window.contentView = view; window.setIsVisible(true)
                defer { window.orderOut(nil); window.contentView = nil; window.close() }
                view.layoutSubtreeIfNeeded()
                XCTAssertFalse(window.isKeyWindow || window.isMainWindow)
                let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
                view.cacheDisplay(in: view.bounds, to: bitmap)
                let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                XCTAssertGreaterThan(png.count, 1000)
                try png.write(to: root.appendingPathComponent(name + (dark ? "-dark" : "-light") + ".png"))
            }
        }
    }
}
