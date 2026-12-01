import XCTest

final class MobileActivityGroupingUITests: XCTestCase {
    func testSingleReadableThinkingIsVisibleWithoutExpansionAtPhoneWidth() {
        continueAfterFailure = false
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] = "single_readable_thinking"
        app.launchArguments += ["-commandem.mobile.showThinkingAndTools", "YES"]
        app.launch()
        defer { app.terminate() }

        let transcript = app.descendants(matching: .any)["chat.transcript"]
        let answer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "label == %@", "Codex said: Synthetic answer")).firstMatch
        let thinking = app.descendants(matching: .any)["chat.thinking"].firstMatch
        let admitted = transcript.waitForExistence(timeout: 5)
            && answer.exists && thinking.exists
            && app.frame.width > 300 && app.frame.width < 500
            && !app.staticTexts["Synthetic activity fixture unavailable."].exists
        guard admitted else {
            XCTFail("INSTRUMENT_INVALID: the synthetic single-thinking fixture must mount at phone width")
            return
        }
        XCTAssertFalse(app.descendants(matching: .any)["chat.thinkingrun"].exists)
        let body = app.staticTexts["Synthetic thought"].firstMatch
        let bodyExists = body.waitForExistence(timeout: 2)
        let visibleWithoutTap = bodyExists && body.isHittable
        print("MOBILE_SINGLE_THINKING fixture=admitted tapCount=0 bodyExists=\(bodyExists) bodyHittable=\(visibleWithoutTap)")
        capture("codex-single-readable-thinking-before-any-tap")
        XCTAssertTrue(visibleWithoutTap,
                      "A single readable reasoning summary must be visible without tapping a disclosure")
    }

    func testCanonicalCodexActivityExpandsAndCollapsesAtPhoneWidth() {
        continueAfterFailure = false
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] = "real_http_17_detail_kind_sequence"
        app.launchArguments += ["-commandem.mobile.showThinkingAndTools", "YES"]
        app.launch()
        defer { app.terminate() }

        XCTAssertGreaterThan(app.frame.width, 300)
        XCTAssertLessThan(app.frame.width, 500, "This acceptance arm requires a narrow portrait phone")
        XCTAssertTrue(app.descendants(matching: .any)["chat.transcript"].waitForExistence(timeout: 5))
        XCTAssertFalse(app.staticTexts["Synthetic activity fixture unavailable."].exists)
        let tools = app.descendants(matching: .any)["chat.toolrun"].firstMatch
        let reasoningControls = app.buttons.containing(.staticText, identifier: "chat.thinkingrun")
        XCTAssertEqual(reasoningControls.count, 1, "Exactly one reasoning disclosure control must own the identified text")
        let reasoning = reasoningControls.firstMatch
        XCTAssertTrue(tools.waitForExistence(timeout: 5))
        XCTAssertTrue(reasoning.waitForExistence(timeout: 5))
        XCTAssertEqual(tools.label, "7 steps, tap to expand")
        XCTAssertEqual(reasoning.label, "10 reasoning steps")
        let answer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "label == %@", "Codex said: Synthetic answer")).firstMatch
        XCTAssertTrue(answer.exists)
        XCTAssertFalse(app.staticTexts["Synthetic thought 4"].exists)
        capture("codex-activity-phone-collapsed")

        tools.tap()
        let firstTool = app.descendants(matching: .any)["chat.tool"].firstMatch
        XCTAssertTrue(firstTool.waitForExistence(timeout: 2))
        firstTool.tap()
        XCTAssertTrue(app.staticTexts["synthetic output d01"].waitForExistence(timeout: 2))
        tools.tap()
        XCTAssertFalse(app.staticTexts["synthetic output d01"].exists)

        reasoning.tap()
        XCTAssertTrue(app.staticTexts["Synthetic thought 4"].waitForExistence(timeout: 2))
        XCTAssertTrue(app.staticTexts["Synthetic thought 17"].exists)
        capture("codex-activity-phone-reasoning-expanded")
        reasoning.tap()
        XCTAssertFalse(app.staticTexts["Synthetic thought 4"].exists)
        XCTAssertTrue(answer.exists)
        capture("codex-activity-phone-recollapsed")
    }

    // Synthetic resident-detail corpus: membership is distinct from viewport visibility.
    func testCanonical29DetailCodexActivityExpandsAndCollapsesAtPhoneWidth() {
        continueAfterFailure = false
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] = "real_http_29_detail_kind_sequence"
        app.launchArguments += ["-commandem.mobile.showThinkingAndTools", "YES"]
        app.launch()
        defer { app.terminate() }

        let transcript = app.descendants(matching: .any)["chat.transcript"]
        let tools = app.descendants(matching: .any)["chat.toolrun"].firstMatch
        let reasoningControls = app.buttons.containing(.staticText, identifier: "chat.thinkingrun")
        XCTAssertEqual(reasoningControls.count, 1, "Exactly one reasoning disclosure control must own the identified text")
        let reasoning = reasoningControls.firstMatch
        let answer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "label == %@", "Codex said: Synthetic answer")).firstMatch
        let admitted = transcript.waitForExistence(timeout: 5)
            && app.frame.width > 300 && app.frame.width < 500
            && tools.exists && reasoning.exists && answer.exists
            && !app.staticTexts["Synthetic activity fixture unavailable."].exists
        guard admitted else {
            XCTFail("INSTRUMENT_INVALID: canonical 29-detail synthetic fixture must mount at phone width")
            return
        }
        XCTAssertEqual(tools.label, "12 steps, tap to expand")
        XCTAssertEqual(reasoning.label, "17 reasoning steps")
        XCTAssertFalse(app.staticTexts["Synthetic thought 2"].exists)
        XCTAssertFalse(app.staticTexts["Synthetic thought 29"].exists)
        XCTAssertFalse(app.staticTexts["synthetic output d01"].exists)
        print("MOBILE_ACTIVITY29 fixture=admitted tools=12 reasoning=17 phase=collapsed")
        capture("codex-activity29-phone-collapsed")

        tools.tap()
        let rawToolNodes = app.descendants(matching: .any).matching(identifier: "chat.tool")
        let toolControls = app.buttons.containing(.staticText, identifier: "chat.tool")
        let firstTool = toolControls.firstMatch
        XCTAssertTrue(firstTool.waitForExistence(timeout: 2))
        let rawAnyNodeCount = rawToolNodes.count
        let actualButtonCount = toolControls.count
        print("MOBILE_ACTIVITY29_TOOL_CONTROLS anyNodes=\(rawAnyNodeCount) buttons=\(actualButtonCount)")
        XCTAssertEqual(actualButtonCount, 12)
        firstTool.tap()
        XCTAssertTrue(app.staticTexts["synthetic output d01"].waitForExistence(timeout: 2))
        tools.tap()
        XCTAssertFalse(app.staticTexts["synthetic output d01"].exists)
        XCTAssertFalse(app.descendants(matching: .any)["chat.tool"].exists)

        reasoning.tap()
        XCTAssertTrue(app.staticTexts["Synthetic thought 2"].waitForExistence(timeout: 2))
        let expectedThoughts = [2, 3, 5, 7, 9, 11, 12, 14, 16, 18, 19, 21, 23, 25, 27, 28, 29]
        let thoughtTexts = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Synthetic thought "))
        XCTAssertEqual(thoughtTexts.count, 17)
        XCTAssertEqual(thoughtTexts.allElementsBoundByIndex.map(\.label),
                       expectedThoughts.map { "Synthetic thought \($0)" })
        capture("codex-activity29-phone-reasoning-expanded")
        reasoning.tap()
        XCTAssertFalse(app.staticTexts["Synthetic thought 2"].exists)
        XCTAssertFalse(app.staticTexts["Synthetic thought 29"].exists)
        XCTAssertEqual(thoughtTexts.count, 0)
        XCTAssertTrue(answer.exists)
        print("MOBILE_ACTIVITY29 phase=recollapsed members=0 answerExists=\(answer.exists)")
        capture("codex-activity29-phone-recollapsed")
    }

    func testEmptyReasoningDoesNotInventEncryptionAtPhoneWidth() {
        continueAfterFailure = false
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] = "all_encrypted_thinking"
        app.launchArguments += ["-commandem.mobile.showThinkingAndTools", "YES"]
        app.launch()
        defer { app.terminate() }

        let transcript = app.descendants(matching: .any)["chat.transcript"]
        let answer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "label == %@", "Codex said: Synthetic answer")).firstMatch
        let countHeader = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "2 reasoning steps")).firstMatch
        guard transcript.waitForExistence(timeout: 5), answer.exists, countHeader.exists,
              app.frame.width > 300, app.frame.width < 500,
              !app.staticTexts["Synthetic activity fixture unavailable."].exists else {
            return XCTFail("INSTRUMENT_INVALID: synthetic two-empty-reasoning fixture was not admitted")
        }
        let expandableControls = app.buttons.containing(NSPredicate(format: "label BEGINSWITH %@", "2 reasoning steps"))
        XCTAssertEqual(expandableControls.count, 0, "No readable reasoning means no misleading disclosure action")
        XCTAssertFalse(app.staticTexts["Synthetic thought"].exists)
        XCTAssertTrue(answer.exists)
        let hasNeutralCopy = countHeader.label == "2 reasoning steps (Reasoning text unavailable)"
        let claimsEncryption = countHeader.label.localizedCaseInsensitiveContains("encrypted")
        print("MOBILE_EMPTY_REASONING fixture=admitted steps=2 expandableButtons=\(expandableControls.count) answer=\(answer.exists) neutral=\(hasNeutralCopy) encryptionClaim=\(claimsEncryption)")
        capture("codex-empty-reasoning-unavailable-copy-before-any-tap")
        XCTAssertTrue(hasNeutralCopy && !claimsEncryption,
                      "Empty reasoning has no encryption flag: say Reasoning text unavailable without inventing encryption")
    }


    func testCountedEmptyReasoningAndEarlierNoticeKeepAnswerAndRetainedToolAtPhoneWidth() {
        continueAfterFailure = false
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] = "counted_empty_reasoning_with_retained_tool_and_omission"
        app.launchArguments += ["-commandem.mobile.showThinkingAndTools", "YES"]
        app.launch()
        defer { app.terminate() }

        let transcript = app.descendants(matching: .any)["chat.transcript"]
        let answer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "label == %@", "Codex said: Synthetic answer")).firstMatch
        guard transcript.waitForExistence(timeout: 5), answer.exists,
              app.frame.width > 300, app.frame.width < 500,
              !app.staticTexts["Synthetic activity fixture unavailable."].exists else {
            return XCTFail("INSTRUMENT_INVALID: counted reasoning fixture did not mount at phone width")
        }
        let notice = app.staticTexts["17 earlier steps not shown"]
        XCTAssertTrue(notice.exists)
        let countHeader = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "120 reasoning steps")).firstMatch
        XCTAssertTrue(countHeader.exists)
        XCTAssertEqual(countHeader.label, "120 reasoning steps (Reasoning text unavailable)")
        XCTAssertFalse(countHeader.label.localizedCaseInsensitiveContains("encrypted"))
        XCTAssertEqual(app.buttons.containing(NSPredicate(format: "label BEGINSWITH %@", "120 reasoning steps")).count, 0,
                       "One count summary must not expand into synthetic empty rows")
        XCTAssertEqual(app.staticTexts.matching(NSPredicate(format: "identifier BEGINSWITH %@", "chat.thinking.member.")).count, 0)
        capture("codex-counted120-earlier17-phone-collapsed")
        let retainedTools = app.buttons.containing(.staticText, identifier: "chat.tool")
        XCTAssertEqual(retainedTools.count, 1, "A count summary must not hide or multiply the retained tool")
        retainedTools.firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Synthetic output"].waitForExistence(timeout: 2))
        XCTAssertTrue(notice.exists)
        XCTAssertTrue(answer.exists)
        capture("codex-counted120-earlier17-retained-tool-output")
    }

    func testEarlierStepsNoticeStaysVisibleWhenActivityPreferenceIsOff() {
        continueAfterFailure = false
        let app = commandemUITestApplication()
        app.launchEnvironment["COMMANDEM_IOS_DEMO"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_TAB"] = "chats"
        app.launchEnvironment["COMMANDEM_IOS_CHAT_TRANSCRIPT"] = "1"
        app.launchEnvironment["COMMANDEM_IOS_ACTIVITY_CORPUS_CASE"] = "counted_empty_reasoning_with_retained_tool_and_omission"
        app.launchArguments += ["-commandem.mobile.showThinkingAndTools", "NO"]
        app.launch()
        defer { app.terminate() }

        let transcript = app.descendants(matching: .any)["chat.transcript"]
        let answer = app.descendants(matching: .any)
            .matching(NSPredicate(format: "label == %@", "Codex said: Synthetic answer")).firstMatch
        guard transcript.waitForExistence(timeout: 5), answer.exists,
              app.frame.width > 300, app.frame.width < 500,
              !app.staticTexts["Synthetic activity fixture unavailable."].exists else {
            return XCTFail("INSTRUMENT_INVALID: activity-hidden counted fixture did not mount")
        }
        XCTAssertTrue(app.staticTexts["17 earlier steps not shown"].exists,
                      "Hiding the activity projection must not hide its omission disclosure")
        XCTAssertEqual(app.buttons.containing(.staticText, identifier: "chat.tool").count, 0)
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "120 reasoning steps")).firstMatch.exists)
        XCTAssertTrue(answer.exists)
        capture("codex-earlier17-activity-hidden-answer-visible")
    }

    private func capture(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
