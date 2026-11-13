import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor final class SavedToolGroupRenderTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func activity(_ kind: String, _ index: Int, text: String = "") -> CommandemChat.ChatMessage {
        var value = CommandemChat.ChatMessage(role: "history_activity", text: text, historical: true)
        value.historyPartial = true; value.historyActivityKind = kind
        value.sourceID = "owned-source-\(index)"; value.recordRevision = "revision-\(index)"
        value.toolName = "Read"; value.toolInput = #"{"file_path":"fixture.swift"}"#
        return value
    }
    func testSavedToolGroupLightAndDarkRenders() async throws {
        guard let output = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] else {
            throw XCTSkip("Explicit private render output required")
        }
        let root = URL(fileURLWithPath: output)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let suite = "commandem.saved-group-render." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let messages = [CommandemChat.ChatMessage(role: "user", text: "Show the parser checks.", historical: true),
            activity("tool_call", 1), activity("thinking", 2, text: "Inspect the owned fixture and compare its boundaries."),
            activity("tool_output", 3, text: "Owned fixture output"), activity("tool_call", 4),
            activity("thinking", 5), activity("tool_output", 6, text: "Owned validation output"),
            CommandemChat.ChatMessage(role: "assistant", text: "Both parser checks passed in the fixture.", historical: true)]
        for dark in [false, true] {
            let view = NSHostingView(rootView: ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                    .frame(maxWidth: .infinity)
            }.frame(width: 720, height: 440).background(Color(nsColor: .windowBackgroundColor))
                .environment(\.colorScheme, dark ? .dark : .light).defaultAppStorage(defaults))
            view.frame = .init(x: 0, y: 0, width: 720, height: 440)
            let window = Window(contentRect: .init(x: -12000, y: -12000, width: 720, height: 440), styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = view; window.setIsVisible(true)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            let deadline = ProcessInfo.processInfo.systemUptime + 5
            var painted = false
            repeat {
                view.layoutSubtreeIfNeeded()
                painted = descendants(view).compactMap { $0 as? NSTextView }.contains {
                    $0.string.contains("2 saved steps") && $0.string.contains("Both parser checks passed")
                }
                if painted { break }
                try await Task.sleep(nanoseconds: 10_000_000)
            } while ProcessInfo.processInfo.systemUptime < deadline
            XCTAssertTrue(painted, "The actual compact document must mount before capture")
            XCTAssertFalse(window.isKeyWindow || window.isMainWindow)
            XCTAssertFalse(NSScreen.screens.contains { $0.frame.intersects(window.frame) })
            let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
            view.cacheDisplay(in: view.bounds, to: bitmap)
            let data = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            XCTAssertGreaterThan(data.count, 2000)
            try data.write(to: root.appendingPathComponent(dark ? "saved-group-dark.png" : "saved-group-light.png"))
        }
    }
}
