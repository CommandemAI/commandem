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
    /// Native known-presence witness, independent of SwiftUI's AX publication.
    /// It still needs a real accessibility press to reach its bound target.
    @MainActor private struct CalibrationButton: NSViewRepresentable {
        let driver: Driver
        @MainActor final class Coordinator: NSObject {
            let driver: Driver
            init(driver: Driver) { self.driver = driver }
            @objc func pressed(_ sender: Any?) { driver.calibrations += 1 }
        }
        func makeCoordinator() -> Coordinator { Coordinator(driver: driver) }
        func makeNSView(context: Context) -> NSButton {
            let button = NSButton(title: "Owned banner calibration",
                target: context.coordinator, action: #selector(Coordinator.pressed(_:)))
            button.setAccessibilityElement(true)
            button.setAccessibilityRole(.button)
            button.setAccessibilityLabel("Owned banner calibration")
            return button
        }
        func updateNSView(_ button: NSButton, context: Context) {}
    }
    @MainActor private struct Scene: View {
        @ObservedObject var driver: Driver
        let project: String
        let width: CGFloat
        let dark: Bool
        var body: some View {
            VStack(spacing: 0) {
                CalibrationButton(driver: driver)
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
        // Breadth first: the pane's large native transcript subtree must not
        // exhaust the observation budget before its preceding calibration.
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
    private func textValues(_ object: NSObject) -> [String] {
        if let accessible = object as? any NSAccessibilityProtocol {
            // A value may be an NSAttributedString (a text view); bridging it with
            // `as? String` raises an unrecognized-selector exception.
            let raw = accessible.accessibilityValue()
            let value = (raw as? NSAttributedString)?.string ?? (raw as? NSString).map { $0 as String }
            return [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                    value].compactMap { $0 }.filter { !$0.isEmpty }
        }
        // Fetch every attribute through its selector and test the runtime class:
        // some elements hand back an NSAttributedString where Swift expects a String.
        var values: [String] = []
        for name in ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"] {
            let selector = NSSelectorFromString(name)
            guard object.responds(to: selector),
                  let raw = object.perform(selector)?.takeUnretainedValue() else { continue }
            if let attributed = raw as? NSAttributedString { values.append(attributed.string) }
            else if let text = raw as? NSString { values.append(text as String) }
        }
        return values.filter { !$0.isEmpty }
    }
    private func button(_ title: String, in host: NSView) -> NSObject? {
        let matches = objects(host).filter { object in
            guard textValues(object).contains(title) else { return false }
            if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityRole() == .button }
            return (object as AnyObject).accessibilityRole?() == .button
        }
        // The SwiftUI AX wrapper can precede its actual native control.
        return matches.first(where: { $0 is NSButton }) ?? matches.first
    }
    private func dumpOwnedObservation(_ host: NSView, reason: String) {
        let nodes = objects(host)
        print("USAGE_NOTICE_OBSERVER reason=\(reason) window=\(host.window != nil) frame=\(NSStringFromRect(host.frame)) node_count=\(nodes.count)")
        for (index, node) in nodes.prefix(60).enumerated() {
            let role = (node as? any NSAccessibilityProtocol)?.accessibilityRole()
                ?? (node as AnyObject).accessibilityRole?()
            let values = textValues(node).prefix(3).map { String($0.prefix(120)) }
            print("USAGE_NOTICE_OBSERVER_NODE index=\(index) class=\(NSStringFromClass(type(of: node))) role=\(role?.rawValue ?? "absent") text=\(String(reflecting: values))")
        }
    }
    private func pressUsingAX(_ object: NSObject) -> Bool {
        (object as? any NSAccessibilityProtocol)?.accessibilityPerformPress()
            ?? (object as AnyObject).accessibilityPerformPress?() ?? false
    }

    private func calibrate(_ object: NSObject, driver: Driver) throws {
        guard let native = object as? NSButton, driver.calibrations == 0 else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: native calibration object/counter not admitted")
        }
        let target = native.target
        let action = native.action
        let targetClass = (target as? NSObject).map { NSStringFromClass(type(of: $0)) } ?? "absent"
        let ax = pressUsingAX(native)
        let immediate = driver.calibrations
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        let settled = driver.calibrations
        print("USAGE_NOTICE_CALIBRATION class=\(NSStringFromClass(type(of: native))) enabled=\(native.isEnabled) window=\(native.window != nil) target=\(targetClass) action=\(action.map(NSStringFromSelector) ?? "absent") ax_return=\(ax) immediate=\(immediate) settled=\(settled)")
        if !ax, settled == 0 {
            native.performClick(nil)
            let clicked = driver.calibrations
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            print("USAGE_NOTICE_CALIBRATION performClick=true immediate=\(clicked) settled=\(driver.calibrations)")
        }
        guard driver.calibrations == 1 else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: installed native calibration action not delivered exactly once")
        }
        // Counterfactual: the same real control with no action must not call
        // its target. Restore both properties before the fixture continues.
        native.action = nil
        native.performClick(nil)
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        native.target = target; native.action = action
        print("USAGE_NOTICE_CALIBRATION absent_action_counter=\(driver.calibrations) restored_action=\(native.action == action)")
        guard driver.calibrations == 1 else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: absent-action control changed bound counter")
        }
    }

    private func captureBeforeHeaderGuard(_ host: NSView, width: CGFloat, dark: Bool,
                                         captureSuffix: String = "") throws {
        guard let raw = ProcessInfo.processInfo.environment["COMMANDEM_USAGE_BANNER_OUTPUT_DIR"] else {
            print("USAGE_NOTICE_CAPTURE requested=false")
            return
        }
        let directory = URL(fileURLWithPath: raw, isDirectory: true)
        var info = stat()
        guard !raw.isEmpty, lstat(directory.path, &info) == 0,
              (info.st_mode & S_IFMT) == S_IFDIR, info.st_uid == geteuid(),
              (info.st_mode & 0o077) == 0 else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: capture requires an owned private directory")
        }
        guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: owned bitmap unavailable")
        }
        host.cacheDisplay(in: host.bounds, to: bitmap)
        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0,
              let png = bitmap.representation(using: .png, properties: [:]) else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: owned PNG unavailable")
        }
        let file = directory.appendingPathComponent("usage-limit-\(Int(width))-\(dark ? "dark" : "light")\(captureSuffix).png")
        try png.write(to: file, options: .withoutOverwriting)
        print("USAGE_NOTICE_CAPTURE path=\(file.path) pixels=\(bitmap.pixelsWide)x\(bitmap.pixelsHigh)")
    }

    private func withMounted(width: CGFloat, dark: Bool, errorMessage: String? = nil,
        midTurn: Bool = false, captureSuffix: String = "",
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
        driver.chat.registryAgent = "codex"
        driver.chat.setLastStartArgsForTesting(project: project, agent: "codex", account: "spare")
        let deliveredError = errorMessage ?? raw
        driver.chat.busy = midTurn
        let event = try JSONSerialization.data(withJSONObject: ["event": "error", "message": deliveredError])
        driver.chat.handle(event)
        let hold = try XCTUnwrap(driver.chat.quotaHold, "USAGE_NOTICE_INSTRUMENT_INVALID: actual error event did not enter quota hold")
        guard hold.kind == .limit, hold.reason == deliveredError, hold.midTurn == midTurn,
              driver.chat.lastError == nil, !driver.chat.busy,
              driver.chat.startedAccount?.account == "spare", !driver.chat.isRunning else {
            throw Invalid.fixture("quota/provider/account input not delivered")
        }
        let generation = driver.chat.generation, held = driver.chat.heldSends
        let host = NSHostingView(rootView: AnyView(Scene(driver: driver, project: project, width: width, dark: dark)
            .environment(\.accessibilityEnabled, true)
            .background(Color(nsColor: .windowBackgroundColor))
            .defaultAppStorage(defaults)))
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
        try captureBeforeHeaderGuard(host, width: width, dark: dark, captureSuffix: captureSuffix)
        // Actual model/occurrence inputs after SwiftUI onAppear/.task, not a
        // copied notice projection. These flags carry no provider text/content.
        print("USAGE_NOTICE_POSTMOUNT quota=\(driver.chat.quotaHold != nil) same_hold=\(driver.chat.quotaHold == hold) quota_revision=\(driver.chat.noticeOccurrenceRevisions.current(.quotaHold) != nil) same_generation=\(driver.chat.generation == generation) held_count=\(driver.chat.heldSends.count) last_error=\(driver.chat.lastError != nil) reconnect=\(driver.chat.reconnectStatus != nil) limit_resume=\(driver.chat.limitResumeController?.pending != nil) flagged=\(driver.chat.flaggedTurn != nil) restored_count=\(driver.chat.restoredUnsent.count) interrupted=\(driver.chat.interruptedNotice) peer_note=\(driver.chat.pendingAnnounceNote != nil) privacy_issue=\(driver.chat.privacyIssue != nil) privacy_override=\(driver.chat.privacyOverrideUse != nil) generic_notice=\(driver.chat.paneNoticeOccurrence != nil) child=\(driver.chat.isRunning)")
        guard driver.chat.quotaHold == hold, driver.chat.generation == generation,
              driver.chat.heldSends == held, !driver.chat.isRunning else {
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: mounted pane changed delivered quota/child state")
        }
        guard let calibration = button("Owned banner calibration", in: host) else {
            dumpOwnedObservation(host, reason: "native_calibration_absent")
            throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: owned native AX button missing")
        }
        try calibrate(calibration, driver: driver)
        XCTAssertNil(button("Absent usage-banner calibration", in: host),
            "USAGE_NOTICE_INSTRUMENT_INVALID: exact button observer must reject an absent label")
        try check(driver, host, project)
        XCTAssertEqual(driver.chat.quotaHold, hold, "render/navigation must not rewrite reset or automatic-send policy")
        XCTAssertEqual(driver.chat.generation, generation)
        XCTAssertEqual(driver.chat.heldSends, held)
        XCTAssertFalse(driver.chat.isRunning)
        XCTAssertNil(driver.model.commandemPath)
    }

    private func checkMountedUsageNotice(width: CGFloat, dark: Bool,
        errorMessage: String? = nil, midTurn: Bool = false, captureSuffix: String = "") throws {
        let deliveredError = errorMessage ?? raw
        try withMounted(width: width, dark: dark, errorMessage: deliveredError,
                        midTurn: midTurn, captureSuffix: captureSuffix) { driver, host, project in
            let nodes = objects(host)
            let labels = nodes.flatMap(textValues)
            let observedHeader = nodes.first { object in
                let role = (object as? any NSAccessibilityProtocol)?.accessibilityRole()
                    ?? (object as AnyObject).accessibilityRole?()
                guard role == .staticText else { return false }
                return textValues(object).contains { text in
                    text.hasPrefix("Codex") && text.contains("usage limit") && text.count < 100
                }
            }
            guard let header = observedHeader else {
                dumpOwnedObservation(host, reason: "actual_pane_quota_header_absent")
                throw Invalid.fixture("USAGE_NOTICE_INSTRUMENT_INVALID: actual collapsed quota header absent")
            }
            XCTAssertTrue(textValues(header).contains("Codex · spare · usage limit"),
                "USAGE_NOTICE_MUST_NAME_ACTUAL_PROVIDER_AND_ACCOUNT")
            XCTAssertFalse(labels.contains(deliveredError), "raw provider diagnostic must not spill into the collapsed pane header")
            XCTAssertEqual(driver.chat.quotaHold?.midTurn, midTurn,
                "Real prefixed error retains whether it interrupted a running turn")
            let global = (header as? any NSAccessibilityProtocol)?.accessibilityFrame()
                ?? (header as AnyObject).accessibilityFrame?() ?? .zero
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
                let rawReturn = pressUsingAX(usage)
                let immediateProject = driver.model.pendingUsageProject == project
                let immediateCommand = driver.model.pendingWindowCommand == "usageDetails"
                RunLoop.main.run(until: Date().addingTimeInterval(0.05))
                host.layoutSubtreeIfNeeded()
                print("USAGE_NOTICE_NAVIGATION class=\(NSStringFromClass(type(of: usage))) ax_return=\(rawReturn) immediate_project=\(immediateProject) immediate_command=\(immediateCommand) settled_project=\(driver.model.pendingUsageProject == project) settled_command=\(driver.model.pendingWindowCommand == "usageDetails")")
                // Off-screen AppKit can return false after dispatching the
                // installed action. Its actual effect is the delivery proof.
                XCTAssertEqual(driver.model.pendingUsageProject, project)
                XCTAssertEqual(driver.model.pendingWindowCommand, "usageDetails")
            }
            // The raw reset parser is presentation-only. The hold still has a resume
            // time (never held forever), but its source is our recheck timer and the
            // notice must not show that time as a reset.
            let hold = try XCTUnwrap(driver.chat.quotaHold)
            XCTAssertEqual(hold.resumeSource, .recheck, "no structured reset: the source is the recheck")
            let fallback = try XCTUnwrap(hold.resetsAt, "a limit hold always has a resume time")
            XCTAssertLessThanOrEqual(fallback.timeIntervalSinceNow, CommandemChat.noResetRecheck + 5)
            // Every label that carries the fallback time must say it is a recheck.
            let phrases = [ChatLimitDockPresentation.resetPhrase(fallback, now: Date()),
                           ChatUsageLimitPresentation.resetLabel(fallback)]
            let shownAsReset = labels.filter { label in
                phrases.contains { label.contains($0) } && !label.contains("Checking again")
            }
            XCTAssertTrue(shownAsReset.isEmpty, "RECHECK_FALLBACK_MUST_NOT_BE_SHOWN_AS_A_RESET: \(shownAsReset)")
            XCTAssertNil(driver.chat.limitResumeController?.pending,
                "This absolute raw hint does not change the existing qualified-resume contract")
        }
    }

    func testUsageNoticeNarrowLight() throws { try checkMountedUsageNotice(width: 420, dark: false) }
    func testUsageNoticeNarrowDark() throws { try checkMountedUsageNotice(width: 420, dark: true) }
    func testUsageNoticeWideLight() throws { try checkMountedUsageNotice(width: 980, dark: false) }
    func testUsageNoticeWideDark() throws { try checkMountedUsageNotice(width: 980, dark: true) }

    func testActualPrefixedCodexTurnFailureMidTurnReachesTheUsageNotice() throws {
        try checkMountedUsageNotice(width: 420, dark: false,
            errorMessage: "Codex turn failed: " + raw, midTurn: true,
            captureSuffix: "-prefixed-midturn")
    }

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
