import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// Errors dock above the composer with their actual text and a Retry action;
/// the top notice row no longer carries them.
@MainActor final class ChatAlertDockTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect { rect }
    }
    @MainActor private final class Driver {
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        let chat = CommandemChat()
        init() { model.commandemPath = nil }
    }
    private func nodes(_ root: NSView) -> [NSObject] {
        var pending: [NSObject] = [root], result: [NSObject] = []
        var seen = Set<ObjectIdentifier>()
        while !pending.isEmpty, seen.count < 3000 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                pending += (accessible.accessibilityChildren() ?? []).compactMap { $0 as? NSObject }
                pending += (accessible.accessibilityContents() ?? []).compactMap { $0 as? NSObject }
                pending += (accessible.accessibilityChildrenInNavigationOrder() ?? []).compactMap { $0 as? NSObject }
            } else if (object as AnyObject).accessibilityRole != nil {
                pending += ((object as AnyObject).accessibilityChildren?() as? [NSObject]) ?? []
            }
            pending += (object.accessibilityAttributeValue(.children) as? [Any] ?? []).compactMap { $0 as? NSObject }
            if let view = object as? NSView { pending += view.subviews }
        }
        return result
    }
    private func texts(_ o: NSObject) -> [String] {
        var values: [String] = []
        for name in ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"] {
            let sel = NSSelectorFromString(name)
            guard o.responds(to: sel), let raw = o.perform(sel)?.takeUnretainedValue() else { continue }
            if let a = raw as? NSAttributedString { values.append(a.string) }
            else if let n = raw as? NSString { values.append(n as String) }
        }
        return values.filter { !$0.isEmpty }
    }
    private func frame(_ o: NSObject) -> NSRect { (o as AnyObject).accessibilityFrame?() ?? .zero }

    /// Mounts a codex pane offscreen, lets `configure` put the chat in a state,
    /// then runs `check` with every accessibility node and the host's screen frame.
    private func mounted(configure: (CommandemChat) throws -> Void,
                         afterMount: (CommandemChat) -> Void = { _ in },
                         check: ([NSObject], NSRect) -> Void) throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("alert-dock-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let suite = "alert-dock-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), previous = TestPrefsOverride.active
        let prior = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"]
        let previousDemo = SeededDemoWorkspace.forceActiveForTesting
        setenv("COMMANDEM_SUPPORT_DIR", root.path, 1)
        TestPrefsOverride.active = defaults
        SeededDemoWorkspace.forceActiveForTesting = true
        defer {
            SeededDemoWorkspace.forceActiveForTesting = previousDemo
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            if let prior { setenv("COMMANDEM_SUPPORT_DIR", prior, 1) } else { unsetenv("COMMANDEM_SUPPORT_DIR") }
            try? FileManager.default.removeItem(at: root)
        }
        let project = "alert-dock-" + UUID().uuidString
        let driver = Driver()
        driver.chat.registryAgent = "codex"
        driver.chat.setLastStartArgsForTesting(project: project, agent: "codex", account: "spare")
        try configure(driver.chat)

        let width: CGFloat = 720, height: CGFloat = 520
        let host = NSHostingView(rootView: AnyView(
            ChatPaneView(project: project, model: driver.model, chat: driver.chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant("codex"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0),
                agentAccount: "spare",
                agentAccounts: [.init(name: "default", managed: false), .init(name: "spare", managed: false)])
                .frame(width: width, height: height)
                .environment(\.accessibilityEnabled, true)
                .defaultAppStorage(defaults)))
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = host; window.orderFront(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        host.layoutSubtreeIfNeeded()
        afterMount(driver.chat)
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        host.layoutSubtreeIfNeeded()
        check(nodes(host), window.convertToScreen(host.convert(host.bounds, to: nil)))
    }

    private func assertLower(_ text: String, in all: [NSObject], _ screen: NSRect, file: StaticString = #filePath, line: UInt = #line) {
        let hits = all.filter { texts($0).contains { $0.contains(text) } }
        XCTAssertFalse(hits.isEmpty, "\(text) must be visible; saw \(Set(all.flatMap(texts)).sorted().prefix(60))", file: file, line: line)
        for node in hits { XCTAssertLessThan(frame(node).midY, screen.midY, "\(text) is in the lower half", file: file, line: line) }
    }

    func testGenericErrorShowsTextAndRetryAtBottomAndNothingAtTop() throws {
        let message = "Synthetic dock failure 4821"
        try mounted(configure: { chat in
            chat.handle(try JSONSerialization.data(withJSONObject: ["event": "error", "message": message]))
            XCTAssertEqual(chat.lastError, message)
        }, check: { all, screen in
            // The transcript also keeps a history line with the same text.
            XCTAssertTrue(all.contains { node in
                self.texts(node).contains { $0.contains(message) } && self.frame(node).midY < screen.midY
            }, "the error text is in the dock, the lower half")
            self.assertLower("Retry", in: all, screen)
            XCTAssertTrue(all.filter { self.texts($0).contains("Chat needs your attention") }.isEmpty,
                          "no generic error row at the top")
        })
    }

    func testReconnectShowsInTheDockNotTheTopRow() throws {
        try mounted(configure: { chat in
            chat.reconnectStatus = .init(reason: "Synthetic network blip 7310", attempt: 1, maxAttempts: 5,
                                         retryAt: Date().addingTimeInterval(30))
        }, check: { all, screen in
            self.assertLower("Retry now", in: all, screen)
            self.assertLower("Connection lost", in: all, screen)
        })
    }

    func testReconnectDoesNotHideALimitHold() throws {
        try mounted(configure: { chat in
            chat.handle(try JSONSerialization.data(withJSONObject: [
                "event": "error", "message": "You've hit your usage limit. Try again at Nov 20th, 2026 5:34 PM."]))
            chat.reconnectStatus = .init(reason: "blip", attempt: 1, maxAttempts: 5,
                                         retryAt: Date().addingTimeInterval(30))
        }, check: { all, screen in
            self.assertLower("Nothing sends until you do", in: all, screen)
            self.assertLower("1 more", in: all, screen)
        })
    }

    func testUnexpectedDisconnectSurfacesAReasonAndReconnect() {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(project: "p", agent: "codex", account: "default")
        XCTAssertNil(chat.lastError)
        chat.handleReaderEnded()
        let items = ChatDockProjection.items(ChatAlertDockLeaf<EmptyView>.input(chat: chat, agent: "codex", now: Date()))
        XCTAssertEqual(items.map(\.source), [.launchFailure], "a silent EOF now names itself")
        XCTAssertEqual(items.first?.action?.title, "Reconnect")
        // An error that already explains the end is not overwritten.
        let explained = CommandemChat()
        explained.lastError = "send failed: broken pipe"
        explained.handleReaderEnded()
        XCTAssertEqual(explained.lastError, "send failed: broken pipe")
    }

    // MARK: slice 4, nothing masks anything

    func testPlainNoticeIsNotMaskedByDockedAlerts() {
        let chat = CommandemChat()
        chat.lastError = "Synthetic error"
        chat.reconnectStatus = .init(reason: "r", attempt: 1, maxAttempts: 2, retryAt: Date())
        chat.notice = "Synthetic plain notice"
        XCTAssertEqual(ChatPaneView.headerSources(chat: chat, vscodeOpen: false), [.generic],
                       "a plain notice stays in the top row; alerts live in the dock")
    }

    func testPaneBodyDoesNotReadDockedAlertState() throws {
        let driver = Driver()
        driver.chat.registryAgent = "codex"
        let pane = ChatPaneView(project: "alert-dock-body", model: driver.model, chat: driver.chat,
            mode: .constant("default"), chatModel: .constant("default"), chatEffort: .constant("default"),
            chatAgent: .constant("codex"), chatWorkbench: .constant(false), pick: .constant(.fresh),
            reloadNonce: .constant(0), findRequest: .constant(0))
        var invalidated = false
        withObservationTracking({ _ = pane.body }, onChange: { invalidated = true })
        driver.chat.lastError = "Synthetic body read probe"
        driver.chat.reconnectStatus = .init(reason: "r", attempt: 1, maxAttempts: 2, retryAt: Date())
        XCTAssertFalse(invalidated, "alert state changes must re-render only the dock leaf, not the pane body")
    }

    // MARK: slice 7, approvals and recovery join the dock

    func testPlanApprovalSitsAboveTheComposer() throws {
        try mounted(configure: { $0.pendingPlan = "Synthetic plan body 6603" }, check: { all, screen in
            let approve = all.filter { self.texts($0).contains("Approve & proceed") }
            XCTAssertFalse(approve.isEmpty, "plan approval is visible")
            let composerTop = all.filter { self.texts($0).contains("Message") }.map { self.frame($0).midY }.max() ?? screen.minY
            for node in approve {
                XCTAssertGreaterThan(self.frame(node).midY, composerTop, "plan card sits directly above the composer")
            }
        })
    }

    func testInterruptionRecoveryIsInTheDockNotTheTopRow() throws {
        try mounted(configure: { $0.interruptedNotice = true }, check: { all, screen in
            self.assertLower("A previous chat may have been interrupted", in: all, screen)
            self.assertLower("Continue", in: all, screen)
        })
    }

    // MARK: slice 8, failures leave the toast

    func testRewindFailureIsDockedWithDismissAndClears() throws {
        var chatRef: CommandemChat?
        try mounted(configure: { chat in
            chatRef = chat
            chat.actionFailure = "Couldn't rewind; sent as a new message instead"
        }, check: { all, screen in
            self.assertLower("Couldn't rewind", in: all, screen)
            self.assertLower("Dismiss", in: all, screen)
        })
        XCTAssertNotNil(chatRef?.actionFailure)
    }

    func testFailureToastsAreGoneFromChatActions() throws {
        let path = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ChatActions.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertFalse(source.contains("model.flash(\"Couldn't"),
                       "failures of rewind and branch are docked, not flashed as a 2.6 s toast")
    }
}
#endif
