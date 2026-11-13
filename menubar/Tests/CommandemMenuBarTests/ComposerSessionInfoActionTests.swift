import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Supplemental treatment-only check: deliver the production slash menu's
/// native action and observe its actual popover. The frozen baseline tests
/// separately establish the trigger/menu controls. The Oct22 refinement moved
/// slash into the footer, so mount the real composer containing both rows.
/// No session-info callback, popover observer or assertion changes. No HID.
@MainActor
final class ComposerSessionInfoActionTests: XCTestCase {
    private static let sessionID = "synthetic-session-info-action"

    private struct Header: View {
        let model: CommandemModel
        let chat: CommandemChat

        var body: some View {
            ChatPaneView(project: "Synthetic session info action", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("high"), chatAgent: .constant("local"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
                .composerBox
                .frame(width: 360, height: 220)
                .environment(\.accessibilityEnabled, true)
        }
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    /// Only the fixture window and its native descendants are admitted. A
    /// missing parent relationship is an invalid observer, never a passing
    /// substitute made from a separately mounted session-detail view.
    private func ownedWindows(_ window: NSWindow) -> [NSWindow] {
        var pending = [window], result: [NSWindow] = []
        var seen = Set<ObjectIdentifier>()
        while !pending.isEmpty, result.count < 32 {
            let next = pending.removeLast()
            guard seen.insert(ObjectIdentifier(next)).inserted else { continue }
            result.append(next)
            pending += next.childWindows ?? []
        }
        XCTAssertTrue(pending.isEmpty, "SESSION_INFO_OBSERVER: owned window traversal exceeded its bound")
        return result
    }

    private func text(in view: NSView) -> Set<String> {
        var pending: [Any] = [view], seen = Set<ObjectIdentifier>(), result = Set<String>()
        while !pending.isEmpty, seen.count < 2000 {
            guard let object = pending.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let accessible = object as? any NSAccessibilityProtocol {
                for value in [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                              accessible.accessibilityValue() as? String].compactMap({ $0 }) {
                    result.insert(value)
                }
                pending += accessible.accessibilityChildren() ?? []
                pending += accessible.accessibilityContents() ?? []
                pending += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else {
                let dynamic: AnyObject = object
                for value in [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()]
                    .compactMap({ $0 }) { result.insert(value) }
                let selector = NSSelectorFromString("accessibilityValue")
                if object.responds(to: selector),
                   let value = object.perform(selector)?.takeUnretainedValue() as? String {
                    result.insert(value)
                }
                pending += dynamic.accessibilityChildren?() ?? []
            }
            if let field = object as? NSTextField { result.insert(field.stringValue) }
            if let field = object as? NSTextView { result.insert(field.string) }
            if let child = object as? NSView { pending += child.subviews }
        }
        XCTAssertTrue(pending.isEmpty, "SESSION_INFO_OBSERVER: native content traversal exceeded its bound")
        return result
    }

    private func presentedContent(in window: NSWindow) -> NSView? {
        ownedWindows(window).dropFirst().filter(\.isVisible).compactMap(\.contentView).first {
            let values = text(in: $0)
            return values.contains("Session info") && values.contains(Self.sessionID)
        }
    }

    func testSlashNativeActionPresentsTheReportedSessionInItsOwnedPopover() async throws {
        _ = NSApplication.shared
        let suite = "commandem-session-info-action-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat()
        chat.setSessionIDForTesting(Self.sessionID)
        chat.contextWindow = 10000
        chat.promptTokens = 4000
        chat.costUSD = 0.1234
        let host = NSHostingView(rootView: Header(model: model, chat: chat).defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 360, height: 220)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 360, height: 260),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        defer {
            for child in ownedWindows(window).dropFirst().reversed() { child.orderOut(nil) }
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        // Nonkey, offscreen fixture only. Never activate the test app or post
        // pointer/keyboard events; native presentation still needs a window.
        window.orderFront(nil)
        host.layoutSubtreeIfNeeded()
        let triggers = descendants(host).compactMap { $0 as? NSButton }.filter {
            $0.title == "/" && $0.target is DeferredMenu.Coordinator
        }
        XCTAssertEqual(triggers.count, 1, "Actual production slash trigger is the required positive control")
        let trigger = try XCTUnwrap(triggers.first)
        let coordinator = try XCTUnwrap(trigger.target as? DeferredMenu.Coordinator)
        let menu = coordinator.makePrimaryMenu()
        let actions = menu.items.filter { $0.title == "Session info…" }
        XCTAssertEqual(actions.count, 1)
        let action = try XCTUnwrap(actions.first)
        XCTAssertTrue(action.isEnabled)
        XCTAssertNil(presentedContent(in: window), "Session detail must not exist before its explicit action")
        let target = try XCTUnwrap(action.target as? NSObject)
        let selector = try XCTUnwrap(action.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: action)

        // Yield to actual native presentation; elapsed time alone never passes.
        for _ in 0..<300 {
            host.layoutSubtreeIfNeeded()
            if presentedContent(in: window) != nil { break }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        let content = try XCTUnwrap(presentedContent(in: window),
            "SESSION_INFO_OBSERVER: delivered slash action did not expose a session popover owned by the synthetic window")
        let values = text(in: content)
        XCTAssertTrue(values.contains("Context: 4.0k/10.0k · 40%"))
        XCTAssertTrue(values.contains("Estimated session cost: $0.1234"))
        XCTAssertTrue(values.contains("Files touched: 0"))
        XCTAssertTrue(values.contains("Disconnected"))
        XCTAssertTrue(values.contains("Copy session ID") || values.contains("Copy"))
        // Copy is deliberately never pressed: the real action's default sink
        // is the owner's clipboard, covered separately by its injected sink.
        XCTAssertNil(model.commandemPath)
        XCTAssertFalse(chat.connected)
        XCTAssertFalse(chat.isRunning)
    }
}
