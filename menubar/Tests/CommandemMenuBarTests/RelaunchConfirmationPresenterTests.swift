import AppKit
import XCTest
@testable import CommandemMenuBar

/// Calls the SAME presenter production effects.confirm uses. No fake presenter,
/// modal loop, NSApp activation, owner input, or order-front request is used.
/// AppKit refusing the hidden owned parent is INSTRUMENT_INVALID, not a skip.
@MainActor
final class RelaunchConfirmationPresenterTests: XCTestCase {
    private enum Invalid: Error { case fixture(String) }
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: frameRect.size)
        }
    }
    @MainActor private final class ResponseBox { var values: [Bool] = [] }

    private func rows(_ count: Int) -> [RelaunchGuardChat] {
        (0..<count).map { index in
            .init(id: "synthetic-presenter-\(index)", label: "Synthetic project · Chat \(index)",
                  agent: "claude", busy: false, live: true, pid: nil, willDetach: false)
        }
    }

    private func pump(until condition: () -> Bool) -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        while !condition() && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        return condition()
    }

    private func logPresentedKeyState(_ stage: String, alert: NSAlert) {
        let cell = alert.window.defaultButtonCell
        let defaultIndex = alert.buttons.firstIndex { ($0.cell as? NSButtonCell) === cell }.map(String.init) ?? "nil"
        let first = alert.window.firstResponder.map { String(reflecting: type(of: $0)) } ?? "nil"
        let nextResponder = alert.window.firstResponder?.nextResponder.map { String(reflecting: type(of: $0)) } ?? "nil"
        let buttons = alert.buttons.enumerated().map { index, button in
            let action = button.action.map { NSStringFromSelector($0) } ?? "nil"
            return "b\(index){key=\(String(reflecting: button.keyEquivalent)),mask=\(button.keyEquivalentModifierMask.rawValue),enabled=\(button.isEnabled),owned=\(button.window === alert.window),action=\(action)}"
        }.joined(separator: " ")
        print("RELAUNCH_PRESENTER_KEYS stage=\(stage) defaultindex=\(defaultIndex) firstresponder=\(first) nextresponder=\(nextResponder) keywindow=\(alert.window.isKeyWindow) mainwindow=\(alert.window.isMainWindow) \(buttons)")
    }

    private func withOwnedSheet(count: Int = 1, chats: [RelaunchGuardChat]? = nil,
                                 _ body: (NSWindow, NSAlert, ResponseBox) throws -> Void) throws {
        _ = NSApplication.shared
        guard AppUpdateWatch.activeRelaunchConfirmationForTesting == nil else {
            throw Invalid.fixture("INSTRUMENT_INVALID: another confirmation is retained")
        }
        let testPID = ProcessInfo.processInfo.processIdentifier
        let initiallyForeground = NSWorkspace.shared.frontmostApplication?.processIdentifier == testPID
        func noFixtureActivation() -> Bool {
            initiallyForeground || NSWorkspace.shared.frontmostApplication?.processIdentifier != testPID
        }
        let parent = OffscreenWindow(contentRect: CGRect(x: -20000, y: -20000, width: 640, height: 480),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        parent.isReleasedWhenClosed = false
        parent.contentView = NSView(frame: CGRect(x: 0, y: 0, width: 640, height: 480))
        parent.initialFirstResponder = nil
        parent.setFrame(NSRect(x: -20000, y: -20000, width: 640, height: 480), display: false)
        let parentHidden = !parent.isVisible
        let parentNonKey = !parent.isKeyWindow
        let parentNonMain = !parent.isMainWindow
        let parentOffscreen = NSScreen.screens.allSatisfy { !$0.frame.intersects(parent.frame) }
        print("RELAUNCH_PRESENTER_PARENT frame=\(NSStringFromRect(parent.frame)) hidden=\(parentHidden) nonkey=\(parentNonKey) nonmain=\(parentNonMain) cankey=\(parent.canBecomeKey) canmain=\(parent.canBecomeMain) offscreen=\(parentOffscreen)")
        guard parentHidden, parentNonKey, parentNonMain, !parent.canBecomeKey, !parent.canBecomeMain, parentOffscreen else {
            parent.close()
            throw Invalid.fixture("INSTRUMENT_INVALID: parent must be owned, hidden, non-key/main and offscreen")
        }
        let response = ResponseBox()
        var ownedAlert: NSAlert?
        defer {
            if let alert = ownedAlert {
                if alert.window.sheetParent === parent {
                    NSApp.endSheet(alert.window, returnCode: NSApplication.ModalResponse.abort.rawValue)
                }
                alert.window.orderOut(nil)
                _ = pump { parent.attachedSheet == nil && AppUpdateWatch.activeRelaunchConfirmationForTesting == nil }
                alert.window.close()
            }
            parent.orderOut(nil)
            parent.contentView = nil
            parent.close()
            XCTAssertTrue(noFixtureActivation(),
                          "INSTRUMENT_INVALID: fixture must not activate the test application")
        }
        AppUpdateWatch.presentRelaunchConfirmation(chats: chats ?? rows(count), parent: parent) {
            response.values.append($0)
        }
        let attached = pump {
            if let alert = AppUpdateWatch.activeRelaunchConfirmationForTesting {
                ownedAlert = alert
                return parent.attachedSheet === alert.window && alert.window.sheetParent === parent
            }
            return false
        }
        guard attached, let alert = ownedAlert else {
            throw Invalid.fixture("INSTRUMENT_INVALID: AppKit did not attach the real alert to the hidden parent")
        }
        let sheetOffscreen = NSScreen.screens.allSatisfy { !$0.frame.intersects(alert.window.frame) }
        print("RELAUNCH_PRESENTER_SHEET parentframe=\(NSStringFromRect(parent.frame)) parentvisible=\(parent.isVisible) parentkey=\(parent.isKeyWindow) parentmain=\(parent.isMainWindow) sheetframe=\(NSStringFromRect(alert.window.frame)) sheetvisible=\(alert.window.isVisible) sheetkey=\(alert.window.isKeyWindow) sheetmain=\(alert.window.isMainWindow) sheetoffscreen=\(sheetOffscreen) fixtureactivation=\(!noFixtureActivation())")
        guard !parent.isKeyWindow, !parent.isMainWindow,
              !alert.window.isKeyWindow, !alert.window.isMainWindow,
              NSScreen.screens.allSatisfy({ !$0.frame.intersects(parent.frame) && !$0.frame.intersects(alert.window.frame) }),
              noFixtureActivation() else {
            throw Invalid.fixture("INSTRUMENT_INVALID: real sheet must remain owned, offscreen and non-key/main without activation")
        }
        logPresentedKeyState("after-attach", alert: alert)
        XCTAssertTrue(response.values.isEmpty, "Attaching a sheet cannot manufacture consent")
        try body(parent, alert, response)
    }

    func testRealNotNowButtonCompletesFalseOnce() throws {
        try withOwnedSheet { parent, alert, response in
            alert.buttons[0].performClick(nil)
            XCTAssertTrue(pump { response.values.count == 1 && parent.attachedSheet == nil },
                          "Real AppKit Not now must deliver the presenter callback")
            XCTAssertEqual(response.values, [false])
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting)
        }
    }

    func testRealRelaunchButtonCompletesTrueOnce() throws {
        try withOwnedSheet { parent, alert, response in
            alert.buttons[1].performClick(nil)
            XCTAssertTrue(pump { response.values.count == 1 && parent.attachedSheet == nil },
                          "Real AppKit Relaunch button must deliver the presenter callback")
            XCTAssertEqual(response.values, [true])
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting)
        }
    }

    func testOwnedEscapeKeyEventChoosesNotNow() throws {
        try withOwnedSheet { parent, alert, response in
            let event = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: alert.window.windowNumber,
                context: nil, characters: "\u{1b}", charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53))
            logPresentedKeyState("escape-before-key-equivalent", alert: alert)
            XCTAssertTrue(alert.window.defaultButtonCell === (alert.buttons[0].cell as? NSButtonCell),
                          "Escape support must preserve Not now as the native Return default")
            let handled = alert.window.performKeyEquivalent(with: event)
            XCTAssertTrue(handled, "SEMANTIC_RED: Escape must reach the owned Not now button")
            XCTAssertTrue(pump { response.values.count == 1 && parent.attachedSheet == nil },
                          "SEMANTIC_RED: the real Escape route must complete cancellation")
            XCTAssertEqual(response.values, [false])
        }
    }


    func testSingleChatCopyAndActualSafeDefault() throws {
        try withOwnedSheet { _, alert, _ in
            XCTAssertEqual(alert.buttons[1].title, "Relaunch, stopping 1 busy chat")
            XCTAssertEqual(alert.messageText, "A busy chat will stop")
            XCTAssertTrue(alert.informativeText.hasPrefix("Stopping interrupts running work."))
            XCTAssertEqual(alert.buttons[0].title, "Not now")
            XCTAssertTrue(alert.window.defaultButtonCell === (alert.buttons[0].cell as? NSButtonCell),
                          "Return's native default cell must remain Not now alongside the Escape route")
            XCTAssertEqual(alert.buttons[1].keyEquivalent, "")
        }
    }

    func testActualTwoHundredChatSheetHasVoiceOverListLabelAndBoundedWindow() throws {
        try withOwnedSheet(count: 200) { _, alert, _ in
            let list = try XCTUnwrap(alert.accessoryView as? NSScrollView)
            let text = try XCTUnwrap(list.documentView as? NSTextView)
            XCTAssertEqual(list.accessibilityLabel(), "Busy chats that will stop")
            XCTAssertTrue(text.string.contains("Chat 0"))
            XCTAssertFalse(text.string.contains("Chat 199"), "a read cap is not a render cap: rows are capped")
            XCTAssertTrue(text.string.contains("and 150 more"))
            XCTAssertLessThanOrEqual(alert.window.frame.height, 600)
            XCTAssertLessThanOrEqual(list.frame.height, 240)
            XCTAssertGreaterThan(text.frame.height, list.contentView.bounds.height)
        }
    }

    func testUnknownWorkIsExplicitOnTheRealConfirmation() throws {
        var chat = rows(1)[0]
        chat.workUncertain = true
        chat.disposition = .unknown(.separateHost)
        try withOwnedSheet(chats: [chat]) { _, alert, _ in
            XCTAssertEqual(alert.messageText, "Some chats could not be checked")
            XCTAssertTrue(alert.informativeText.contains("Commandem could not tell whether these are busy."))
            XCTAssertEqual(alert.buttons[1].title, "Relaunch, stopping 1 unchecked chat")
            XCTAssertEqual(alert.buttons[0].title, "Not now")
        }
    }

    func testDismissCompletesOnlyOwnedConfirmationFalseOnce() throws {
        try withOwnedSheet { parent, _, response in
            AppUpdateWatch.dismissRelaunchConfirmation()
            XCTAssertTrue(pump { parent.attachedSheet == nil && response.values.count == 1 })
            XCTAssertEqual(response.values, [false])
            XCTAssertNil(AppUpdateWatch.activeRelaunchConfirmationForTesting)
            AppUpdateWatch.dismissRelaunchConfirmation()
            XCTAssertEqual(response.values, [false], "Repeated dismissal cannot manufacture another response")
        }
    }

    func testActualRefusalReplacesRetiredConfirmationOnItsOwnedParent() throws {
        try withOwnedSheet { parent, _, response in
            var refusal: NSAlert?
            defer {
                if let refusal {
                    if refusal.window.sheetParent === parent { NSApp.endSheet(refusal.window, returnCode: NSApplication.ModalResponse.abort.rawValue) }
                    refusal.window.orderOut(nil)
                    _ = pump { AppUpdateWatch.activeRelaunchRefusalForTesting == nil }
                    refusal.window.close()
                }
            }
            AppUpdateWatch.presentRelaunchRefusal(reason: "Relaunch timed out. Try again.", parent: parent)
            let attached = pump {
                refusal = AppUpdateWatch.activeRelaunchRefusalForTesting
                return refusal.map { parent.attachedSheet === $0.window && $0.window.sheetParent === parent } == true
            }
            guard attached, let alert = refusal else {
                throw Invalid.fixture("INSTRUMENT_INVALID: real refusal did not attach to the owned hidden parent")
            }
            guard !parent.isKeyWindow, !parent.isMainWindow, !alert.window.isKeyWindow, !alert.window.isMainWindow,
                  NSScreen.screens.allSatisfy({ !$0.frame.intersects(alert.window.frame) }) else {
                throw Invalid.fixture("INSTRUMENT_INVALID: refusal must remain owned, non-key/main and offscreen")
            }
            XCTAssertEqual(response.values, [false])
            XCTAssertEqual(alert.messageText, "Relaunch paused")
            XCTAssertEqual(alert.informativeText, "Relaunch timed out. Try again.")
            XCTAssertEqual(alert.buttons.count, 1)
            alert.buttons[0].performClick(nil)
            XCTAssertTrue(pump { parent.attachedSheet == nil && AppUpdateWatch.activeRelaunchRefusalForTesting == nil })
            XCTAssertEqual(response.values, [false], "Visible refusal cannot imply relaunch consent")
        }
    }


    private func requireOwnedRefusal(on parent: NSWindow) throws -> NSAlert {
        var refusal: NSAlert?
        let attached = pump {
            refusal = AppUpdateWatch.activeRelaunchRefusalForTesting
            return refusal.map { parent.attachedSheet === $0.window && $0.window.sheetParent === parent } == true
        }
        guard attached, let alert = refusal, !parent.isKeyWindow, !parent.isMainWindow,
              !alert.window.isKeyWindow, !alert.window.isMainWindow,
              NSScreen.screens.allSatisfy({ !$0.frame.intersects(parent.frame) && !$0.frame.intersects(alert.window.frame) }) else {
            throw Invalid.fixture("INSTRUMENT_INVALID: real refusal must attach to the owned offscreen non-key/main parent")
        }
        return alert
    }

    private func closeOwnedRefusal(_ alert: NSAlert, parent: NSWindow) {
        if alert.window.sheetParent === parent {
            NSApp.endSheet(alert.window, returnCode: NSApplication.ModalResponse.abort.rawValue)
        }
        alert.window.orderOut(nil)
        _ = pump { AppUpdateWatch.activeRelaunchRefusalForTesting == nil }
        alert.window.close()
    }

    func testAdmissionResetDismissesActualRetainedRefusalSheet() throws {
        try withOwnedSheet { parent, _, response in
            AppUpdateWatch.presentRelaunchRefusal(reason: "Relaunch timed out. Try again.", parent: parent)
            let refusal = try requireOwnedRefusal(on: parent)
            defer { closeOwnedRefusal(refusal, parent: parent) }
            XCTAssertEqual(response.values, [false])
            AppUpdateWatch.resetGuardForTesting()
            XCTAssertNil(AppUpdateWatch.activeRelaunchRefusalForTesting,
                         "SEMANTIC_RED: reset must retire refusal retention before native dismissal")
            XCTAssertTrue(pump { parent.attachedSheet == nil },
                          "SEMANTIC_RED: reset must dismiss the actual owned refusal sheet")
            XCTAssertEqual(response.values, [false], "Reset never manufactures consent")
        }
    }

    func testResetBeforeQueuedRefusalCannotPresentOldAlertOrClearFreshAlert() throws {
        try withOwnedSheet { parent, _, response in
            // No run-loop pumping between these calls: the old refusal's real
            // presentation block is queued before reset and the fresh request.
            AppUpdateWatch.presentRelaunchRefusal(reason: "Relaunch timed out. Try again.", parent: parent)
            let retired = try XCTUnwrap(AppUpdateWatch.activeRelaunchRefusalForTesting)
            AppUpdateWatch.resetGuardForTesting()
            XCTAssertNil(AppUpdateWatch.activeRelaunchRefusalForTesting,
                         "SEMANTIC_RED: reset must retire a not-yet-presented refusal")
            AppUpdateWatch.presentRelaunchRefusal(reason: "Chat state kept changing. Try relaunching again.", parent: parent)
            let fresh = try XCTUnwrap(AppUpdateWatch.activeRelaunchRefusalForTesting)
            defer {
                closeOwnedRefusal(fresh, parent: parent)
                if retired !== fresh { retired.window.orderOut(nil); retired.window.close() }
            }
            XCTAssertFalse(retired === fresh, "SEMANTIC_RED: a new attempt must not reuse a retired alert")
            let presented = try requireOwnedRefusal(on: parent)
            XCTAssertTrue(presented === fresh)
            XCTAssertTrue(AppUpdateWatch.activeRelaunchRefusalForTesting === fresh,
                          "The stale queued presentation must not clear fresh retention")
            XCTAssertFalse(parent.attachedSheet === retired.window)
            XCTAssertEqual(fresh.informativeText, "Chat state kept changing. Try relaunching again.")
            XCTAssertEqual(response.values, [false])
            fresh.buttons[0].performClick(nil)
            XCTAssertTrue(pump { parent.attachedSheet == nil && AppUpdateWatch.activeRelaunchRefusalForTesting == nil })
        }
    }

}
