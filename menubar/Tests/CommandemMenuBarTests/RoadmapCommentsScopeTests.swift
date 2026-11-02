import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class RoadmapCommentsScopeTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private func view(in root: NSView) -> NSTextView? {
        if let text = root as? NSTextView, text.delegate is DecoratedDocInlineView.Coordinator { return text }
        return root.subviews.lazy.compactMap { self.view(in: $0) }.first
    }

    private func field(_ document: NSAttributedString, target: LocalCommentTarget,
                       received: @escaping (LocalCommentTarget) -> Void) -> DecoratedDocInlineView {
        DecoratedDocInlineView(text: document, contextMenuAttr: DocDecor.itemIndexAttr,
            contextMenuScope: RoadmapCommentsContextMenu.Scope(project: target.project, kind: target.kind),
            contextMenuItems: { _ in RoadmapCommentsContextMenu.items(target: target, open: received) })
    }

    private func request(_ view: NSTextView, in window: NSWindow) throws -> NSMenuItem {
        let coordinator = try XCTUnwrap(view.delegate as? DecoratedDocInlineView.Coordinator)
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber,
            context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        let menu = try XCTUnwrap(coordinator.textView(view, menu: NSMenu(), for: event, at: 0))
        return try XCTUnwrap(menu.items.first { $0.title == ConversationLanguage.comments })
    }

    private func invoke(_ item: NSMenuItem) throws {
        XCTAssertTrue(item.isEnabled, "INSTRUMENT_INVALID: healthy enabled native target required")
        let target = try XCTUnwrap(item.target as? NSObject)
        let action = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: action))
        _ = target.perform(action, with: item)
    }

    func testSameDocumentProjectAndKindRebindRefusesOldActionAndFreshScopeRuns() throws {
        for changedKind in [false, true] {
            _ = NSApplication.shared
            // Reuse the exact immutable document object. Only explicit ownership
            // changes; a document-identity guard cannot explain the refusal.
            let document = NSAttributedString(string: "Equal visible title", attributes: [DocDecor.itemIndexAttr: 0])
            let first = LocalCommentTarget(kind: .mission, project: "synthetic-one", objectID: "same-id", title: "Equal title")
            let second = LocalCommentTarget(kind: changedKind ? .campaign : .mission,
                project: changedKind ? "synthetic-one" : "synthetic-two", objectID: "same-id", title: "Equal title")
            var received: [LocalCommentTarget] = []
            let host = NSHostingView(rootView: field(document, target: first, received: { received.append($0) }))
            host.frame = NSRect(x: 0, y: 0, width: 500, height: 150)
            let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host; window.setIsVisible(true)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            host.layoutSubtreeIfNeeded(); RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            let originalView = try XCTUnwrap(view(in: host))
            let retained = try request(originalView, in: window)
            let actualTarget = try XCTUnwrap(retained.target as? NSObject)
            host.rootView = field(document, target: second, received: { received.append($0) })
            host.layoutSubtreeIfNeeded(); RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            XCTAssertTrue(view(in: host) === originalView, "INSTRUMENT_INVALID: same native carrier required")
            try withExtendedLifetime(actualTarget) { try invoke(retained) }
            XCTAssertTrue(received.isEmpty, "STALE_SCOPE_ACCEPTED on unchanged document")
            try invoke(request(originalView, in: window))
            XCTAssertEqual(received, [second])
        }
    }

    func testSharedDescriptorCapturesExactDurableTargetAndMissingTargetHasNoRow() throws {
        var received: [LocalCommentTarget] = []
        XCTAssertTrue(RoadmapCommentsContextMenu.entries(target: nil) { received.append($0) }.isEmpty)
        let first = LocalCommentTarget(kind: .mission, project: "synthetic", objectID: "m-first", title: "Equal title")
        var selected = first
        let entries = RoadmapCommentsContextMenu.entries(target: selected) { received.append($0) }
        selected = LocalCommentTarget(kind: .mission, project: "synthetic", objectID: "m-second", title: "Equal title")
        XCTAssertTrue(received.isEmpty)
        guard case .action(let action) = try XCTUnwrap(entries.first) else { return XCTFail("missing Comments action") }
        XCTAssertEqual(action.id.menuIdentifier, "roadmap.context.comments")
        action.perform()
        XCTAssertEqual(received, [first], "descriptor must not reread mutable index/selection")
        XCTAssertNotEqual(selected.objectID, first.objectID)
    }
}
