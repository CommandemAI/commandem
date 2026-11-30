import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// The usage-limit status and resume controls dock above the composer; the
/// top-of-chat notice row no longer carries them.
@MainActor final class ChatLimitDockTests: XCTestCase {
    /// The formatter emits U+202F before AM/PM; compare with plain spaces.
    private func plain(_ s: String) -> String { s.replacingOccurrences(of: "\u{202F}", with: " ") }
    private let utc = TimeZone(identifier: "UTC")!
    private func date(_ hour: Int, day: Int = 29) -> Date {
        var c = Calendar(identifier: .gregorian); c.timeZone = utc
        return c.date(from: DateComponents(year: 2026, month: 11, day: day, hour: hour))!
    }
    private func hold(reset: Date?, sendAtReset: Bool, now: Date) -> CommandemChat.QuotaHold {
        .init(kind: .limit, reason: "You've hit your session limit", resetsAt: reset, hits: 1,
              startedAt: now, sendAtReset: sendAtReset)
    }

    func testResumeStatusNamesTheResetTime() {
        let now = date(12)
        let pending = ChatLimitResumeController.Pending(episode: "e", recordID: nil, agent: "claude",
            resetAt: date(17), phase: .pending, detail: "Waiting")
        let s = ChatLimitDockPresentation.status(pending: pending, now: now, timeZone: utc)
        XCTAssertEqual(plain(s.line), "Resumes at 5:00 PM")
        let failed = ChatLimitResumeController.Pending(episode: "e", recordID: nil, agent: "claude",
            resetAt: date(17), phase: .cancelFailed, detail: "x")
        XCTAssertTrue(ChatLimitDockPresentation.status(pending: failed, now: now, timeZone: utc)
            .line.contains("Could not cancel"))
    }

    func testHoldStatusDescribesWhatHappensAtReset() {
        let now = date(12)
        func line(_ held: Int, _ send: Bool, _ reset: Date? = nil) -> String {
            plain(ChatLimitDockPresentation.status(hold: hold(reset: reset ?? date(17), sendAtReset: send, now: now),
                heldCount: held, title: "t", resumeDetail: nil, now: now, timeZone: utc).line)
        }
        XCTAssertEqual(line(2, true), "Paused: you typed, sending your 2 messages at 5:00 PM")
        XCTAssertEqual(line(1, true), "Paused: you typed, sending your message at 5:00 PM")
        XCTAssertTrue(line(1, false).hasPrefix("Paused: you typed, holding your message until you send"))
        XCTAssertEqual(line(0, true), "Resets at 5:00 PM. Nothing sends until you do")
        XCTAssertTrue(line(0, true, date(9, day: 30)).contains("Nov 30"), "another day names the date")
    }

    func testWordingHasNoEmDash() {
        let now = date(12)
        let s = ChatLimitDockPresentation.status(hold: hold(reset: date(17), sendAtReset: true, now: now),
            heldCount: 2, title: "t", resumeDetail: "d", now: now, timeZone: utc)
        for text in [s.title, s.line] + s.details { XCTAssertFalse(text.contains("\u{2014}")) }
    }

    // MARK: mounted pane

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

    func testLimitHoldRendersDockAboveComposerAndNoTopBanner() throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("limit-dock-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let suite = "limit-dock-" + UUID().uuidString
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
        let project = "limit-dock-" + UUID().uuidString
        let driver = Driver()
        driver.chat.registryAgent = "codex"
        driver.chat.setLastStartArgsForTesting(project: project, agent: "codex", account: "spare")
        driver.chat.handle(try JSONSerialization.data(withJSONObject: [
            "event": "error", "message": "You've hit your usage limit. Try again at Nov 20th, 2026 5:34 PM."]))
        XCTAssertNotNil(driver.chat.quotaHold, "fixture must be in a limit hold")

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
        let dockNodes = all.filter { texts($0).contains { $0.contains("Nothing sends until you do") } }
        XCTAssertFalse(dockNodes.isEmpty, "the limit dock must render for a chat in a limit hold")
        let titleNodes = all.filter { texts($0).contains("Codex · spare · usage limit") }
        XCTAssertFalse(titleNodes.isEmpty)
        // One owner of the limit title: the dock. A top notice row would add a second.
        XCTAssertEqual(Set(titleNodes.map { NSStringFromRect(frame($0)) }).count, 1, "no top banner copy of the limit notice")
        guard let dock = dockNodes.max(by: { frame($0).height > frame($1).height }) else { return }
        let f = frame(dock)
        let hostScreen = window.convertToScreen(host.convert(host.bounds, to: nil))
        // Screen coordinates grow upward: the dock sits in the lower half, above the composer.
        XCTAssertLessThan(f.midY, hostScreen.midY, "dock is docked at the bottom, not the top")
        XCTAssertGreaterThan(f.minY, hostScreen.minY, "composer remains below the dock")
        XCTAssertNotNil(all.first { texts($0).contains("Open Usage") },
                        "limit controls visible without opening anything; saw \(Set(all.flatMap(texts)).sorted().prefix(80))")
    }
}
#endif
