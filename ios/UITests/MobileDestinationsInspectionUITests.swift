import XCTest
import UIKit

/// Existing demo data and ordinary Needs you -> Settings -> Diagnostics
/// navigation only (the diagnostics-screens-in-Settings move). No provider,
/// real saved destination, direct inspector route or mutation.
final class MobileDestinationsInspectionUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() {
        continueAfterFailure = false
        app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "needs_you"
    }

    func testPopulatedInspectorIsReachedThroughExactProjectAndRefreshes() {
        openInspector(project: "commandem")
        XCTAssertTrue(app.descendants(matching: .any)["destinations.demo"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["destinations.ready"].waitForExistence(timeout: 5))
        XCTAssertEqual(app.staticTexts["destinations.project"].label, "commandem")
        let binding = app.staticTexts["destinations.binding.0"]
        XCTAssertTrue(binding.waitForExistence(timeout: 5))
        XCTAssertEqual(binding.label, "Saved binding ID, demo-destination")
        let refresh = app.buttons["destinations.refresh"]
        XCTAssertTrue(refresh.isHittable)
        XCTAssertTrue(refresh.isEnabled)
        capture("mobile-destinations-populated")
        refresh.tap()
        XCTAssertTrue(app.staticTexts["destinations.ready"].waitForExistence(timeout: 5))
        XCTAssertEqual(binding.label, "Saved binding ID, demo-destination")
        verifyReadOnlyDisclosure()
        capture("mobile-destinations-read-only-disclosure")
    }

    func testOtherExactProjectShowsVerifiedEmptyRatherThanDemoBinding() {
        openInspector(project: "beacon")
        XCTAssertEqual(app.staticTexts["destinations.project"].label, "beacon")
        XCTAssertTrue(app.descendants(matching: .any)["destinations.demo"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["destinations.empty"].waitForExistence(timeout: 5))
        XCTAssertFalse(app.staticTexts["destinations.ready"].exists)
        XCTAssertFalse(app.staticTexts["destinations.binding.0"].exists)
        let refresh = app.buttons["destinations.refresh"]
        XCTAssertTrue(refresh.isHittable)
        refresh.tap()
        XCTAssertTrue(app.staticTexts["destinations.empty"].waitForExistence(timeout: 5))
        verifyReadOnlyDisclosure()
        capture("mobile-destinations-verified-empty")
    }

    func testInspectorRefreshAndDisclosureRemainReachableAtAccessibilityTextSize() {
        let requestedCategory = UIContentSizeCategory.accessibilityExtraExtraExtraLarge.rawValue
        print("mobile_destinations_accessibility requested_category=\(requestedCategory)")
        app.launchArguments += ["-UIPreferredContentSizeCategoryName", requestedCategory]
        openInspector(project: "commandem")
        let refresh = app.buttons["destinations.refresh"]
        reveal(refresh)
        XCTAssertTrue(refresh.isHittable)
        XCTAssertTrue(refresh.isEnabled)
        refresh.tap()
        XCTAssertTrue(app.staticTexts["destinations.ready"].exists)
        capture("mobile-destinations-accessibility-text")
        verifyReadOnlyDisclosure()
        capture("mobile-destinations-accessibility-disclosure")
        captureAccessibilityDisclosureBottom()
    }

    private func openInspector(project: String) {
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any)["status.list"].waitForExistence(timeout: 5))
        app.buttons["status.settings"].tap()
        XCTAssertTrue(app.navigationBars["Settings"].waitForExistence(timeout: 5))
        let destinationsEntry = app.buttons["diagnostics.destinations"]
        reveal(destinationsEntry)
        XCTAssertTrue(destinationsEntry.isHittable)
        destinationsEntry.tap()
        XCTAssertTrue(app.navigationBars["Saved destinations"].waitForExistence(timeout: 5))
        let row = app.buttons["diagnostics.destinations.project.\(project)"]
        reveal(row)
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(app.navigationBars["Destinations"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["destinations.inspector"].waitForExistence(timeout: 5))
    }

    private func verifyReadOnlyDisclosure() {
        let disclosure = app.staticTexts["destinations.read-only"]
        reveal(disclosure)
        XCTAssertTrue(disclosure.isHittable)
        XCTAssertTrue(disclosure.label.contains("does not establish current provider authorization"))
        XCTAssertTrue(disclosure.label.contains("cannot set up, remove or recover"))
        for forbidden in ["Set up", "Remove", "Recover", "Apply", "Retry delivery", "Authorize"] {
            XCTAssertFalse(app.buttons.matching(NSPredicate(format: "label == %@", forbidden)).firstMatch.exists)
        }
    }

    private func reveal(_ element: XCUIElement) {
        for _ in 0..<12 where !element.exists || !element.isHittable { app.swipeUp() }
    }

    private func captureAccessibilityDisclosureBottom() {
        let disclosure = app.staticTexts["destinations.read-only"]
        // Reached via the Settings sheet (Diagnostics), which covers the tab
        // bar entirely -- there's no floating control to avoid here, so the
        // visible region runs to the app frame's own bottom edge.
        let appFrame = app.frame
        let visibleTop = max(appFrame.minY, app.navigationBars["Destinations"].frame.maxY) + 16
        let visibleBottom = appFrame.maxY - 16
        let visibleHeight = visibleBottom - visibleTop
        XCTAssertGreaterThan(visibleHeight, 0)
        let origin = app.coordinate(withNormalizedOffset: .zero)
        let start = origin.withOffset(CGVector(dx: appFrame.midX - appFrame.minX,
                                              dy: visibleTop + visibleHeight * 0.75 - appFrame.minY))
        let end = origin.withOffset(CGVector(dx: appFrame.midX - appFrame.minX,
                                            dy: visibleTop + visibleHeight * 0.25 - appFrame.minY))
        for step in 1...12 {
            if disclosure.frame.maxY <= visibleBottom {
                capture("mobile-destinations-accessibility-disclosure-bottom")
                return
            }
            let previousTop = disclosure.frame.minY
            start.press(forDuration: 0.05, thenDragTo: end, withVelocity: .slow, thenHoldForDuration: 0.2)
            let frame = disclosure.frame
            let movement = previousTop - frame.minY
            XCTAssertGreaterThan(movement, 0, "ordinary scrolling must reach the footer bottom")
            XCTAssertLessThan(movement, visibleHeight, "successive footer captures must overlap")
            print("mobile_destinations_disclosure step=\(step) bottom=\(frame.maxY) viewport_bottom=\(visibleBottom)")
            capture("mobile-destinations-accessibility-disclosure-part-\(step)")
        }
        XCTAssertLessThanOrEqual(disclosure.frame.maxY, visibleBottom,
                                 "footer bottom must be above the floating navigation control")
        capture("mobile-destinations-accessibility-disclosure-bottom")
    }

    private func capture(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
