import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// Existing production APIs only. The entire pane is mounted in an owned
/// window, with scratch preferences/support and a restriction-only startup gate.
@MainActor final class ChatUsageLimitReceivingTests: XCTestCase {
    private let raw = "You've hit your usage limit. Try again at Nov 20th, 2026 5:34 PM."
    @MainActor private final class Driver: ObservableObject {
        let model: CommandemModel
        let chat = CommandemChat()
        @Published var calibrations = 0
        init() {
            model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = nil
        }
    }
    @MainActor private struct Scene: View {
        @ObservedObject var driver: Driver
        let project: String
        let width: CGFloat
        let dark: Bool
        var body: some View {
            VStack(spacing: 0) {
                Button("Owned banner calibration") { driver.calibrations += 1 }
                    .frame(height: 28)
                ChatPaneView(project: project, model: driver.model, chat: driver.chat,
                    mode: .constant("default"), chatModel: .constant("default"),
                    chatEffort: .constant("default"), chatAgent: .constant("codex"),
                    chatWorkbench: .constant(false), pick: .constant(.fresh),
                    reloadNonce: .constant(0), findRequest: .constant(0),
                    agentAccount: "spare", agentAccounts: [.init(name: "default", managed: false), .init(name: "spare", managed: false)])
            }
            .frame(width: width, height: 420)
            .environment(\.colorScheme, dark ? .dark : .light)
        }
    }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect { rect }
    }
    private enum Invalid: Error { case fixture(String) }

    private func objects(_ host: NSView) -> [NSObject] {
        var pending: [NSObject] = [host], result: [NSObject] = []
        var seen = Set<ObjectIdentifier>()
        while let object = pending.popLast(), seen.count < 3000 {
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if NSStringFromClass(type(of: object)).contains("NSAccessibilityTextLink") { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                pending += (accessible.accessibilityChildren() ?? []).compactMap { $0 as? NSObject }
                pending += (accessible.accessibilityContents() ?? []).compactMap { $0 as? NSObject }
            } else if (object as AnyObject).accessibilityRole != nil {
                pending += ((object as AnyObject).accessibilityChildren?() as? [NSObject]) ?? []
            }
            if let view = object as? NSView { pending += view.subviews }
        }
        return result
    }
    private func label(_ object: NSObject) -> String? {
        if let accessible = object as? any NSAccessibilityProtocol {
            return accessible.accessibilityLabel() ?? accessible.accessibilityTitle()
        }
        return (object as AnyObject).accessibilityLabel?() ?? (object as AnyObject).accessibilityTitle?()
    }
    private func button(_ title: String, in host: NSView) -> NSObject? {
        objects(host).first { object in
            guard label(object) == title else { return false }
            if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityRole() == .button }
            return (object as AnyObject).accessibilityRole?() == .button
        }
    }
    private func press(_ object: NSObject) -> Bool {
        (object as? any NSAccessibilityProtocol)?.accessibilityPerformPress()
            ?? (object as AnyObject).accessibilityPerformPress?() ?? false
    }

    private func withMounted(width: CGFloat, dark: Bool,
        check: (Driver, NSHostingView<AnyView>, String) throws -> Void) throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("usage-banner-owned-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let environment = ProcessInfo.processInfo.environment
        let priorSupport = environment["COMMANDEM_SUPPORT_DIR"]
        let suite = "usage-banner-owned-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), previous = TestPrefsOverride.active
        let previousDemo = SeededDemoWorkspace.forceActiveForTesting
        setenv("COMMANDEM_SUPPORT_DIR", root.path, 1)
        TestPrefsOverride.active = defaults
        SeededDemoWorkspace.forceActiveForTesting = true
        defer {
            SeededDemoWorkspace.forceActiveForTesting = previousDemo
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            if let priorSupport { setenv("COMMANDEM_SUPPORT_DIR", priorSupport, 1) } else { unsetenv("COMMANDEM_SUPPORT_DIR") }
            try? FileManager.default.removeItem(at: root)
        }
        guard CommandemSupportDir.resolve().path == root.path else { throw Invalid.fixture("private support override not delivered") }
        let project = "usage-banner-" + UUID().uuidString
        AgentAccountPrefs.set("spare", agent: "codex", for: project)
        let driver = Driver()
        driver.chat.setLastStartArgsForTesting(project: project, agent: "codex", account: "spare")
        driver.chat.busy = false // A refusal before a turn cannot stage resume.
        let event = try JSONSerialization.data(withJSONObject: ["event": "error", "message": raw])
        driver.chat.handle(event)
        let hold = try XCTUnwrap(driver.chat.quotaHold, "USAGE_NOTICE_INSTRUMENT_INVALID: actual error event did not enter quota hold")
        guard hold.kind == .limit, hold.reason == raw, driver.chat.lastError == nil,
              driver.chat.startedAccount?.account == "spare", !driver.chat.isRunning else {
            throw Invalid.fixture("quota/provider/account input not delivered")
        }
        let generation = driver.chat.generation, held = driver.chat.heldSends
        let host = NSHostingView(rootView: AnyView(Scene(driver: driver, project: project, width: width, dark: dark).defaultAppStorage(defaults)))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 420)
        host.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 420),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = host; window.orderFront(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        host.layoutSubtreeIfNeeded()
        let calibration = try XCTUnwrap(button("Owned banner calibration", in: host), "USAGE_NOTICE_INSTRUMENT_INVALID: owned AX button missing")
        guard press(calibration), driver.calibrations == 1 else { throw Invalid.fixture("actual AX action calibration refused") }
        try check(driver, host, project)
        XCTAssertEqual(driver.chat.quotaHold, hold, "render/navigation must not rewrite reset or automatic-send policy")
        XCTAssertEqual(driver.chat.generation, generation)
        XCTAssertEqual(driver.chat.heldSends, held)
        XCTAssertFalse(driver.chat.isRunning)
        XCTAssertNil(driver.model.commandemPath)
    }

    private func checkMountedUsageNotice(width: CGFloat, dark: Bool) throws {
        try withMounted(width: width, dark: dark) { driver, host, project in
            let nodes = objects(host)
            let labels = nodes.compactMap(label)
            let header = try XCTUnwrap(nodes.first { object in
                if let accessible = object as? any NSAccessibilityProtocol,
                   accessible.accessibilityRole() != .staticText { return false }
                guard let text = label(object) else { return false }
                return text.hasPrefix("Codex") && text.contains("usage limit") && text.count < 100
            }, "USAGE_NOTICE_INSTRUMENT_INVALID: actual collapsed quota header absent")
            XCTAssertEqual(label(header), "Codex · spare · usage limit", "USAGE_NOTICE_MUST_NAME_ACTUAL_PROVIDER_AND_ACCOUNT")
            XCTAssertFalse(labels.contains(raw), "raw provider diagnostic must not spill into the collapsed pane header")
            let global = (header as? any NSAccessibilityProtocol)?.accessibilityFrame() ?? .zero
            guard global.width > 0, global.height > 0, let window = host.window else { throw Invalid.fixture("owned notice geometry not admitted") }
            let local = host.convert(window.convertFromScreen(global), from: nil)
            XCTAssertGreaterThanOrEqual(local.minX, host.bounds.minX - 1)
            XCTAssertLessThanOrEqual(local.maxX, host.bounds.maxX + 1, "actual title must remain within the offered pane width")
            XCTAssertLessThanOrEqual(local.height, 36, "closed usage headline must stay compact")
            XCTAssertTrue(labels.contains { $0.contains("Nov 20") && $0.contains("5:34") }, "RAW_ABSOLUTE_RESET_HINT_MUST_BE_READABLE_WITHOUT_OPENING_RAW_DETAILS")
            XCTAssertNil(button("Reconnect", in: host), "usage-limit recovery must never restart the same exhausted account")
            let usage = button("Open Usage", in: host)
            XCTAssertNotNil(usage, "USAGE_NOTICE_MUST_OFFER_NEUTRAL_USAGE_NAVIGATION")
            if let usage {
                XCTAssertTrue(press(usage))
                XCTAssertEqual(driver.model.pendingUsageProject, project)
                XCTAssertEqual(driver.model.pendingWindowCommand, "usageDetails")
            }
            // The new raw reset parser is presentation-only. Current quota
            // scheduling receives no structured reset for this provider text.
            XCTAssertNil(driver.chat.quotaHold?.resetsAt)
        }
    }

    func testUsageNoticeNarrowLight() throws { try checkMountedUsageNotice(width: 420, dark: false) }
    func testUsageNoticeNarrowDark() throws { try checkMountedUsageNotice(width: 420, dark: true) }
    func testUsageNoticeWideLight() throws { try checkMountedUsageNotice(width: 980, dark: false) }
    func testUsageNoticeWideDark() throws { try checkMountedUsageNotice(width: 980, dark: true) }

    func testCapturedNoticeDismissalPreservesTheActualQuotaEpisodeAndHeldWork() throws {
        let suite = "usage-dismiss-owned-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let chat = CommandemChat()
        chat.handle(try JSONSerialization.data(withJSONObject: ["event": "error", "message": raw]))
        let hold = try XCTUnwrap(chat.quotaHold), held = chat.heldSends
        let item = ChatNoticeItem(id: "owned-quota-occurrence", kind: .quotaHold, title: "Codex usage limit")
        var state = ChatNoticeSelection.State()
        ChatNoticeSelection.reduce(&state, event: .dismiss(item.id), items: [item])
        XCTAssertTrue(ChatNoticeSelection.project([item], state: state).visible.isEmpty)
        XCTAssertEqual(chat.quotaHold, hold); XCTAssertEqual(chat.heldSends, held)
        // Reducer business-state preservation only; this does not claim a native
        // Menu's Dismiss click was delivered. Mounted navigation is above.
    }
}
#endif
