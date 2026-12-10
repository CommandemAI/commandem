import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// PANE-LEVEL probe for the jump-to-latest pill (Mission m-3838229e follow-up).
///
/// AppKitTranscriptScrollAnchorTests proves the Coordinator's own `scrolledUp`
/// flag flips correctly and that `onScrolledUpChanged` fires with the right
/// value -- but those tests mount `AppKitTranscriptView` DIRECTLY as the
/// hosting view's root, with the callback writing into a plain captured `var`,
/// never into a real SwiftUI `@State` living inside an enclosing view like
/// `ChatPaneView`. A live-snapshot probe (live-07c-chat-jump-pill) showed a
/// REAL on-screen scroll away from the bottom that never produced the pill,
/// with temporary tracing proving the callback fires and the Coordinator's
/// own `scrolledUp` stays true, while every subsequent read of
/// `ChatPaneView`'s `chatScrolledUp` @State -- even the very next render after
/// the callback ran -- kept reading false. This test hosts the REAL
/// `ChatPaneView` (the only path that actually holds the `@State`) to
/// reproduce that gap outside the live app.
@MainActor
final class ChatJumpPillPaneWiringTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor private final class Fixture {
        let project = "jump-pill-fixture-" + UUID().uuidString
        let suite = "jump-pill-prefs-" + UUID().uuidString
        let root: URL
        let defaults: UserDefaults
        let previousDefaults: UserDefaults?
        let previousEnvironment: [String: String?]
        let model: CommandemModel
        let chat: CommandemChat
        let host: NSHostingView<AnyView>
        let window: OffscreenWindow

        /// A tall transcript: enough content that the document scrolls (the
        /// pill only has a meaning once `doc.bounds.height` exceeds the
        /// viewport).
        static func messages(_ count: Int) -> [CommandemChat.ChatMessage] {
            (0..<count).map { i in
                CommandemChat.ChatMessage(
                    role: i.isMultiple(of: 2) ? "user" : "assistant",
                    text: "MARKERID\(i)X " + String(repeating: "Ordinary reader fixture body text. ", count: 8))
            }
        }

        init() throws {
            root = FileManager.default.temporaryDirectory
                .appendingPathComponent("jump-pill-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                     attributes: [.posixPermissions: 0o700])
            previousEnvironment = Dictionary(uniqueKeysWithValues:
                ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_APPKIT_CHAT", "COMMANDEM_CHAT_LIST"]
                    .map { ($0, ProcessInfo.processInfo.environment[$0]) })
            for key in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] { setenv(key, root.path, 1) }
            // Deterministic renderer selection regardless of this machine's
            // real UserDefaults.standard state (the live app's own
            // commandem.appkitChat / commandem.chatList prefs must never
            // leak into this test, and must never be mutated by it): force
            // the AppKit document transcript on, the virtualized list off,
            // via the env hatch both paths honor (both directions).
            setenv("COMMANDEM_APPKIT_CHAT", "1", 1)
            setenv("COMMANDEM_CHAT_LIST", "0", 1)
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            previousDefaults = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                       synchronizeManifestPreferences: false)
            model.commandemPath = nil
            chat = CommandemChat()
            chat.messages = Fixture.messages(160)
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(ChatPaneView(project: project, model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"),
                chatAgent: .constant("claude"), chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 760, height: 560)
            window = OffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 760, height: 560),
                                     styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.setIsVisible(true)
            host.layoutSubtreeIfNeeded()
        }

        func close() {
            host.rootView = AnyView(EmptyView())
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            window.orderOut(nil)
            window.contentView = nil
            window.close()
            chat.stop()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in previousEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            try? FileManager.default.removeItem(at: root)
        }
    }

    // Same traversal idiom as ChatPrivacyIssueBannerTests/ChatPaneProbeTests
    // (each file keeps its own copy rather than sharing a cross-file helper).
    private func objects(_ host: NSView) -> [NSObject] {
        var queue: [Any] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty, seen.count < 4000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            // The scroll view's own internals (NSTextView, NSClipView,
            // NSScroller) expose heterogeneous, synthetic AX children --
            // TranscriptDoc's link runs as NSAccessibilityTextLink, scroller
            // arrows as NSAccessibilityScrollerPart -- and Swift's typed
            // `accessibilityChildren()` bridge force-casts the underlying
            // NSArray, CRASHING (not failing gracefully) the instant one
            // element doesn't match ("Fatal error: NSArray element failed to
            // match the Swift Array Element type"). The jump-pill button is a
            // SEPARATE SwiftUI overlay, never nested inside any of this, so
            // skip the AX-protocol/KVC walk for the whole scroll-view subtree
            // and rely on plain, always-type-safe NSView.subviews instead.
            let isScrollInternal = object is NSTextView || object is NSClipView
                || object is NSScroller || object is NSScrollView
            if isScrollInternal {
                // fall through to the plain subviews walk only
            } else if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            }
            if !isScrollInternal {
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func labels(_ object: NSObject) -> [String] {
        var fields: [String?]
        if let ax = object as? any NSAccessibilityProtocol {
            fields = [ax.accessibilityLabel(), ax.accessibilityTitle(), ax.accessibilityValue() as? String,
                      ax.accessibilityHelp()]
        } else {
            let dynamic: AnyObject = object
            let selector = NSSelectorFromString("accessibilityValue")
            let value = object.responds(to: selector)
                ? object.perform(selector)?.takeUnretainedValue() : nil
            fields = [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?(),
                      value as? String, (value as? NSAttributedString)?.string,
                      dynamic.accessibilityHelp?()]
        }
        if let field = object as? NSTextField { fields.append(field.stringValue) }
        return fields.compactMap { $0 }
    }

    private func buttons(_ title: String, in host: NSView) -> [NSObject] {
        objects(host).filter { object in
            if let ax = object as? any NSAccessibilityProtocol {
                return ax.accessibilityRole() == .button && labels(object).contains(title)
            }
            let dynamic: AnyObject = object
            return dynamic.accessibilityRole?() == .button && labels(object).contains(title)
        }
    }

    private func renderTurn(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        host.layoutSubtreeIfNeeded()
    }

    /// Finds the real AppKit transcript's scroll view, matching production's
    /// own `HoverTextView`-specific check (AppKitTranscript.swift's
    /// `makeNSView` is the only place one is created) -- the same precision
    /// LiveSnapshot.swift's jump-pill probe uses, so this test exercises the
    /// SAME scroll view the live app scrolled.
    private func findTranscriptScroll(_ root: NSView) -> NSScrollView? {
        if let scroll = root as? NSScrollView, scroll.documentView is HoverTextView { return scroll }
        for subview in root.subviews {
            if let found = findTranscriptScroll(subview) { return found }
        }
        return nil
    }

    // 15s, not 5s: the fix this test exercises makes the chatScrolledUp write
    // land via DispatchQueue.main.async (deliberately, to move it outside an
    // in-flight SwiftUI view update -- see the fix commit). Under heavy
    // swiftlock-queue machine load (several concurrent lanes compiling),
    // main-queue dispatch can be delayed well past a tight budget, and this
    // file's own renderTurn-per-iteration polling does fewer iterations per
    // wall-clock second when the host is contended. Observed flake: a clean
    // isolated run passes in ~0.5s, but a run that lands mid pre-commit
    // (several other lanes' swift builds queued on the same machine) missed
    // a 5.0s budget on the scroll-back-to-bottom re-hide check. A generous
    // timeout costs nothing in the common (uncontended) case -- the loop
    // still exits the instant the condition is true -- and matches this
    // codebase's own documented pattern for the identical class of flake
    // (AppKitTranscriptScrollAnchorTests.settle, timeout: TimeInterval = 10.0).
    private func settle(_ fixture: Fixture, until condition: () -> Bool, timeout: TimeInterval = 15.0) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            renderTurn(fixture.host)
            if condition() { return true }
        }
        return condition()
    }

    /// RED before the fix, GREEN after: scroll the real, mounted transcript
    /// away from the bottom and expect the jump-to-latest pill to actually
    /// render through the real `ChatPaneView` wiring (not just the
    /// Coordinator's own `scrolledUp` flag, which AppKitTranscriptScrollAnchorTests
    /// already proves correct in isolation).
    func testJumpPillRendersThroughRealPaneWiringWhenScrolledUp() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard let scroll = try? XCTUnwrap(findTranscriptScroll(fixture.host),
                                          "the AppKit transcript must mount (AppKitTranscriptView.enabled)")
        else { return }
        XCTAssertTrue(settle(fixture) {
            guard let doc = scroll.documentView else { return false }
            return doc.bounds.height > scroll.contentView.bounds.height + 48
        }, "transcript must grow taller than the viewport before a scroll means anything")
        guard let doc = scroll.documentView else { return XCTFail("no document view") }

        // Mirror LiveSnapshot's own jump-pill probe exactly: scroll to 40% up
        // from the bottom via the SAME NSClipView API a real scroll-wheel
        // event ultimately drives.
        let target = NSPoint(x: 0, y: (doc.bounds.height - scroll.contentView.bounds.height) * 0.4)
        scroll.contentView.scroll(to: target)
        scroll.reflectScrolledClipView(scroll.contentView)

        let appeared = settle(fixture) {
            !self.buttons("Jump to the latest message", in: fixture.host).isEmpty
        }
        if !appeared {
            XCTFail("the jump-to-latest pill never rendered through the real ChatPaneView wiring "
                + "after scrolling away from the bottom (onScrolledUpChanged -> chatScrolledUp "
                + "never reached a subsequent render)")
        }

        // Scrolling back to the bottom must hide it again -- the same
        // bottom-boundary flip the Coordinator already proves, now checked
        // through the real pane.
        scroll.contentView.scroll(to: NSPoint(x: 0, y: doc.bounds.height))
        scroll.reflectScrolledClipView(scroll.contentView)
        let hidAgain = settle(fixture) {
            self.buttons("Jump to the latest message", in: fixture.host).isEmpty
        }
        XCTAssertTrue(hidAgain, "the jump-to-latest pill must hide again once scrolled back to the bottom")
    }

    /// RED on the overlay placement, GREEN on the strip (owner report
    /// 2026-12-09: the circle covered the last bubble in both panes).
    ///
    /// Measured with AppKit layout frames, not accessibility frames (a SwiftUI
    /// button reports a zero AX frame in this off-screen window). An overlay
    /// draws OVER the transcript, so the transcript's scroll view keeps its
    /// height when the pill appears; the strip takes its own row, so the
    /// scroll view gets shorter by about the pill's height. Scrolling back to
    /// the bottom hides the pill and restores the height (the control that
    /// shows the measurement moves with the pill, not with anything else).
    func testJumpPillDoesNotOverlapTranscript() throws {
        let fixture = try Fixture()
        defer { fixture.close() }
        guard let scroll = try? XCTUnwrap(findTranscriptScroll(fixture.host),
                                          "the AppKit transcript must mount (AppKitTranscriptView.enabled)")
        else { return }
        XCTAssertTrue(settle(fixture) {
            guard let doc = scroll.documentView else { return false }
            return doc.bounds.height > scroll.contentView.bounds.height + 48
        }, "transcript must grow taller than the viewport before a scroll means anything")
        guard let doc = scroll.documentView else { return XCTFail("no document view") }
        func rawHeight() -> CGFloat { scroll.convert(scroll.bounds, to: nil).height }
        // Layout settles over several run-loop turns: the SwiftUI chrome under
        // the transcript (and the strip itself) land a few turns after the AX
        // button appears or vanishes, in steps (observed 362 -> 347 with no pill
        // involved). Measure only once the height holds for 100ms of turns.
        // `quiet` is how long the height must hold. The first, no-pill baseline
        // needs a full second: on 2026-12-10 the chrome below the transcript
        // landed more than 100ms after the first steady reading (362 at 100ms,
        // 347 two seconds later with no pill and no scroll), which made the
        // baseline, not the strip, the outlier in the VM full suite.
        func height(quiet: TimeInterval = 0.1) -> CGFloat {
            var last = rawHeight(), steady = Date()
            let deadline = Date().addingTimeInterval(10)
            while Date().timeIntervalSince(steady) < quiet, Date() < deadline {
                renderTurn(fixture.host)
                let now = rawHeight()
                if now != last { last = now; steady = Date() }
            }
            return last
        }

        // The fixture does not start at the bottom: go there and wait until
        // the pill is gone before measuring the no-pill height.
        scroll.contentView.scroll(to: NSPoint(x: 0, y: doc.bounds.height))
        scroll.reflectScrolledClipView(scroll.contentView)
        XCTAssertTrue(settle(fixture) {
            self.buttons("Jump to the latest message", in: fixture.host).isEmpty
        }, "precondition: at the bottom the pill is hidden")
        renderTurn(fixture.host)
        let atBottom = height(quiet: 1)

        scroll.contentView.scroll(to: NSPoint(x: 0, y: (doc.bounds.height - scroll.contentView.bounds.height) * 0.4))
        scroll.reflectScrolledClipView(scroll.contentView)
        XCTAssertTrue(settle(fixture) {
            !self.buttons("Jump to the latest message", in: fixture.host).isEmpty
        }, "the jump-to-latest pill must render once scrolled up")
        renderTurn(fixture.host)
        let withPill = height()
        // An overlay leaves the height exactly unchanged; the strip takes a
        // row (shorter at compact density), so any real drop discriminates.
        XCTAssertGreaterThanOrEqual(atBottom - withPill, 8,
            "the transcript kept its height (\(atBottom) -> \(withPill)) while the pill showed, "
            + "so the pill is drawn over it and covers the last bubble")

        scroll.contentView.scroll(to: NSPoint(x: 0, y: doc.bounds.height))
        scroll.reflectScrolledClipView(scroll.contentView)
        XCTAssertTrue(settle(fixture) {
            self.buttons("Jump to the latest message", in: fixture.host).isEmpty
        }, "the pill must hide again at the bottom")
        renderTurn(fixture.host)
        XCTAssertEqual(height(), atBottom, accuracy: 1, "hiding the pill must give the transcript its row back")
    }
}
