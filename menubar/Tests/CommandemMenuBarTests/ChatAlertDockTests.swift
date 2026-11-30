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

    func testGenericErrorShowsTextAndRetryAtBottomAndNothingAtTop() throws {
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
        let message = "Synthetic dock failure 4821"
        driver.chat.handle(try JSONSerialization.data(withJSONObject: ["event": "error", "message": message]))
        XCTAssertEqual(driver.chat.lastError, message)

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

        let all = nodes(host)
        let hostScreen = window.convertToScreen(host.convert(host.bounds, to: nil))
        let textNodes = all.filter { texts($0).contains { $0.contains(message) } }
        XCTAssertFalse(textNodes.isEmpty, "the error shows its actual text with no click")
        for node in textNodes {
            XCTAssertLessThan(frame(node).midY, hostScreen.midY, "error text is in the lower half, not the top row")
        }
        let retry = all.filter { texts($0).contains("Retry") }
        XCTAssertFalse(retry.isEmpty, "Retry is visible without opening anything; saw \(Set(all.flatMap(texts)).sorted().prefix(80))")
        for node in retry { XCTAssertLessThan(frame(node).midY, hostScreen.midY) }
        XCTAssertTrue(all.filter { texts($0).contains("Chat needs your attention") }.isEmpty,
                      "no generic error row at the top")
    }
}
#endif
