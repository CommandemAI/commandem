import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectNewsVisibilityProbeTests: XCTestCase {
    private final class NonKeyWindow: NSWindow {
        override var canBecomeKey: Bool { false }
    }

    private func makeWindow() -> NSWindow {
        _ = NSApplication.shared
        let window = NonKeyWindow(contentRect: NSRect(x: 20, y: 20, width: 180, height: 120),
                                  styleMask: [.titled, .miniaturizable],
                                  backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSView(frame: window.contentLayoutRect)
        return window
    }

    private func close(_ window: NSWindow, _ probe: ProjectNewsVisibilityNSView) {
        probe.dismantle()
        window.contentView = nil
        window.orderOut(nil)
        window.close()
    }

    /// A queue barrier, not elapsed-time evidence. Probe callbacks scheduled
    /// before this marker must have run; no global app or provider is launched.
    private func drain() async {
        await withCheckedContinuation { continuation in
            DispatchQueue.main.async { continuation.resume() }
        }
    }

    func testOrderedPolicyDiscriminatesEachVisibilityPredicate() {
        let policy = ProjectNewsVisibilityPolicy.orderedWindow
        XCTAssertTrue(policy.permits(attached: true, windowVisible: true, miniaturized: false,
                                     applicationHidden: false, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: false, windowVisible: true, miniaturized: false,
                                      applicationHidden: false, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: true, windowVisible: false, miniaturized: false,
                                      applicationHidden: false, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: true, windowVisible: true, miniaturized: true,
                                      applicationHidden: false, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: true, windowVisible: true, miniaturized: false,
                                      applicationHidden: true, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: true, windowVisible: true, miniaturized: false,
                                      applicationHidden: false, hiddenAncestor: true))
    }

    func testExplicitFixturePolicyStillRequiresAttachmentAndUnhiddenAncestors() {
        let policy = ProjectNewsVisibilityPolicy.attachedForTesting
        XCTAssertTrue(policy.permits(attached: true, windowVisible: false, miniaturized: true,
                                     applicationHidden: true, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: false, windowVisible: true, miniaturized: false,
                                      applicationHidden: false, hiddenAncestor: false))
        XCTAssertFalse(policy.permits(attached: true, windowVisible: true, miniaturized: false,
                                      applicationHidden: false, hiddenAncestor: true))
    }

    func testNativeAttachmentAndAncestorHidingPublishDeferredTransitions() async {
        let window = makeWindow()
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(policy: .attachedForTesting,
                                               onVisibility: { deliveries.append($0) },
                                               onDismantle: {})
        defer { close(window, probe) }
        let ancestor = NSView(frame: .zero)
        window.contentView!.addSubview(ancestor)
        ancestor.addSubview(probe)
        XCTAssertEqual(deliveries, [], "native attachment must not publish during view update")
        await drain()
        XCTAssertEqual(deliveries, [true])
        ancestor.isHidden = true
        XCTAssertEqual(deliveries, [true])
        await drain()
        XCTAssertEqual(deliveries, [true, false])
        ancestor.isHidden = false
        await drain()
        XCTAssertEqual(deliveries, [true, false, true])
        probe.removeFromSuperview()
        await drain()
        XCTAssertEqual(deliveries, [true, false, true, false])
    }

    func testSameTurnChangesCoalesceAndFrameChangesDoNotPublish() async {
        let window = makeWindow()
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(policy: .attachedForTesting,
                                               onVisibility: { deliveries.append($0) },
                                               onDismantle: {})
        defer { close(window, probe) }
        window.contentView!.addSubview(probe)
        probe.isHidden = true
        probe.isHidden = false
        await drain()
        XCTAssertEqual(deliveries, [true], "coalescing reads the latest native state")
        probe.frame = NSRect(x: 0, y: 0, width: 90, height: 20)
        window.contentView!.frame.size.width = 200
        await drain()
        XCTAssertEqual(deliveries, [true], "frame/scroll layout is not reader visibility")
    }

    func testAncestorSubtreeReparentWithinOneWindowTracksNewHiddenAncestor() async {
        let window = makeWindow()
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(policy: .attachedForTesting,
                                               onVisibility: { deliveries.append($0) },
                                               onDismantle: {})
        defer { close(window, probe) }
        let oldParent = NSView(frame: .zero), newParent = NSView(frame: .zero)
        let subtree = NSView(frame: .zero)
        window.contentView!.addSubview(oldParent)
        window.contentView!.addSubview(newParent)
        oldParent.addSubview(subtree)
        subtree.addSubview(probe)
        await drain()
        XCTAssertEqual(deliveries, [true])
        newParent.addSubview(subtree)
        await drain()
        XCTAssertEqual(deliveries, [true], "visible-to-visible same-window reparent coalesces")
        newParent.isHidden = true
        await drain()
        XCTAssertEqual(deliveries, [true, false])
        newParent.isHidden = false
        await drain()
        XCTAssertEqual(deliveries, [true, false, true])
        oldParent.isHidden = true
        await drain()
        XCTAssertEqual(deliveries, [true, false, true], "old ancestry cannot hide the moved subtree")
    }

    func testActualWindowOrderOutAndRestoreWithoutBecomingKey() async {
        let window = makeWindow()
        let visible = expectation(description: "ordered window visible")
        let hidden = expectation(description: "orderOut hidden")
        let restored = expectation(description: "ordered window restored")
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(onVisibility: { value in
            deliveries.append(value)
            if deliveries == [true] { visible.fulfill() }
            if deliveries == [true, false] { hidden.fulfill() }
            if deliveries == [true, false, true] { restored.fulfill() }
        }, onDismantle: {})
        defer { close(window, probe) }
        window.contentView!.addSubview(probe)
        window.orderFront(nil)
        await fulfillment(of: [visible], timeout: 2)
        XCTAssertFalse(window.isKeyWindow)
        window.orderOut(nil)
        await fulfillment(of: [hidden], timeout: 2)
        window.orderFront(nil)
        await fulfillment(of: [restored], timeout: 2)
        XCTAssertEqual(deliveries, [true, false, true])
        XCTAssertFalse(window.isKeyWindow, "another visible window need not own keyboard focus")
    }

    func testActualMiniaturizeAndDeminiaturizeDelivery() async {
        let window = makeWindow()
        let visible = expectation(description: "visible before miniaturize")
        let hidden = expectation(description: "miniaturized")
        let restored = expectation(description: "deminiaturized")
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(onVisibility: { value in
            deliveries.append(value)
            if deliveries == [true] { visible.fulfill() }
            if deliveries == [true, false] { hidden.fulfill() }
            if deliveries == [true, false, true] { restored.fulfill() }
        }, onDismantle: {})
        defer { close(window, probe) }
        window.contentView!.addSubview(probe)
        window.orderFront(nil)
        await fulfillment(of: [visible], timeout: 2)
        window.miniaturize(nil)
        await fulfillment(of: [hidden], timeout: 2)
        XCTAssertTrue(window.isMiniaturized)
        window.deminiaturize(nil)
        await fulfillment(of: [restored], timeout: 2)
        XCTAssertFalse(window.isMiniaturized)
        XCTAssertEqual(deliveries, [true, false, true])
    }

    func testClosingAndReorderingSameRetainedWindowClearsCloseFence() async {
        let window = makeWindow()
        let visible = expectation(description: "visible before close")
        let closed = expectation(description: "retained window closed")
        let reopened = expectation(description: "same window ordered again")
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(onVisibility: { value in
            deliveries.append(value)
            if deliveries == [true] { visible.fulfill() }
            if deliveries == [true, false] { closed.fulfill() }
            if deliveries == [true, false, true] { reopened.fulfill() }
        }, onDismantle: {})
        defer { close(window, probe) }
        window.contentView!.addSubview(probe)
        window.orderFront(nil)
        await fulfillment(of: [visible], timeout: 2)
        window.close()
        await fulfillment(of: [closed], timeout: 2)
        XCTAssertTrue(probe.window === window, "control must retain the same native attachment")
        window.orderFront(nil)
        await fulfillment(of: [reopened], timeout: 2)
        XCTAssertEqual(deliveries, [true, false, true])
    }

    func testAppHideSubscriptionUsesHiddenPredicateWithoutHidingGlobalTestApp() async {
        let window = makeWindow()
        let center = NotificationCenter()
        var appHidden = false
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(center: center,
                                               applicationHidden: { appHidden },
                                               onVisibility: { deliveries.append($0) },
                                               onDismantle: {})
        defer { close(window, probe) }
        window.contentView!.addSubview(probe)
        window.orderFront(nil)
        await drain()
        XCTAssertEqual(deliveries, [true])
        appHidden = true
        center.post(name: NSApplication.didHideNotification, object: NSApp)
        await drain()
        XCTAssertEqual(deliveries, [true, false])
        appHidden = false
        center.post(name: NSApplication.didUnhideNotification, object: NSApp)
        await drain()
        XCTAssertEqual(deliveries, [true, false, true])
    }

    func testDismantleCancelsQueuedVisibleAndReleasesSynchronouslyExactlyOnce() async {
        let window = makeWindow()
        var deliveries: [Bool] = []
        var releases = 0
        let probe = ProjectNewsVisibilityNSView(policy: .attachedForTesting,
                                               onVisibility: { deliveries.append($0) },
                                               onDismantle: { releases += 1 })
        defer { close(window, probe) }
        window.contentView!.addSubview(probe)
        probe.dismantle()
        XCTAssertEqual(releases, 1, "resource release cannot wait for a queued false")
        probe.dismantle()
        await drain()
        XCTAssertEqual(releases, 1)
        XCTAssertEqual(deliveries, [], "queued visible cannot resurrect a dismantled owner")
        probe.configure(policy: .attachedForTesting, onVisibility: { deliveries.append($0) },
                        onDismantle: { releases += 1 })
        probe.isHidden = true
        probe.isHidden = false
        await drain()
        XCTAssertEqual(releases, 1)
        XCTAssertEqual(deliveries, [])
    }

    func testVisibleDismantleDoesNotQueueAFalseAgainstReplacementMount() async {
        let window = makeWindow()
        var old: [Bool] = [], replacement: [Bool] = []
        var oldReleases = 0
        let probe = ProjectNewsVisibilityNSView(policy: .attachedForTesting,
                                               onVisibility: { old.append($0) },
                                               onDismantle: { oldReleases += 1 })
        window.contentView!.addSubview(probe)
        await drain()
        XCTAssertEqual(old, [true])
        probe.isHidden = true // queued false belongs only to this mount
        probe.dismantle()
        let newer = ProjectNewsVisibilityNSView(policy: .attachedForTesting,
                                               onVisibility: { replacement.append($0) },
                                               onDismantle: {})
        defer { close(window, newer) }
        window.contentView!.addSubview(newer)
        await drain()
        XCTAssertEqual(oldReleases, 1)
        XCTAssertEqual(old, [true])
        XCTAssertEqual(replacement, [true])
    }

    func testMovingBetweenWindowsRebindsNotificationOwnership() async {
        let first = makeWindow(), second = makeWindow()
        let center = NotificationCenter()
        var deliveries: [Bool] = []
        let probe = ProjectNewsVisibilityNSView(policy: .attachedForTesting, center: center,
                                               onVisibility: { deliveries.append($0) },
                                               onDismantle: {})
        defer { close(first, probe); close(second, probe) }
        first.contentView!.addSubview(probe)
        await drain()
        second.contentView!.addSubview(probe)
        await drain()
        center.post(name: NSWindow.willCloseNotification, object: first)
        await drain()
        XCTAssertEqual(deliveries, [true], "an old window no longer owns this attachment")
        center.post(name: NSWindow.willCloseNotification, object: second)
        await drain()
        XCTAssertEqual(deliveries, [true, false])
    }
}
