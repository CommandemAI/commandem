import XCTest

final class CommandemUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() {
        continueAfterFailure = false
        app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
    }

    func testDemoCriticalTabsAreReachable() {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "status"
        app.launch()

        XCTAssertTrue(app.descendants(matching: .any)["root.tabs"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["status.list"].waitForExistence(timeout: 5))

        // Plain .buttons, not .tabBars.buttons: SwiftUI's adaptive TabView
        // can render its tab items as a floating/side rail of bare Buttons
        // inside generic containers rather than a classic UITabBar-typed
        // element (observed on iPhone Duo's unusually-proportioned outer
        // display, 466x678pt) -- .tabBars then matches nothing even though
        // the labeled button genuinely exists and is tappable. Safe here
        // because the asserts above already pin this to the tabs screen.
        app.buttons["Chat"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["chat.project.list"].waitForExistence(timeout: 5))

        app.buttons["Fleet"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["fleet.list"].waitForExistence(timeout: 5))

        app.buttons["Inbox"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["review.list"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["review.sync.status"].exists)
        XCTAssertTrue(app.descendants(matching: .any)["approval.demo-approval"].exists)
        XCTAssertTrue(app.descendants(matching: .any)["review.plan:local:demo-plan"].exists)
    }

    func testRegularWidthUsesSidebarAndPreservesDestinationSwitching() throws {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "status"
        app.launch()

        let sidebar = app.descendants(matching: .any)["root.sidebar"]
        guard sidebar.waitForExistence(timeout: 2) else {
            throw XCTSkip("Rendered sidebar check requires a regular-width destination")
        }
        XCTAssertFalse(app.tabBars.firstMatch.exists)
        let chat = app.buttons["root.sidebar.chat"]
        XCTAssertTrue(chat.waitForExistence(timeout: 2))
        chat.tap()
        XCTAssertTrue(app.descendants(matching: .any)["chat.project.list"].waitForExistence(timeout: 5))
    }

    func testReviewDenyHasAnIndependentHitTargetAndReceipt() {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "approvals"
        app.launch()

        let approval = app.descendants(matching: .any)["approval.demo-approval"]
        XCTAssertTrue(approval.waitForExistence(timeout: 5))
        let deny = app.buttons.matching(NSPredicate(format: "label == %@", "Deny")).firstMatch
        let allow = app.buttons.matching(NSPredicate(format: "label == %@", "Allow")).firstMatch
        for _ in 0..<3 where !deny.exists || !allow.exists { app.swipeUp() }
        XCTAssertTrue(deny.waitForExistence(timeout: 2))
        XCTAssertTrue(allow.waitForExistence(timeout: 2))
        for _ in 0..<3 where !deny.isHittable || !allow.isHittable { app.swipeUp() }
        XCTAssertTrue(deny.isHittable)
        XCTAssertTrue(allow.isHittable)
        XCTAssertLessThan(deny.frame.maxX, allow.frame.minX)

        deny.tap()

        let receipt = app.staticTexts["review.decision.receipt"]
        XCTAssertTrue(receipt.waitForExistence(timeout: 2))
        XCTAssertTrue(receipt.label.contains("Denied from this phone"))
        XCTAssertFalse(app.descendants(matching: .any)["approval.demo-approval"].exists)
    }

    func testRichTranscriptSurvivesAccessibilityTextSize() {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chat"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchArguments += ["-UIPreferredContentSizeCategoryName",
                                "UICTContentSizeCategoryAccessibilityExtraExtraExtraLarge"]
        app.launch()

        XCTAssertTrue(app.descendants(matching: .any)["chat.transcript"].waitForExistence(timeout: 5))
        let thinking = app.descendants(matching: .any)["chat.thinking"]
        if !thinking.exists { app.swipeUp() }
        XCTAssertTrue(thinking.waitForExistence(timeout: 2))
        XCTAssertTrue(app.descendants(matching: .any)["chat.tool"].exists)
        XCTAssertTrue(app.staticTexts["Codex"].exists)
        XCTAssertTrue(app.buttons["Send message"].exists)
    }

    func testFirstRunAndOfflineRecoverySurfaces() {
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_FORCE_SETUP"] = "1"
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any)["setup.screen"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["setup.scan"].exists)
        XCTAssertTrue(app.buttons["setup.demo"].exists)

        app.terminate()
        app.launchEnvironment["COMMANDEM_IOS_FORCE_SETUP"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_REACHABILITY"] = "unreachable"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "status"
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any)["connection.banner"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["Retry"].exists)
        app.buttons["Retry"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["connection.banner"].waitForExistence(timeout: 2))
    }

    func testConnectedMacProfilesExposeSwitchingAndAddFlow() {
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "0"
        app.launchEnvironment["COMMANDEM_IOS_PROFILES"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_SHOW_SETTINGS"] = "1"
        app.launch()

        XCTAssertTrue(app.navigationBars["Settings"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["settings.mac.preview-studio"].exists)
        XCTAssertTrue(app.descendants(matching: .any)["settings.mac.preview-travel"].exists)
        XCTAssertTrue(app.buttons["settings.mac.add"].exists)
        XCTAssertTrue(app.staticTexts["Reachable"].exists || app.images["Reachable"].exists)
        XCTAssertTrue(app.staticTexts["Unreachable"].exists || app.images["Unreachable"].exists)
    }

    func testRoadmapMissionOpensLocalCommentWithoutAgentOrBoardSemantics() {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "roadmap"
        app.launch()

        let mission = app.staticTexts["Mobile usefulness hardening"].firstMatch
        XCTAssertTrue(mission.waitForExistence(timeout: 5))
        mission.tap()

        XCTAssertTrue(app.descendants(matching: .any)["comments.local.thread"].waitForExistence(timeout: 5))
        let explanation = app.staticTexts["comments.local.explanation"]
        XCTAssertTrue(explanation.label.contains("does not message an agent"))
        XCTAssertTrue(explanation.label.contains("Board"))

        let screenshot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        screenshot.name = "mobile-local-comment-thread"
        screenshot.lifetime = .keepAlways
        add(screenshot)

        let draft = app.textFields["comments.local.draft"]
        XCTAssertTrue(draft.waitForExistence(timeout: 2))
        draft.tap()
        draft.typeText("local phone note")
        let post = app.buttons["comments.local.post"]
        XCTAssertTrue(post.isEnabled)
        post.tap()
        XCTAssertEqual(draft.value as? String, "Comment")
    }
}
