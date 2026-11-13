import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Session-restore reliability (2026-10-12): a kill -9 / OS-killed wedge /
/// power loss skips the graceful quit path entirely (ChatRegistry.
/// stopAllForQuit never runs), so ChatProcessLedger.
/// reconcileOrphansFromPreviousLaunch() is the only place that can observe
/// "this exact pane+agent lane's subprocess outlived its owning app" --
/// recorded in ChatInterruptedPrefs and surfaced once the lane reconnects.
///
/// Mirrors ChatGracefulPauseResumeTests' style: no real `claude` subprocess,
/// no real stdin pipe. The precedent that matters here is the same one that
/// file states (`testSendWhileHeldQueuesLocallyAndForceBypasses` /
/// CommandemChat.send's `guard let stdin else { return }`): a stdin-less
/// send() is a silent, harmless no-op, which is exactly the proof these
/// tests need that `continueFromInterruption()` is a MANUAL, explicit send
/// rather than anything that could fire on its own.
@MainActor
final class ChatInterruptedNoticeTests: XCTestCase {
    private let runID = UUID().uuidString.prefix(8)
    private var allocatedKeys: [String] = []
    // ISOLATION: ChatInterruptedPrefs has no injectable `defaults` parameter.
    // The per-lane keys here were already UUID-qualified (no cross-process
    // collision in practice), but this still wrote into the real, shared
    // UserDefaults.standard domain -- routed through TestPrefsOverride for
    // the same reason every other converted suite in this target is.
    private var suiteName: String!
    private var defaults: UserDefaults!

    private func makeChat(pane suffix: String, agent: String = "claude") -> CommandemChat {
        let project = "interrupted-\(runID)-\(suffix)"
        let c = CommandemChat()
        c.registryProject = project
        c.registryPreferenceKey = project
        c.registryAgent = agent
        allocatedKeys.append(ChatRegistry.chatStorageKey(for: project, agent: agent))
        return c
    }

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-interrupted-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        for key in allocatedKeys { ChatInterruptedPrefs.clear(for: key) }
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    // MARK: - ChatInterruptedPrefs itself

    func testMarkConsumeIsReadOnce() {
        let key = "test-pref-\(runID)-a"
        allocatedKeys.append(key)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
        ChatInterruptedPrefs.mark(for: key)
        XCTAssertTrue(ChatInterruptedPrefs.isMarked(for: key))
        XCTAssertTrue(ChatInterruptedPrefs.consume(for: key), "first read must see the mark")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key), "consume clears it")
        XCTAssertFalse(ChatInterruptedPrefs.consume(for: key), "a second read must never see it again")
    }

    func testClearRemovesAnUnconsumedMark() {
        let key = "test-pref-\(runID)-b"
        allocatedKeys.append(key)
        ChatInterruptedPrefs.mark(for: key)
        ChatInterruptedPrefs.clear(for: key)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
    }

    // Additive-state tolerance: a garbage (non-boolean) value under the
    // raw key must degrade to "not marked", never crash -- the same
    // quarantine-corrupt-but-continue doctrine the file-backed stores use,
    // applied to this UserDefaults-backed one.
    func testGarbageValueDegradesToUnmarkedRatherThanCrashing() {
        let key = "test-pref-\(runID)-c"
        allocatedKeys.append(key)
        defaults.set(["unexpected": "shape"], forKey: "commandem.chatInterrupted.\(key)")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
        XCTAssertFalse(ChatInterruptedPrefs.consume(for: key))
    }

    // MARK: - CommandemChat wiring at the `ready` boundary

    func testApplyInterruptedNoticeShowsBannerOnceThenConsumesTheMarker() {
        let chat = makeChat(pane: "ready-once")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatInterruptedPrefs.mark(for: key)
        XCTAssertFalse(chat.interruptedNotice)
        chat.applyInterruptedNoticeIfAny()
        XCTAssertTrue(chat.interruptedNotice, "a marked lane must surface the banner on reconnect")
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key), "the durable marker must be consumed, not left for next time")
        // A later reconnect of the SAME lane for a DIFFERENT crash must not
        // find a stale mark lying around.
        chat.interruptedNotice = false
        chat.applyInterruptedNoticeIfAny()
        XCTAssertFalse(chat.interruptedNotice, "nothing marked now, so no banner")
    }

    func testApplyInterruptedNoticeIsANoOpWhenNothingWasMarked() {
        let chat = makeChat(pane: "ready-clean")
        chat.applyInterruptedNoticeIfAny()
        XCTAssertFalse(chat.interruptedNotice, "a normal relaunch with no crash must never show the banner")
    }

    func testDismissClearsTheBannerWithoutMarkingAnythingAgain() {
        let chat = makeChat(pane: "dismiss")
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatInterruptedPrefs.mark(for: key)
        chat.applyInterruptedNoticeIfAny()
        XCTAssertTrue(chat.interruptedNotice)
        chat.dismissInterruptedNotice()
        XCTAssertFalse(chat.interruptedNotice)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key), "dismiss must never resurrect the durable marker")
    }

    // The owner's explicit requirement: reconnecting/dismissing must never
    // spend a turn. A bare chat (no start(), no stdin) proves `send()` is a
    // silent no-op here -- `lastError` stays nil and no bubble is appended,
    // which is exactly the state `guard let stdin else { return }` leaves
    // behind (see CommandemChat.send). Continue is the ONLY action that
    // calls send() at all; Dismiss (above) never does.
    func testContinueIsAManualSendThatNeverFiresOnItsOwn() {
        let chat = makeChat(pane: "continue")
        chat.interruptedNotice = true
        XCTAssertTrue(chat.messages.isEmpty)
        chat.continueFromInterruption()
        XCTAssertFalse(chat.interruptedNotice, "Continue clears the banner")
        XCTAssertNil(chat.lastError, "a stdin-less send must stay a silent no-op, never surface an error")
        XCTAssertTrue(chat.messages.isEmpty, "with no live process, Continue's send() must not fabricate a bubble")
    }

    // Owner spec (2026-10-26, notice consolidation): the banner must clear
    // itself once the chat resumes or a new turn starts, not only via the
    // explicit Continue/Dismiss actions -- a user who ignores the banner and
    // just keeps typing has, by definition, already resumed the chat. Any
    // ordinary send() (even the stdin-less no-op this fixture proves is
    // otherwise harmless) must retire a stale notice.
    func testOrdinarySendClearsStaleInterruptedNoticeEvenWithoutContinue() {
        let chat = makeChat(pane: "ordinary-send")
        chat.interruptedNotice = true
        chat.send("A fresh unrelated message, not the Continue action")
        XCTAssertFalse(chat.interruptedNotice,
                       "a new turn starting means the chat resumed; the stale banner must clear itself")
    }

    // Owner spec, the named third clear condition: "the session is no longer
    // resumable". start() is the one place that always knows this -- its own
    // `process == nil` guard above already proved no live process exists, so
    // ANY start() call is about to replace whatever session the notice
    // described. A nil commandemPath is the documented test seam for
    // exercising start() with no real subprocess (see setLastStartArgsForTesting's
    // doc comment): start() runs every reset through its own early
    // `guard let commandemPath` bail, which sets a "Connecting..." notice and
    // spawns nothing.
    func testStartingAFreshSessionClearsAStaleInterruptedNoticeWithoutSending() {
        let chat = makeChat(pane: "start-fresh")
        chat.interruptedNotice = true
        chat.start(commandemPath: nil, project: "interrupted-\(runID)-start-fresh", mode: "default", resume: nil)
        XCTAssertFalse(chat.interruptedNotice,
                       "starting a new session means the old one is no longer resumable; the stale banner must clear")
        XCTAssertNil(chat.lastError, "the nil-commandemPath seam must stay a silent, non-error bail")
        XCTAssertTrue(chat.messages.isEmpty, "no real process means no fabricated transcript")
    }

    // An EMPTY/no-op send() attempt (nothing actually sent) must not clear
    // the notice -- only a genuine new turn counts as "resumed".
    func testEmptySendAttemptDoesNotClearTheNotice() {
        let chat = makeChat(pane: "empty-send")
        chat.interruptedNotice = true
        chat.send("   ")
        XCTAssertTrue(chat.interruptedNotice,
                      "an empty/no-op send is not a new turn and must not clear the banner")
    }

    // A cleanup receipt can come from an idle proxy. Mount the real banner
    // for that case, inspect its presented AX notice, and exercise its real
    // buttons. This catches both an unsupported mid-response claim and a
    // wiring regression without depending on source-text matching.
    func testMountedNoticeQualifiesIdleProxyReceiptAndKeepsActionsExplicit() throws {
        _ = NSApplication.shared
        let chat = makeChat(pane: "mounted-idle")
        let key = try XCTUnwrap(chat.unsentStorageKey)
        ChatInterruptedPrefs.mark(for: key)
        chat.applyInterruptedNoticeIfAny()
        XCTAssertFalse(chat.busy)
        XCTAssertTrue(chat.messages.isEmpty, "the receipt does not establish an active response")

        var continueCount = 0
        var dismissCount = 0
        let host = NSHostingView(rootView: ChatInterruptedBanner(onContinue: {
            continueCount += 1
            chat.continueFromInterruption()
        }, onDismiss: {
            dismissCount += 1
            chat.dismissInterruptedNotice()
        }).environment(\.accessibilityEnabled, true).frame(width: 720, height: 64)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 720, height: 64)
        let window = OffscreenNoticeWindow(contentRect:
            NSRect(x: -10000, y: -10000, width: 720, height: 64),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        defer { window.contentView = nil; window.close() }
        settle(host)

        let labels = accessibleObjects(in: host).flatMap(accessibilityLabels)
        XCTAssertTrue(labels.contains { $0.contains("may have been interrupted") },
                      "the mounted notice must disclose uncertainty")
        XCTAssertFalse(labels.contains { $0.localizedCaseInsensitiveContains("interrupted mid-response") },
                       "a live proxy receipt cannot prove active response interruption")
        XCTAssertEqual(continueCount, 0, "mounting/reconnecting must not send a request")
        XCTAssertEqual(dismissCount, 0)
        XCTAssertTrue(chat.interruptedNotice)
        try writeNoticeSnapshotIfRequested(host)

        try pressNoticeButton("Dismiss", in: host)
        XCTAssertEqual(dismissCount, 1)
        XCTAssertEqual(continueCount, 0, "Dismiss must not invoke Continue")
        XCTAssertFalse(chat.interruptedNotice)
        XCTAssertTrue(chat.messages.isEmpty)

        ChatInterruptedPrefs.mark(for: key)
        chat.applyInterruptedNoticeIfAny()
        XCTAssertEqual(continueCount, 0, "a later receipt still needs an explicit action")
        try pressNoticeButton("Continue", in: host)
        XCTAssertEqual(continueCount, 1)
        XCTAssertEqual(dismissCount, 1)
        XCTAssertFalse(chat.interruptedNotice)
        XCTAssertFalse(ChatInterruptedPrefs.isMarked(for: key))
        XCTAssertTrue(chat.messages.isEmpty, "the stdin-less fixture must not fabricate a response")
    }

    private final class OffscreenNoticeWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func settle(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
    }

    private func accessibleObjects(in host: NSView) -> [NSObject] {
        var queue: [Any] = [host]
        var seen = Set<ObjectIdentifier>()
        var objects: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            objects.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return objects
    }

    private func accessibilityLabels(_ object: NSObject) -> [String] {
        if let accessible = object as? any NSAccessibilityProtocol {
            return [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                    accessible.accessibilityValue() as? String].compactMap { $0 }
        }
        let dynamic: AnyObject = object
        // AppKit imports several incompatible accessibilityValue return
        // types, so dispatch this object-valued getter by its selector.
        let valueSelector = NSSelectorFromString("accessibilityValue")
        let value = object.responds(to: valueSelector)
            ? object.perform(valueSelector)?.takeUnretainedValue() as? String : nil
        return [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?(),
                value].compactMap { $0 }
    }

    private func pressNoticeButton(_ label: String, in host: NSView) throws {
        let objects = accessibleObjects(in: host)
        let matches = objects.filter { object in
            let role: NSAccessibility.Role?
            if let accessible = object as? any NSAccessibilityProtocol {
                role = accessible.accessibilityRole()
            } else {
                role = (object as AnyObject).accessibilityRole?()
            }
            return role == .button && accessibilityLabels(object).contains(label)
        }
        if matches.isEmpty {
            // Only this owned, fixed-text fixture is inspected; no desktop or
            // application-wide accessibility tree is read.
            for object in objects.prefix(30) {
                let role = (object as AnyObject).accessibilityRole?()
                print("INTERRUPTED_NOTICE_AX role=\(String(describing: role)) labels=\(accessibilityLabels(object))")
            }
        }
        let button = try XCTUnwrap(matches.first, "mounted button \(label) must exist")
        XCTAssertEqual(matches.count, 1, "the action target must be unique")
        if let accessible = button as? any NSAccessibilityProtocol {
            XCTAssertTrue(accessible.isAccessibilityEnabled())
            XCTAssertTrue(accessible.accessibilityPerformPress(), "the mounted press must be delivered")
        } else {
            XCTAssertTrue((button as AnyObject).accessibilityPerformPress?() == true,
                          "the mounted press must be delivered")
        }
        settle(host)
    }

    private func writeNoticeSnapshotIfRequested(_ host: NSView) throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_INTERRUPTED_NOTICE_SNAPSHOT"],
              !path.isEmpty else { return }
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        try png.write(to: URL(fileURLWithPath: path), options: .atomic)
    }
}
