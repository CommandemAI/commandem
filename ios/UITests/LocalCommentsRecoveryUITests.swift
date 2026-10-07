import XCTest

// These tests navigate the shipped SwiftUI view. The transport runs inside the
// app process; the UI runner observes only its synthetic accessibility ledger.
// The original baseline reproduced false empty after a failed first read.
// Retained cases verify C1 recovery and calibration; broader cases stay archived.
final class LocalCommentsRecoveryUITests: XCTestCase {
    private var app: XCUIApplication!
    private let draftText = "Draft preserved by read retry"
    private let receiptBody = "Fixture receipt body"

    override func setUp() {
        super.setUp()
        continueAfterFailure = false
    }

    override func tearDown() {
        app?.terminate()
        app = nil
        super.tearDown()
    }

    func testInitialReadFailureAndReadOnlyRetry() {
        openFixture("initial-failure", holdInitialRead: true)
        waitForLedger(["runtimeGET": "1", "runtimePOST": "0", "completed": "0",
                       "invalid": "0", "dynamicType": "large"])
        XCTAssertTrue(app.staticTexts["Loading comments…"].exists,
                      "The failed read must first pass through actual loading UI")
        capture("initial-held-loading-before-release")
        tap(element("comments.local.fixture.release.initial-read"))
        waitForRuntime(get: 1)
        // Instrument guard: completion alone does not prove the API/catch rendered 503.
        let readError = element("comments.local.read.error")
        XCTAssertTrue(readError.waitForExistence(timeout: 2),
                      "Missing the actual read-error selector invalidates this transport sample")
        let received503 = NSPredicate { _, _ in readError.label == "Server returned 503." }
        let responseWitness = XCTNSPredicateExpectation(predicate: received503, object: nil)
        XCTAssertEqual(XCTWaiter.wait(for: [responseWitness], timeout: 2), .completed,
                       "Only the original API 503 catch/render can qualify this transport sample")
        capture("initial-failed-get-before-recovery-assertion")

        // Authentic baseline failure: the original view shows false empty.
        XCTAssertFalse(app.staticTexts["No local comments yet."].exists)
        XCTAssertTrue(element("comments.local.read.error").waitForExistence(timeout: 2))
        let retry = reveal(element("comments.local.retry"))
        XCTAssertTrue(retry.isHittable)
        enterDraft(draftText)
        tap(retry)
        waitForRuntime(get: 2)
        XCTAssertTrue(app.staticTexts["No local comments yet."].waitForExistence(timeout: 2))
        XCTAssertEqual(composerValue(), draftText)
        XCTAssertFalse(element("comments.local.read.error").exists)
        assertRuntime(get: 2, post: 0)
        capture("initial-read-retry-verified-empty-draft-kept")
    }

    func testInitialReadErrorSelectorPositiveControl() {
        openFixture("initial-failure")
        waitForRuntime(get: 1)
        capture("initial-read-error-selector-positive-control")
        // Stage A tags the existing error Text without changing its catch or
        // copy. This must PASS before missing stale-error UI can convict C2.
        XCTAssertTrue(element("comments.local.read.error").waitForExistence(timeout: 2))
        assertRuntime(get: 1, post: 0)
    }

    func testVerifiedEmptyOppositeControl() {
        openFixture("verified-empty")
        waitForRuntime(get: 1)
        capture("successful-empty-opposite-control")
        XCTAssertTrue(app.staticTexts["No local comments yet."].waitForExistence(timeout: 2))
        XCTAssertFalse(element("comments.local.read.error").exists)
        XCTAssertFalse(element("comments.local.retry").exists)
        assertRuntime(get: 1, post: 0)
    }

    func testCalibrationRejectsAlwaysSuccessTransport() {
        openFixture("calibration-always-success", expectCalibrationPass: false)
        waitForLedger(["ready": "0", "calibration": "failed", "calGET": "1", "calPOST": "1",
                       "calDeniedPOST": "0", "calAcceptedPOST": "1", "calCompleted": "2",
                       "runtimeGET": "0", "runtimePOST": "0", "invalid": "0"])
        capture("always-success-calibration-rejected")
    }

    func testCalibrationRejectsGETOnlyRecorderWithoutNetworkFallback() {
        openFixture("calibration-get-only", expectCalibrationPass: false)
        waitForLedger(["ready": "0", "calibration": "failed", "calGET": "1", "calPOST": "0",
                       "calDeniedPOST": "0", "calAcceptedPOST": "0", "calCompleted": "2", "runtimeGET": "0", "runtimePOST": "0",
                       "invalid": "1"])
        capture("get-only-under-recording-calibration-rejected")
    }

    private func checkReadability(accessibility: Bool) {
        let size = accessibility ? "accessibility5" : "large"
        openFixture("readability", accessibility: accessibility)
        waitForRuntime(get: 1, dynamicType: size)
        XCTAssertTrue(reveal(app.staticTexts["Readable parent comment"]).isHittable)
        let created = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Created 2026-10-01 12:00 UTC")).firstMatch
        XCTAssertTrue(reveal(created).isHittable)
        let edited = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Edited 2026-10-02 13:30 UTC")).firstMatch
        XCTAssertTrue(reveal(edited).isHittable)
        let author = app.staticTexts["Fixture author · Local"].firstMatch
        XCTAssertTrue(reveal(author).isHittable)
        capture("readability-\(size)-author-created-edited")

        XCTAssertTrue(reveal(app.staticTexts["Reply with loaded parent"]).isHittable)
        XCTAssertTrue(reveal(app.staticTexts["Reply to Fixture author · Local"]).isHittable)
        capture("readability-\(size)-loaded-parent-context")
        XCTAssertTrue(reveal(app.staticTexts["[deleted]"]).isHittable)
        XCTAssertTrue(reveal(app.staticTexts["Reply to a deleted comment"]).isHittable)
        XCTAssertFalse(app.staticTexts["DELETED BODY MUST NOT APPEAR"].exists)
        capture("readability-\(size)-deleted-parent-without-body")
        XCTAssertTrue(reveal(app.staticTexts["Reply to unloaded parent"]).isHittable)
        let unloaded = app.staticTexts["Reply to a comment not loaded here"].firstMatch
        XCTAssertTrue(reveal(unloaded).isHittable)
        XCTAssertTrue(reveal(app.staticTexts["Reply to unknown parent"]).isHittable)
        XCTAssertFalse(app.staticTexts["unknown-fixture-parent"].exists)
        XCTAssertTrue(reveal(app.staticTexts["Showing the newest 6 of 8 comments."]).isHittable)
        assertRuntime(get: 1, post: 0, dynamicType: size)
        capture("readability-\(size)-unloaded-unknown-truncated")
    }

    private func openFixture(_ mode: String, accessibility: Bool = false,
                             expectCalibrationPass: Bool = true, holdInitialRead: Bool = false) {
        app = XCUIApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_FORCE_SETUP"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_PROFILES"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "roadmap"
        app.launchEnvironment["COMMANDEM_IOS_COMMENTS_FIXTURE"] = mode
        app.launchEnvironment["COMMANDEM_IOS_COMMENTS_HOLD_INITIAL_READ"] = holdInitialRead ? "1" : "0"
        app.launchArguments = ["-UIPreferredContentSizeCategoryName",
                               accessibility ? "UICTContentSizeCategoryAccessibilityExtraExtraExtraLarge"
                                             : "UICTContentSizeCategoryL"]
        app.launch()
        let mission = app.staticTexts["Mobile usefulness hardening"].firstMatch
        XCTAssertTrue(mission.waitForExistence(timeout: 8))
        tap(reveal(mission))
        XCTAssertTrue(element("comments.local.thread").waitForExistence(timeout: 5))
        XCTAssertTrue(element("comments.local.fixture.ledger").waitForExistence(timeout: 5),
                      "Missing app-process ledger invalidates this transport sample")
        waitForLedger(["case": mode])
        if expectCalibrationPass { assertCalibrationEventually() }
    }

    private func element(_ identifier: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: identifier).firstMatch
    }

    private func readLedger() -> [String: String] {
        let witness = element("comments.local.fixture.ledger")
        guard witness.exists, let value = witness.value as? String else { return [:] }
        var result: [String: String] = [:]
        for cell in value.split(separator: ";", omittingEmptySubsequences: false) {
            let parts = cell.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            guard parts.count == 2, result[String(parts[0])] == nil else { return [:] }
            result[String(parts[0])] = String(parts[1])
        }
        return result
    }

    private func waitForLedger(_ expected: [String: String], timeout: TimeInterval = 5,
                               file: StaticString = #filePath, line: UInt = #line) {
        let predicate = NSPredicate { [weak self] _, _ in
            guard let values = self?.readLedger() else { return false }
            return expected.allSatisfy { values[$0.key] == $0.value }
        }
        let expectation = XCTNSPredicateExpectation(predicate: predicate, object: nil)
        let result = XCTWaiter.wait(for: [expectation], timeout: timeout)
        if result != .completed {
            capture("ledger-witness-failure")
            // Ledger values are allowlisted synthetic values, never observed
            // credentials, request URLs, bodies or arbitrary server errors.
            XCTFail("Expected fixture ledger \(expected); observed \(readLedger())", file: file, line: line)
        }
    }

    private func assertCalibrationEventually() {
        waitForLedger(["ready": "1", "calibration": "pass", "calGET": "1", "calPOST": "1",
                       "calDeniedPOST": "1", "calAcceptedPOST": "0", "calCompleted": "2", "invalid": "0"])
    }

    private func waitForRuntime(get: Int, post: Int = 0, dynamicType: String? = nil) {
        var expected = ["runtimeGET": String(get), "runtimePOST": String(post),
                        "completed": String(get + post), "invalid": "0"]
        if let dynamicType { expected["dynamicType"] = dynamicType }
        waitForLedger(expected)
        assertCalibrationEventually()
    }

    private func assertRuntime(get: Int, post: Int, dynamicType: String? = nil) {
        waitForRuntime(get: get, post: post, dynamicType: dynamicType)
        let value = element("comments.local.fixture.ledger").value as? String ?? "missing"
        let attachment = XCTAttachment(string: value)
        attachment.name = "synthetic-app-process-transport-ledger"
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    private func composer() -> XCUIElement {
        let field = app.textFields["comments.local.draft"].firstMatch
        if field.exists { return field }
        let view = app.textViews["comments.local.draft"].firstMatch
        if view.exists { return view }
        return element("comments.local.draft")
    }

    private func composerValue() -> String? { composer().value as? String }

    private func enterDraft(_ text: String) {
        let field = reveal(composer())
        XCTAssertTrue(field.isHittable)
        field.tap()
        field.typeText(text)
        XCTAssertEqual(composerValue(), text)
    }

    private func waitForComposerEmpty() {
        let predicate = NSPredicate { [weak self] _, _ in
            guard let value = self?.composerValue() else { return false }
            return value.isEmpty || value == "Comment"
        }
        let expectation = XCTNSPredicateExpectation(predicate: predicate, object: nil)
        XCTAssertEqual(XCTWaiter.wait(for: [expectation], timeout: 3), .completed)
    }

    @discardableResult
    private func reveal(_ target: XCUIElement) -> XCUIElement {
        if target.exists && target.isHittable { return target }
        let beforeGET = Int(readLedger()["runtimeGET"] ?? "")
        for _ in 0..<8 {
            app.swipeUp()
            if !navigationReadUnchanged(beforeGET) { return target }
            if target.exists && target.isHittable { return target }
        }
        for _ in 0..<8 {
            app.swipeDown()
            if !navigationReadUnchanged(beforeGET) { return target }
            if target.exists && target.isHittable { return target }
        }
        return target
    }

    private func navigationReadUnchanged(_ beforeGET: Int?) -> Bool {
        guard let beforeGET else { return true } // Before entering the fixture.
        guard Int(readLedger()["runtimeGET"] ?? "") == beforeGET else {
            capture("invalid-navigation-caused-extra-read")
            XCTFail("Visibility navigation changed the request count; sample is invalid")
            return false
        }
        return true
    }

    private func tap(_ target: XCUIElement) {
        XCTAssertTrue(target.exists)
        XCTAssertTrue(target.isHittable)
        target.tap()
    }

    private func pullToRefresh(expectedGET: Int) {
        for _ in 0..<3 {
            if Int(readLedger()["runtimeGET"] ?? "") == expectedGET { return }
            // Put the thread at its leading edge; the resulting request count
            // must discriminate a genuine refresh from an ineffective gesture.
            let thread = element("comments.local.thread")
            let start = thread.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.18))
            let end = thread.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.85))
            start.press(forDuration: 0.1, thenDragTo: end)
            let seen = NSPredicate { [weak self] _, _ in
                Int(self?.readLedger()["runtimeGET"] ?? "") == expectedGET
            }
            if XCTWaiter.wait(for: [XCTNSPredicateExpectation(predicate: seen, object: nil)], timeout: 2) == .completed {
                return
            }
        }
        capture("invalid-pull-refresh-no-get-witness")
        XCTFail("Pull-to-refresh did not produce the expected app-process GET; sample is invalid")
    }

    private func capture(_ name: String) {
        let screenshot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        screenshot.name = name
        screenshot.lifetime = .keepAlways
        add(screenshot)
        let ledger = XCTAttachment(string: element("comments.local.fixture.ledger").value as? String ?? "missing")
        ledger.name = name + "-transport-and-delivered-size"
        ledger.lifetime = .keepAlways
        add(ledger)
    }
}
