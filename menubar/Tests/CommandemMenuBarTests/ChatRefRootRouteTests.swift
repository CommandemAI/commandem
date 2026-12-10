import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner bug 2026-12-10: hovering `commandem-ref://commit/ab344fb9c` said "No project folder to look this up in."
/// Mechanism: the native transcript read its link route only from the SwiftUI environment, which only the
/// SwiftUI transcript path sets; the native renderer got the route on `ChatRowActions` and ignored it, so the
/// hover root was nil in every chat (project chats and the Admiral's host chat alike).
@MainActor
final class ChatRefRootRouteTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    private func descendants(_ root: NSView) -> [NSView] {
        var queue = [root], result: [NSView] = []
        while !queue.isEmpty, result.count < 2048 { let v = queue.removeFirst(); result.append(v); queue.append(contentsOf: v.subviews) }
        return result
    }

    /// Mounts the native transcript the way the chat pane does (route on the actions, none in the environment).
    private func mountedRoot(_ root: String) async throws -> String? {
        var actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        actions.linkRoute = LinkOpen.Route(openFile: { _, _ in }, projectRoots: { [root] }, flash: nil,
                                           ownProjectRoots: { [root] })
        let msg = CommandemChat.ChatMessage(role: "assistant", text: "landed in [ab344fb9c](commandem-ref://commit/ab344fb9c)")
        let host = NSHostingView(rootView: AnyView(AppKitTranscriptView(messages: [msg],
            fontSizeName: "100", fontDesignName: "System", newMarker: nil, followBottom: false,
            actions: actions, windowBase: 1, findScrollTarget: nil)))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 280)
        let window = Window(contentRect: NSRect(x: -12000, y: -12000, width: 640, height: 280),
                            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host
        window.setIsVisible(true); host.layoutSubtreeIfNeeded()
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        let end = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            if let tv = descendants(host).compactMap({ $0 as? TranscriptTextView }).first, !tv.string.isEmpty {
                return tv.linkOpenRoute?.ownProjectRoots?().first
            }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while ProcessInfo.processInfo.systemUptime < end
        XCTFail("INSTRUMENT_INVALID: native transcript did not mount")
        return nil
    }

    func testProjectChatCommitLinkHasHoverRoot() async throws {
        _ = NSApplication.shared
        let root = try await mountedRoot("/tmp/project-chat-root")
        XCTAssertEqual(root, "/tmp/project-chat-root")
    }

    func testAdmiralChatCommitLinkHasHoverRoot() async throws {
        _ = NSApplication.shared
        // The Admiral's drawer hosts its chat in the Commandem project's pane: same route, host project root.
        let root = try await mountedRoot("/tmp/commandem-host-root")
        XCTAssertEqual(root, "/tmp/commandem-host-root")
    }
}
