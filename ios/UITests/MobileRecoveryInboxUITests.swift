import XCTest
import UIKit

/// Ordinary Inbox + Settings > Diagnostics navigation and DEBUG-only
/// synthetic demo fixtures. These controls never configure a Mac, contact a
/// provider or retry delivery.
final class MobileRecoveryInboxUITests: XCTestCase {
    private var app: XCUIApplication!
    private var expectedDynamicTypeSize = "large"

    override func setUp() {
        continueAfterFailure = false
        app = XCUIApplication()
        expectedDynamicTypeSize = "large"
        app.launchArguments = ["-UIPreferredContentSizeCategoryName", UIContentSizeCategory.large.rawValue]
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "approvals"
    }

    func testReviewOpensSyntheticRecoveryDocumentAndRefreshPreservesEvidence() {
        openInbox()
        assertPopulatedEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-populated")

        app.buttons["recovery.inbox.refresh"].tap()
        assertPopulatedEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-refreshed")
        captureDocumentBottom(prefix: "mobile-recovery-inbox-populated")
    }

    func testReviewEntryRemainsReachableWhileEmptyLoadingOrFailed() {
        assertReviewStatesCanOpenInbox(prefix: "mobile-recovery-review")
    }

    func testEmptySnapshotIsNotAnErrorOrSyntheticConflict() {
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_REVIEW_STATE"] = "empty"
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_INBOX"] = "empty"
        openInbox(reviewState: "empty")
        assertEmptyEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-empty")

        app.buttons["recovery.inbox.refresh"].tap()
        assertEmptyEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-empty-refreshed")
    }

    func testInvalidEvidenceStaysContentFreeAndRetryOnlyLoadsAgain() {
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_REVIEW_STATE"] = "failed"
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_INBOX"] = "invalid"
        openInbox(reviewState: "failed")
        assertInvalidEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-invalid")

        app.buttons["recovery.inbox.refresh"].tap()
        assertInvalidEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-invalid-retry-load")
    }

    func testDocumentAndReadOnlyControlsRemainReachableAtAccessibilityTextSize() {
        useAccessibilityTextSize()
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_REVIEW_STATE"] = "empty"
        openInbox(reviewState: "empty")
        assertPopulatedEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-accessibility-text")

        app.buttons["recovery.inbox.refresh"].tap()
        assertPopulatedEvidence()
        assertReadOnlyControls()
        captureDocumentBottom(prefix: "mobile-recovery-inbox-accessibility-text")
    }

    func testEmptySnapshotRemainsDistinctAtAccessibilityTextSize() {
        useAccessibilityTextSize()
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_REVIEW_STATE"] = "empty"
        app.launchEnvironment["COMMANDEM_IOS_RECOVERY_INBOX"] = "empty"
        openInbox(reviewState: "empty")
        assertEmptyEvidence()
        assertReadOnlyControls()
        capture("mobile-recovery-inbox-empty-accessibility-text")
        captureDocumentBottom(prefix: "mobile-recovery-inbox-empty-accessibility-text")
    }

    func testReviewFailureAndLoadingNavigationSurviveAccessibilityTextSize() {
        useAccessibilityTextSize()
        assertReviewStatesCanOpenInbox(prefix: "mobile-recovery-review-accessibility-text")
    }

    private func useAccessibilityTextSize() {
        let category = UIContentSizeCategory.accessibilityExtraExtraExtraLarge.rawValue
        expectedDynamicTypeSize = "accessibility5"
        print("mobile_recovery_inbox_accessibility requested_category=\(category)")
        app.launchArguments = ["-UIPreferredContentSizeCategoryName", category]
    }

    private func assertReviewStatesCanOpenInbox(prefix: String) {
        for state in ["empty", "loading", "failed"] {
            app.launchEnvironment["COMMANDEM_IOS_RECOVERY_REVIEW_STATE"] = state
            openInbox(reviewState: state, reviewCapture: "\(prefix)-\(state)")
            assertPopulatedEvidence()
            assertReadOnlyControls()
            capture("\(prefix)-\(state)-inbox")
            app.terminate()
        }
    }

    private func openInbox(reviewState: String? = nil, reviewCapture: String? = nil) {
        app.launch()
        XCTAssertTrue(app.navigationBars["Inbox"].waitForExistence(timeout: 5))
        if let reviewState {
            let title: String
            switch reviewState {
            case "empty": title = "Review queue clear"
            case "loading": title = "Loading review queue…"
            case "failed": title = "Couldn't load review queue"
            default: XCTFail("Unsupported synthetic Review state"); return
            }
            let state = app.descendants(matching: .any)
                .matching(NSPredicate(format: "label == %@", title)).firstMatch
            XCTAssertTrue(state.waitForExistence(timeout: 5))
            XCTAssertFalse(app.descendants(matching: .any)["review.list"].exists)
        } else {
            XCTAssertTrue(app.descendants(matching: .any)["review.list"].waitForExistence(timeout: 5))
        }
        if let reviewCapture { capture(reviewCapture) }
        // Recovery inbox lives under Settings > Diagnostics now (a read-only
        // evidence screen, not primary Inbox navigation) -- it stays reachable
        // regardless of the Inbox tab's own state, which is exactly what this
        // helper is exercised against (empty/loading/failed, see below).
        app.buttons["Status"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["status.list"].waitForExistence(timeout: 5))
        app.buttons["status.settings"].tap()
        XCTAssertTrue(app.navigationBars["Settings"].waitForExistence(timeout: 5))
        let link = app.buttons["diagnostics.recovery-inbox"]
        XCTAssertTrue(link.waitForExistence(timeout: 5))
        reveal(link) // the Diagnostics section can sit below the fold at accessibility text sizes
        XCTAssertTrue(link.isHittable)
        link.tap()
        XCTAssertTrue(app.navigationBars["Recovery inbox"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["recovery.inbox.demo"].waitForExistence(timeout: 5))
        capture("mobile-recovery-inbox-page-initial-\(expectedDynamicTypeSize)")
    }

    private var document: XCUIElement {
        app.staticTexts["recovery.inbox.document"]
    }

    private func assertPopulatedEvidence() {
        XCTAssertTrue(document.waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["recovery.inbox.ready"].exists)
        XCTAssertFalse(app.staticTexts["recovery.inbox.empty"].exists)
        XCTAssertFalse(app.staticTexts["recovery.inbox.error"].exists)
        XCTAssertTrue(document.label.contains("Retries: 0 retained, showing 0"))
        XCTAssertTrue(document.label.contains("Conflicts: 1 retained, showing 1"))
        XCTAssertTrue(document.label.contains("ID: demo-conflict"))
        XCTAssertTrue(document.label.contains("Binding: demo-binding"))
        XCTAssertTrue(document.label.contains("Base revision: Unknown"))
        XCTAssertTrue(document.label.contains("Attempts (retained): Unknown"))
        XCTAssertTrue(document.label.contains("Unknown fields: base_revision, remote_id, at"))
        XCTAssertTrue(document.label.contains("not project-filtered"))
    }

    private func assertEmptyEvidence() {
        XCTAssertTrue(app.staticTexts["recovery.inbox.empty"].waitForExistence(timeout: 5))
        scrollIntoView(app.staticTexts["recovery.inbox.empty"], name: "empty")
        XCTAssertEqual(app.staticTexts["recovery.inbox.empty"].label,
                       "No retained retries or conflicts in this snapshot.")
        XCTAssertTrue(document.exists)
        // The ready identifier names the document scroll container, not the
        // model state. An admitted empty snapshot still has a real document.
        XCTAssertTrue(app.descendants(matching: .any)["recovery.inbox.ready"].exists)
        XCTAssertTrue(document.label.contains("Retries: 0 retained, showing 0"))
        XCTAssertTrue(document.label.contains("Conflicts: 0 retained, showing 0"))
        XCTAssertFalse(document.label.contains("demo-conflict"))
        XCTAssertFalse(app.staticTexts["recovery.inbox.error"].exists)
    }

    private func assertInvalidEvidence() {
        let error = app.staticTexts["recovery.inbox.error"]
        XCTAssertTrue(error.waitForExistence(timeout: 5))
        scrollIntoView(error, name: "error")
        XCTAssertEqual(error.label, "The Mac returned incompatible recovery evidence.")
        XCTAssertFalse(document.exists)
        XCTAssertFalse(app.descendants(matching: .any)["recovery.inbox.ready"].exists)
        XCTAssertFalse(app.staticTexts["recovery.inbox.empty"].exists)
        XCTAssertFalse(app.descendants(matching: .any)["recovery.inbox.loading"].exists)
    }

    private func assertReadOnlyControls() {
        XCTAssertEqual(app.staticTexts.matching(identifier: "recovery.inbox.demo").count, 1)
        let demo = app.staticTexts["recovery.inbox.demo"]
        XCTAssertTrue(demo.exists)
        scrollIntoView(demo, name: "demo")
        XCTAssertTrue(demo.label.contains("Synthetic demo evidence"))
        XCTAssertTrue(demo.label.contains("not a configured recovery action"))
        let disclosure = app.staticTexts["recovery.inbox.read-only"]
        XCTAssertTrue(disclosure.waitForExistence(timeout: 5))
        scrollIntoView(disclosure, name: "read-only")
        XCTAssertTrue(disclosure.isHittable)
        XCTAssertTrue(disclosure.label.contains("Read-only evidence for the selected Mac"))
        XCTAssertTrue(disclosure.label.contains("never retries sync or resolves conflicts"))
        let actualDynamicTypeSize = disclosure.value as? String
        print("mobile_recovery_inbox_accessibility expected_effective=\(expectedDynamicTypeSize) observed_effective=\(actualDynamicTypeSize ?? "unavailable")")
        XCTAssertEqual(actualDynamicTypeSize, expectedDynamicTypeSize,
                       "the requested text-size treatment must reach the actual SwiftUI environment")
        let refresh = app.buttons["recovery.inbox.refresh"]
        scrollIntoView(refresh, name: "refresh")
        XCTAssertEqual(refresh.label, "Retry load")
        XCTAssertTrue(refresh.isHittable)
        XCTAssertTrue(refresh.isEnabled)
        for forbidden in ["Retry delivery", "Retry operation", "Resolve", "Resolve conflict",
                          "Send", "Approve", "Allow", "Deny", "Recover", "Apply", "Authorize"] {
            XCTAssertFalse(app.buttons.matching(NSPredicate(format: "label == %@", forbidden)).firstMatch.exists)
        }
    }

    private var page: XCUIElement {
        let ready = app.descendants(matching: .any)["recovery.inbox.ready"]
        return ready.exists ? ready : app.descendants(matching: .any)["recovery.inbox.page"]
    }

    private func clippingViewport(_ scroll: XCUIElement) -> CGRect {
        let scrollFrame = scroll.frame
        let appFrame = app.frame
        let documentFrame = document.exists ? String(describing: document.frame) : "unavailable"
        let tabBarFrames = app.tabBars.allElementsBoundByIndex.map { String(describing: $0.frame) }
        print("mobile_recovery_inbox_geometry scroll=\(scrollFrame) document=\(documentFrame) app=\(appFrame) tabbars=\(tabBarFrames)")
        // This measures clipping, not the floating tab capsule's opaque shape.
        // Independent endpoint pixels must certify final-glyph clearance.
        return scrollFrame.intersection(appFrame)
    }

    private func scrollIntoView(_ element: XCUIElement, name: String) {
        XCTAssertTrue(element.waitForExistence(timeout: 5))
        for step in 0..<80 {
            let viewport = clippingViewport(page)
            let frame = element.frame
            if element.isHittable {
                capture("mobile-recovery-inbox-control-\(name)-\(expectedDynamicTypeSize)")
                return
            }
            XCTAssertGreaterThan(viewport.height, 44)
            let upward = frame.minY >= viewport.minY
            let origin = app.coordinate(withNormalizedOffset: .zero)
            let start = origin.withOffset(CGVector(dx: viewport.midX - app.frame.minX,
                dy: viewport.minY + viewport.height * (upward ? 0.8 : 0.2) - app.frame.minY))
            let end = origin.withOffset(CGVector(dx: viewport.midX - app.frame.minX,
                dy: viewport.minY + viewport.height * (upward ? 0.2 : 0.8) - app.frame.minY))
            start.press(forDuration: 0.05, thenDragTo: end, withVelocity: .slow, thenHoldForDuration: 0.2)
            let movement = abs(frame.minY - element.frame.minY)
            XCTAssertGreaterThan(movement, 0, "page scrolling must reach the requested control")
            XCTAssertLessThan(movement, viewport.height, "successive page captures must overlap")
            capture("mobile-recovery-inbox-control-\(name)-\(expectedDynamicTypeSize)-part-\(step)")
        }
        XCTFail("requested control was not reachable within the bounded page scroll")
    }

    private func captureDocumentBottom(prefix: String) {
        scrollIntoView(app.staticTexts["recovery.inbox.demo"], name: "page-start")
        let scroll = app.descendants(matching: .any)["recovery.inbox.ready"]
        XCTAssertTrue(scroll.exists)
        let appFrame = app.frame
        let scrollFrame = clippingViewport(scroll)
        let visibleTop = scrollFrame.minY
        let visibleBottom = scrollFrame.maxY
        let visibleHeight = visibleBottom - visibleTop
        XCTAssertGreaterThan(visibleHeight, 44, "large text must leave a readable, scrollable document viewport")
        guard visibleHeight > 0 else { return }
        let origin = app.coordinate(withNormalizedOffset: .zero)
        let start = origin.withOffset(CGVector(dx: scrollFrame.midX - appFrame.minX,
                                              dy: visibleTop + visibleHeight * 0.8 - appFrame.minY))
        let end = origin.withOffset(CGVector(dx: scrollFrame.midX - appFrame.minX,
                                            dy: visibleTop + visibleHeight * 0.2 - appFrame.minY))
        capture("\(prefix)-page-start")
        for step in 1...80 {
            _ = clippingViewport(scroll)
            if document.frame.maxY <= visibleBottom {
                capture("\(prefix)-document-bottom")
                return
            }
            let previousTop = document.frame.minY
            start.press(forDuration: 0.05, thenDragTo: end, withVelocity: .slow, thenHoldForDuration: 0.2)
            let movement = previousTop - document.frame.minY
            XCTAssertGreaterThan(movement, 0, "ordinary document scrolling must reach its last line")
            XCTAssertLessThan(movement, visibleHeight, "successive document captures must overlap")
            print("mobile_recovery_inbox_scroll step=\(step) bottom=\(document.frame.maxY) viewport_bottom=\(visibleBottom)")
            capture("\(prefix)-document-part-\(step)")
        }
        XCTAssertLessThanOrEqual(document.frame.maxY, visibleBottom,
                                 "document bottom must be reachable within the page's clipping viewport")
        capture("\(prefix)-document-bottom")
    }

    private func capture(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    private func reveal(_ element: XCUIElement) {
        for _ in 0..<12 where !element.exists || !element.isHittable { app.swipeUp() }
    }
}
