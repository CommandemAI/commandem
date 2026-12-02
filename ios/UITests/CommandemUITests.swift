import XCTest

final class CommandemUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() {
        continueAfterFailure = false
        app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
    }

    func testDemoCriticalTabsAreReachable() {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "needs_you"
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
        app.buttons["Chats"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["chat.project.list"].waitForExistence(timeout: 5))

        app.buttons["Fleet"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["fleet.list"].waitForExistence(timeout: 5))

        app.buttons["Bridge"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["bridge.list"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["bridge.tile.waiting"].exists)

        // The inbox is not a root any more: Needs you carries the approvals
        // and plans, and a project page carries its own Review page.
        app.buttons["Needs you"].tap()
        XCTAssertTrue(app.descendants(matching: .any)["status.list"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.descendants(matching: .any)["needsyou.approval:demo-approval"].exists)
    }

    func testRegularWidthUsesSidebarAndPreservesDestinationSwitching() throws {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "needs_you"
        app.launch()

        let sidebar = app.descendants(matching: .any)["root.sidebar"]
        guard sidebar.waitForExistence(timeout: 2) else {
            throw XCTSkip("Rendered sidebar check requires a regular-width destination")
        }
        XCTAssertFalse(app.tabBars.firstMatch.exists)
        let chat = app.buttons["root.sidebar.chats"]
        XCTAssertTrue(chat.waitForExistence(timeout: 2))
        chat.tap()
        XCTAssertTrue(app.descendants(matching: .any)["chat.project.list"].waitForExistence(timeout: 5))
    }

    func testReviewDenyHasAnIndependentHitTargetAndReceipt() {
        // Saved "approvals" ids still resolve, but the inbox is Needs you now.
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "needs_you"
        app.launch()

        let approval = app.descendants(matching: .any)["needsyou.approval:demo-approval"]
        XCTAssertTrue(approval.waitForExistence(timeout: 5))
        let deny = app.buttons["needsyou.approval:demo-approval.deny"]
        let allow = app.buttons["needsyou.approval:demo-approval.approve"]
        for _ in 0..<3 where !deny.exists || !allow.exists { app.swipeUp() }
        XCTAssertTrue(deny.waitForExistence(timeout: 2))
        XCTAssertTrue(allow.waitForExistence(timeout: 2))
        for _ in 0..<3 where !deny.isHittable || !allow.isHittable { app.swipeUp() }
        XCTAssertTrue(deny.isHittable)
        XCTAssertTrue(allow.isHittable)
        XCTAssertLessThan(deny.frame.maxX, allow.frame.minX)

        deny.tap()

        let receipt = app.descendants(matching: .any)["status.action.message"]
        XCTAssertTrue(receipt.waitForExistence(timeout: 2))
        XCTAssertTrue(receipt.label.contains("Denied from this phone"))
        XCTAssertFalse(app.descendants(matching: .any)["needsyou.approval:demo-approval"].exists)
    }

    func testRichTranscriptSurvivesAccessibilityTextSize() {
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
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
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "needs_you"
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
        // The roadmap lives on a project page now: Fleet -> project -> Plan.
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "fleet"
        app.launch()

        let project = app.descendants(matching: .any)["fleet.project.commandem"]
        XCTAssertTrue(project.waitForExistence(timeout: 5))
        project.tap()
        let plan = app.descendants(matching: .any)["project.section.plan"]
        XCTAssertTrue(plan.waitForExistence(timeout: 5))
        plan.tap()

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
