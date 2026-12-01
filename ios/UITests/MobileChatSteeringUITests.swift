import XCTest

final class MobileChatSteeringUITests: XCTestCase {
    func testCodexCorrectionComposerAndIndependentStop() { checkCorrection(provider: "codex") }
    func testClaudeCorrectionComposerAndIndependentStop() { checkCorrection(provider: "claude") }

    private func checkCorrection(provider: String) {
        continueAfterFailure = false
        let app = launch(provider)
        let field = app.descendants(matching: .any)["chat.composer"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertTrue(field.isEnabled)
        XCTAssertTrue(app.buttons["chat.stop"].exists)
        field.tap()
        field.typeText("Use the failing test first")
        let send = app.buttons["chat.send"]
        XCTAssertTrue(send.isEnabled)
        send.tap()
        // SwiftUI propagates MessageBubble's identifier to its text children.
        // Use the actual typed hierarchy, retaining an exact status oracle.
        let status = app.staticTexts.matching(NSPredicate(
            format: "identifier == %@ AND label == %@", "chat.message.user",
            "Not delivered. You can send it again.")).firstMatch
        XCTAssertTrue(status.waitForExistence(timeout: 3))
        // A StaticText inside a bubble that SwiftUI exposes as one combined
        // accessibility container reports isHittable == false on iOS 18.2 even
        // while it is plainly on screen (seen in the failure recording), so
        // visibility is decided from the frame: non-empty and inside the window.
        let window = app.windows.firstMatch.frame
        func statusVisible() -> Bool {
            status.exists && !status.frame.isEmpty && window.contains(status.frame)
        }
        for _ in 0..<4 where !statusVisible() { app.scrollViews["chat.transcript"].swipeUp() }
        XCTAssertTrue(statusVisible()) // demo has no channel; no uptake claim
        // User bubbles are labelled "You said: <text>" for VoiceOver now, so the
        // sent text is matched as a suffix of that label, not as the whole label.
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(
            format: "identifier == %@ AND label == %@", "chat.message.user",
            "You said: Use the failing test first")).firstMatch.exists)
        XCTAssertTrue(app.buttons["chat.stop"].exists)
        let busyShot = XCTAttachment(screenshot: app.screenshot())
        busyShot.name = "\(provider)-correction-preserved-while-busy"
        busyShot.lifetime = .keepAlways
        add(busyShot)
        app.buttons["chat.stop"].tap()
        XCTAssertFalse(app.buttons["chat.stop"].exists)
        XCTAssertTrue(app.buttons["Send message"].exists)
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.name = "\(provider)-correction-preserved-after-stop"
        shot.lifetime = .keepAlways
        add(shot)
    }

    func testLegacyServerLeavesComposerDisabledButStopUsable() {
        let app = launch("legacy")
        let field = app.descendants(matching: .any)["chat.composer"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertFalse(field.isEnabled)
        XCTAssertTrue(app.buttons["chat.stop"].isEnabled)
        app.buttons["chat.stop"].tap()
        XCTAssertTrue(field.isEnabled)
    }

    private func launch(_ provider: String) -> XCUIApplication {
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_STEERING_UI"] = provider
        app.launch()
        return app
    }
}
