import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AppKitSavedActivityRouteTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    @MainActor private struct Mounted {
        let host: NSHostingView<AnyView>
        let window: Window
        let text: NSTextView
        let owner: AppKitTranscriptView.Coordinator
        func close() { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
    }
    private func posture(_ window: NSWindow) throws {
        guard !window.isKeyWindow, !window.isMainWindow,
              !NSScreen.screens.contains(where: { $0.frame.intersects(window.frame) }) else {
            XCTFail("INSTRUMENT_INVALID: owned transcript must remain offscreen/nonkey/nonmain")
            throw NSError(domain: "AppKitSavedActivityPosture", code: 1)
        }
    }
    private func descendants(_ root: NSView) -> [NSView] {
        var queue = [root], result: [NSView] = []
        while !queue.isEmpty, result.count < 2048 { let view = queue.removeFirst(); result.append(view); queue.append(contentsOf: view.subviews) }
        return result
    }
    private func mount(_ messages: [CommandemChat.ChatMessage], base: Int, defaults: UserDefaults,
                       callback: @escaping ([CommandemChat.ChatMessage], UUID) -> Void) async throws -> Mounted {
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        let host = NSHostingView(rootView: AnyView(AppKitTranscriptView(messages: messages,
            fontSizeName: "100", fontDesignName: "System", newMarker: nil, followBottom: false,
            actions: actions, windowBase: base, onOpenSavedActivity: callback, findScrollTarget: nil)
            .defaultAppStorage(defaults)))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 280)
        let window = Window(contentRect: NSRect(x: -12000, y: -12000, width: 640, height: 280),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host
        try posture(window); window.setIsVisible(true); host.layoutSubtreeIfNeeded(); try posture(window)
        let end = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            let candidates = descendants(host).compactMap { $0 as? NSTextView }.filter { $0.delegate is AppKitTranscriptView.Coordinator }
            if candidates.count == 1, let text = candidates.first,
               let owner = text.delegate as? AppKitTranscriptView.Coordinator,
               !text.string.isEmpty, owner.paintedMessages.count == base {
                return Mounted(host: host, window: window, text: text, owner: owner)
            }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while ProcessInfo.processInfo.systemUptime < end
        host.rootView = AnyView(EmptyView()); window.contentView = nil; window.close()
        XCTFail("INSTRUMENT_INVALID: exact actual native painted slice did not mount")
        throw NSError(domain: "AppKitSavedActivityMount", code: 1)
    }
    private func withDefaults(_ body: @MainActor (UserDefaults) async throws -> Void) async throws {
        guard TestPrefsOverride.active == nil else { XCTFail("INSTRUMENT_INVALID: private preference store required"); return }
        let suite = "commandem.appkit-saved-route." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)); TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: suite) }
        defaults.set(true, forKey: ChatAppearancePrefs.foldStepsKey)
        defaults.set(ChatAutoScrollMode.atBottomOnly.rawValue, forKey: ChatAutoScrollPrefs.key)
        _ = NSApplication.shared
        try await body(defaults)
    }
    private func link(_ mount: Mounted, id: UUID, action: String = "toolrun") throws -> (URL, Int) {
        let storage = try XCTUnwrap(mount.text.textStorage)
        var links: [(URL, Int)] = []
        storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            guard let url = value as? URL, let parsed = TranscriptDoc.parseLink(url), parsed.action == action, parsed.id == id else { return }
            links.append((url, range.location))
        }
        // One group can style several consecutive runs with the same URL.
        return try XCTUnwrap(links.first, "INSTRUMENT_INVALID: actual native group link required")
    }
    private func saved(_ index: Int) throws -> CommandemChat.ChatMessage {
        let row: [String: Any] = ["event": "history_activity", "role": "assistant", "historical": true,
            "history_partial": true, "history_activity_kind": (index == 27 || index == 29) ? "thinking" : (index.isMultiple(of: 2) ? "tool_call" : "tool_output"),
            "tool": "exec_command", "tool_id": "owned-call-\(index / 2)",
            "tool_input": "Owned synthetic input", "text": "Owned synthetic stored preview",
            "source_id": "owned-source-\(index)", "record_revision": "owned-revision-\(index)"]
        return try ChatHistoryRows.message(JSONDecoder().decode(HistoryPageWire.Row.self,
            from: JSONSerialization.data(withJSONObject: row)))
    }
    func testNativeSavedLinkOpensExactlyPaintedFragmentOnceWithoutInlineExpansion() async throws {
        // Pins the LEGACY look (owner decision 2026-11-13: saved runs expand in place, live thinking is a
        // timeline). The window route and the old thinking groups remain under HarnessLookSwitch.think == .today.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        try await withDefaults { defaults in
            let source = try (0..<30).map { try self.saved($0) }
            var calls: [([CommandemChat.ChatMessage], UUID)] = []
            let mounted = try await self.mount(source, base: 4, defaults: defaults) { rows, id in calls.append((rows, id)) }
            defer { mounted.close() }
            let painted = Array(source.suffix(4)), head = painted[1].id
            XCTAssertEqual(mounted.owner.paintedMessages.map(\.sourceID), painted.map(\.sourceID))
            let click = try self.link(mounted, id: head), before = mounted.text.string
            try self.posture(mounted.window)
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: click.0, at: click.1))
            XCTAssertEqual(calls.count, 1, "APPKIT_SAVED_DETAILS_DISCONNECTED")
            if let delivered = calls.first {
                XCTAssertEqual(delivered.0.map(\.sourceID), painted.map(\.sourceID), "Only immutable PAINTED source may enter details")
                XCTAssertEqual(delivered.1, head)
                let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: delivered.0, initialRecordID: delivered.1))
                XCTAssertEqual(fragment.sourceRecordIDs, painted.map(\.sourceID))
                XCTAssertEqual(fragment.initialRecordID, head)
                XCTAssertNotEqual(fragment.initialRecordID, fragment.id, "Clicked reasoning is not the part's first record")
            }
            XCTAssertTrue(mounted.owner.expandedRuns.isEmpty, "Saved source opens bounded details, not inline expansion")
            XCTAssertEqual(mounted.text.string, before)
            try self.posture(mounted.window)
        }
    }
    func testNativeLiveToolRunKeepsExistingInlineExpansionWithoutSavedCallback() async throws {
        try await withDefaults { defaults in
            var first = CommandemChat.ChatMessage(role: "tool", text: "Owned live first body")
            first.toolName = "exec_command"; first.toolInput = "Owned live input"
            var second = CommandemChat.ChatMessage(role: "tool", text: "Owned live second body")
            second.toolName = "exec_command"; second.toolInput = "Owned live input two"
            var calls = 0
            let mounted = try await self.mount([first, second], base: 2, defaults: defaults) { _, _ in calls += 1 }
            defer { mounted.close() }
            let click = try self.link(mounted, id: first.id)
            XCTAssertFalse(mounted.text.string.contains("Owned live input two"), "INSTRUMENT_INVALID: actual live group must begin folded")
            try self.posture(mounted.window)
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: click.0, at: click.1))
            XCTAssertEqual(calls, 0)
            XCTAssertTrue(mounted.owner.expandedRuns.contains(first.id))
            XCTAssertTrue(mounted.text.string.contains("Owned live input two"), "Existing live body expansion must still be delivered")
            try self.posture(mounted.window)
        }
    }
    func testCallbackUpdateWithoutRepaintCannotRebindThePaintedSource() async throws {
        // Pins the LEGACY look (owner decision 2026-11-13: saved runs expand in place, live thinking is a
        // timeline). The window route and the old thinking groups remain under HarnessLookSwitch.think == .today.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        try await withDefaults { defaults in
            let source = try (0..<2).map { try self.saved($0) }
            var paintedCalls = 0, newerCalls = 0
            let mounted = try await self.mount(source, base: 2, defaults: defaults) { _, _ in paintedCalls += 1 }
            defer { mounted.close() }
            // A semantic update can install a new callback before a deferred
            // document swap. Only the callback sealed with this painted slice
            // may receive its source; its pane context guard then decides use.
            mounted.owner.onOpenSavedActivity = { _, _ in newerCalls += 1 }
            let click = try self.link(mounted, id: source[0].id)
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: click.0, at: click.1))
            XCTAssertEqual(paintedCalls, 1)
            XCTAssertEqual(newerCalls, 0)
            XCTAssertTrue(mounted.owner.expandedRuns.isEmpty)
        }
    }

    // MARK: the shipped look (saved runs expand in place; the reader is one more link)

    /// The shipped counterpart of the legacy window-route test: the run link expands IN PLACE and calls
    /// nothing; "Show all N in a window" then opens exactly the painted fragment, once.
    func testShippedSavedLinkExpandsInPlaceAndTheReaderLinkOpensThePaintedFragmentOnce() async throws {
        try await withDefaults { defaults in
            let source = try (0..<30).map { try self.saved($0) }
            var calls: [([CommandemChat.ChatMessage], UUID)] = []
            let mounted = try await self.mount(source, base: 4, defaults: defaults) { rows, id in calls.append((rows, id)) }
            defer { mounted.close() }
            let painted = Array(source.suffix(4)), head = painted[1].id
            let click = try self.link(mounted, id: head), before = mounted.text.string
            XCTAssertFalse(before.contains("Saved reasoning"), "INSTRUMENT_INVALID: the run must begin folded")
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: click.0, at: click.1))
            XCTAssertEqual(calls.count, 0, "expanding in place opens no window")
            XCTAssertTrue(mounted.owner.expandedRuns.contains(head))
            XCTAssertTrue(mounted.text.string.contains("Saved reasoning"), mounted.text.string)
            XCTAssertTrue(mounted.text.string.contains("Owned synthetic stored preview"), "the reasoning text shows in the chat")
            let reader = try self.link(mounted, id: head, action: "toolrunwindow")
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: reader.0, at: reader.1))
            XCTAssertEqual(calls.count, 1, "the reader link opens the window exactly once")
            if let delivered = calls.first {
                XCTAssertEqual(delivered.0.map(\.sourceID), painted.map(\.sourceID), "Only immutable PAINTED source may enter details")
                XCTAssertEqual(delivered.1, head)
                let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: delivered.0, initialRecordID: delivered.1))
                XCTAssertEqual(fragment.sourceRecordIDs, painted.map(\.sourceID))
            }
            XCTAssertTrue(mounted.owner.expandedRuns.contains(head), "opening the reader does not fold the run")
            // And it folds back through the same link.
            let fold = try self.link(mounted, id: head)
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: fold.0, at: fold.1))
            XCTAssertFalse(mounted.owner.expandedRuns.contains(head))
            XCTAssertEqual(mounted.text.string, before, "collapsed again, the document is what it was")
            try self.posture(mounted.window)
        }
    }

    /// The shipped counterpart of the rebind test: the reader link delivers to the callback sealed with the
    /// painted slice, never to one installed afterwards.
    func testShippedReaderLinkCannotRebindThePaintedSource() async throws {
        try await withDefaults { defaults in
            let source = try (0..<2).map { try self.saved($0) }
            var paintedCalls = 0, newerCalls = 0
            let mounted = try await self.mount(source, base: 2, defaults: defaults) { _, _ in paintedCalls += 1 }
            defer { mounted.close() }
            let expand = try self.link(mounted, id: source[0].id)
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: expand.0, at: expand.1))
            XCTAssertTrue(mounted.text.string.contains("Saved steps"), mounted.text.string)
            mounted.owner.onOpenSavedActivity = { _, _ in newerCalls += 1 }
            let reader = try self.link(mounted, id: source[0].id, action: "toolrunwindow")
            XCTAssertTrue(mounted.owner.textView(mounted.text, clickedOnLink: reader.0, at: reader.1))
            XCTAssertEqual(paintedCalls, 1)
            XCTAssertEqual(newerCalls, 0)
        }
    }
}
