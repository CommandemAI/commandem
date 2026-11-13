import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor final class TranscriptResponsiveBubbleTests: XCTestCase {
    func testDocumentBubblesFollowNarrowAndWidePane() throws {
        let suite = "responsive-bubbles-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: suite) }
        let body = String(repeating: "Fictional fixture text follows the pane width. ", count: 8)
        let messages: [CommandemChat.ChatMessage] = [
            .init(role: "user", text: body), .init(role: "assistant", text: body),
            .init(role: "user", text: "Hello pane"),
            .init(role: "user", text: "Could we sketch the reservation expiry rule? This is a fictional saved conversation."),
            .init(role: "user", text: "```swift\nlet fictionalReservation = equipment.filter { $0.isAvailable }.sorted { $0.title < $1.title }\nprint(fictionalReservation)\n```") ]
        func textView(_ root: NSView) -> NSTextView? {
            if let text = root as? NSTextView { return text }
            return root.subviews.lazy.compactMap { textView($0) }.first
        }
        for width: CGFloat in [320, 1200] {
            let height: CGFloat = width < 500 ? 1050 : 650
            let host = NSHostingView(rootView: AppKitTranscriptView(messages: messages,
                fontSizeName: "100", fontDesignName: "System", newMarker: nil, followBottom: false, windowBase: 60)
                .defaultAppStorage(defaults).background(Color(nsColor: .textBackgroundColor)))
            let window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: width, height: height),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            defer { window.contentView = nil; window.close() }
            host.frame = NSRect(x: 0, y: 0, width: width, height: height)
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.08))
            host.layoutSubtreeIfNeeded()
            let text = try XCTUnwrap(textView(host))
            let lm = try XCTUnwrap(text.layoutManager as? BubbleLayoutManager)
            let container = try XCTUnwrap(text.textContainer)
            lm.ensureLayout(for: container)
            let storage = try XCTUnwrap(text.textStorage)
            let paneWidth = container.size.width
            XCTAssertGreaterThan(paneWidth, 200)
            let maximum = min(paneWidth - 24, min(840, max(220, paneWidth * 0.78)))
            var seen = Set<UUID>()
            var geometry: [[String: Any]] = []
            storage.enumerateAttribute(TranscriptDoc.bubbleAttr,
                in: NSRange(location: 0, length: storage.length)) { value, range, _ in
                guard let bubble = value as? BubbleDecoration, let id = bubble.messageID else { return }
                seen.insert(id)
                guard let path = lm.bubblePath(for: range, in: container,
                    origin: text.textContainerOrigin, dx: -9, dy: -5) else {
                    XCTFail("missing bubble geometry"); return
                }
                geometry.append(["pane": paneWidth, "user": bubble.isUser,
                    "x": path.bounds.minX, "right": path.bounds.maxX, "width": path.bounds.width])
                XCTAssertLessThanOrEqual(path.bounds.width, maximum + 18.5, "pane \(width)")
                XCTAssertLessThanOrEqual(path.bounds.maxX, text.textContainerOrigin.x + paneWidth + 0.5,
                    "bubble paint must remain inside the actual pane")
                if bubble.isUser {
                    XCTAssertEqual(path.bounds.maxX, text.textContainerOrigin.x + paneWidth - 3,
                        accuracy: 1, "user bubbles must share the trailing edge at \(width)")
                } else {
                    XCTAssertLessThan(path.bounds.minX, text.textContainerOrigin.x + 22,
                        "agent bubble must stay on the leading side")
                }
            }
            XCTAssertEqual(seen.count, 5, "all five actual document bubbles measured")
            let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: image)
            let png = try XCTUnwrap(image.representation(using: .png, properties: [:]))
            let output = ProcessInfo.processInfo.environment["COMMANDEM_BUBBLE_SNAPSHOTS"]
                .map { URL(fileURLWithPath: $0, isDirectory: true) }
                ?? URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent(suite)
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            try png.write(to: output.appendingPathComponent("bubbles-\(Int(width)).png"))
            try JSONSerialization.data(withJSONObject: geometry, options: [.prettyPrinted, .sortedKeys])
                .write(to: output.appendingPathComponent("geometry-\(Int(width)).json"))
        }
    }
}
