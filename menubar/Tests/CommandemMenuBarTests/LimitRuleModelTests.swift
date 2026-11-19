import XCTest
@testable import CommandemMenuBar

final class LimitRuleModelTests: XCTestCase {
    // MARK: fallback chain round trip

    func testKnownAndUnknownLinksRoundTripByteForByteInOrder() {
        let links = ["model:opus", "future:thing", "account:work", " agent:codex@work ",
                     "model:  sonnet ", "weird", "agent:", "account:a:b"]
        let rows = FallbackRow.rows(from: links)
        XCTAssertEqual(FallbackRow.links(from: rows), links)
    }

    func testKindsAreRecognisedAndUnknownIsOther() {
        let rows = FallbackRow.rows(from: ["model:opus", "account:work", "agent:codex@work", "future:x", "agent:"])
        XCTAssertEqual(rows.map(\.kind), [.model, .account, .agent, .other, .other])
        XCTAssertEqual(rows[0].value, "opus")
        XCTAssertEqual(rows[2].value, "codex@work")
        XCTAssertEqual(rows[3].value, "future:x")
        XCTAssertEqual(rows[4].value, "agent:")
    }

    func testEditingARowRewritesOnlyThatRow() {
        var rows = FallbackRow.rows(from: ["model:opus", " account:work "])
        rows[0].value = "sonnet"
        XCTAssertEqual(FallbackRow.links(from: rows), ["model:sonnet", " account:work "])
        rows[1].kind = .model
        rows[1].value = "haiku"
        XCTAssertEqual(rows[1].link, "model:haiku")
    }

    func testRevertingARowToItsParsedValueRestoresTheOriginalText() {
        var rows = FallbackRow.rows(from: ["model:  sonnet "])
        rows[0].value = "opus"
        rows[0].value = "sonnet"
        XCTAssertEqual(rows[0].link, "model:  sonnet ")
    }

    func testMoveSwapsNeighboursAndStopsAtTheEnds() {
        let rows = FallbackRow.rows(from: ["model:a", "model:b", "model:c"])
        XCTAssertEqual(FallbackRow.links(from: rows[1].moved(in: rows, by: -1)), ["model:b", "model:a", "model:c"])
        XCTAssertEqual(FallbackRow.links(from: rows[0].moved(in: rows, by: -1)), ["model:a", "model:b", "model:c"])
        XCTAssertEqual(FallbackRow.links(from: rows[2].moved(in: rows, by: 1)), ["model:a", "model:b", "model:c"])
    }

    func testAgentPartsSplitOptionalAccount() {
        XCTAssertEqual(FallbackRow.agentParts("codex@work").agent, "codex")
        XCTAssertEqual(FallbackRow.agentParts("codex@work").account, "work")
        XCTAssertEqual(FallbackRow.agentParts("codex").account, "")
        XCTAssertEqual(FallbackRow.agentValue(agent: "codex", account: "default"), "codex")
        XCTAssertEqual(FallbackRow.agentValue(agent: "codex", account: "work"), "codex@work")
    }

    // MARK: window overrides

    func testWindowRowsRoundTripUnknownKeysAndActions() {
        let map = ["five_hour": "wait", "seven_day": "stop", "5h": "queue", "monthly": "pause"]
        let known = ["five_hour", "seven_day", "daily", "unknown"]
        let rows = WindowRow.rows(from: map, known: known)
        XCTAssertEqual(rows.map(\.key), ["five_hour", "seven_day", "5h", "monthly"])
        XCTAssertEqual(WindowRow.map(from: rows), map)
    }

    func testWindowRowsWithNoKnownListStillKeepEverything() {
        let map = ["daily": "wait", "zzz": "stop"]
        let rows = WindowRow.rows(from: map, known: [])
        XCTAssertEqual(rows.map(\.key), ["daily", "zzz"])
        XCTAssertEqual(WindowRow.map(from: rows), map)
    }

    // MARK: maximum wait

    func testPresetValuesMapToThePreset() {
        for preset in ["30m", "1h", "2h", "6h", "12h", "24h"] {
            XCTAssertEqual(LimitRuleModel.waitSelection(preset, allowInherit: false, customRequested: false),
                           .preset(preset))
        }
    }

    func testOtherValidValuesShowAsCustom() {
        XCTAssertEqual(LimitRuleModel.waitSelection("90m", allowInherit: false, customRequested: false), .custom)
        XCTAssertEqual(LimitRuleModel.waitSelection("1h0m0s", allowInherit: false, customRequested: false), .custom)
        XCTAssertEqual(LimitRuleModel.waitSelection("nonsense", allowInherit: false, customRequested: false), .custom)
    }

    func testEmptyIsInheritOnlyWhereInheritIsAllowed() {
        XCTAssertEqual(LimitRuleModel.waitSelection("", allowInherit: true, customRequested: false), .inherit)
        XCTAssertEqual(LimitRuleModel.waitSelection("", allowInherit: false, customRequested: false), .custom)
    }

    func testChoosingCustomKeepsTheFieldOpenEvenForAPresetValue() {
        XCTAssertEqual(LimitRuleModel.waitSelection("6h", allowInherit: false, customRequested: true), .custom)
    }

    // MARK: save errors route to the field Go names

    func testGoErrorRoutesToTheNamedField() {
        XCTAssertEqual(LimitRuleModel.errorField(#"commandem: limits: limits.wait_max must be a non-negative Go duration, got "x""#), .waitMax)
        XCTAssertEqual(LimitRuleModel.errorField(#"limits.failover "x" is not valid"#), .failover)
        XCTAssertEqual(LimitRuleModel.errorField("limits.then must be queue|stop"), .then)
        XCTAssertEqual(LimitRuleModel.errorField(#"unknown limits window "x""#), .windows)
        XCTAssertEqual(LimitRuleModel.errorField("limits.windows.daily must be wait|failover|queue|stop"), .windows)
        XCTAssertEqual(LimitRuleModel.errorField("Save failed."), .general)
    }

    // MARK: preview sentence

    private func preview(_ action: String, wait: String = "6h", then: String = "stop",
                         links: [String] = [], windows: [String: String] = [:]) -> String {
        LimitRuleModel.preview(onExhausted: action, waitMax: wait, then: then,
                               links: FallbackRow.rows(from: links),
                               windows: WindowRow.rows(from: windows, known: ["five_hour", "seven_day"]))
    }

    func testPreviewWait() {
        XCTAssertEqual(preview("wait"), "When a provider runs out during a queued or autopilot run: wait up to 6 hours for the reset, then stop.")
        XCTAssertEqual(preview("wait", wait: "1h", then: "queue"),
                       "When a provider runs out during a queued or autopilot run: wait up to 1 hour for the reset, then return the work to the queue.")
        XCTAssertEqual(preview("wait", wait: "90m"),
                       "When a provider runs out during a queued or autopilot run: wait up to 90m for the reset, then stop.")
    }

    func testPreviewFailoverNamesEachLinkInOrder() {
        XCTAssertEqual(preview("failover", links: ["model:opus", "model:sonnet", "account:work"]),
                       "When a provider runs out during a queued or autopilot run: try opus, then sonnet, then the work account, then stop.")
        XCTAssertEqual(preview("failover"),
                       "When a provider runs out during a queued or autopilot run: try the fallback chain (none set yet), then stop.")
    }

    func testPreviewUsesSuppliedLabels() {
        var labels = LimitRuleModel.Labels()
        labels.link = { $0.value == "opus" ? "Opus" : $0.value }
        let text = LimitRuleModel.preview(onExhausted: "failover", waitMax: "6h", then: "stop",
                                          links: FallbackRow.rows(from: ["model:opus"]), windows: [],
                                          labels: labels)
        XCTAssertEqual(text, "When a provider runs out during a queued or autopilot run: try Opus, then stop.")
    }

    func testPreviewQueueStopAndInherit() {
        XCTAssertEqual(preview("queue"), "When a provider runs out during a queued or autopilot run: return the work to the queue.")
        XCTAssertEqual(preview("stop"), "When a provider runs out during a queued or autopilot run: stop.")
        XCTAssertEqual(preview(""), "When a provider runs out during a queued or autopilot run: follow the rule inherited from all projects.")
    }

    func testPreviewMentionsWindowOverrides() {
        XCTAssertEqual(preview("wait", windows: ["seven_day": "stop", "five_hour": "wait"]),
                       "When a provider runs out during a queued or autopilot run: wait up to 6 hours for the reset, then stop; "
                       + "for the 5-hour limit, wait for the reset; for the 7-day limit, stop.")
    }

    // limits.failover is read by autopilot, runner and launch only; chats
    // ignore it (dispatch_account.go:623 resolveLimitFallbacks), so no text may
    // imply a chat uses the rule.
    func testNoTextImpliesChatsUseTheRule() throws {
        XCTAssertTrue(LimitRuleModel.chatNote.contains("not chats"))
        XCTAssertTrue(LimitRuleModel.chatNote.contains("queued and autopilot"))
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        for file in ["CommandemManifestForm.swift", "LimitSettings.swift"] {
            let src = try String(contentsOf: dir.appendingPathComponent(file), encoding: .utf8)
            XCTAssertFalse(src.contains("chat/session"), file)
            XCTAssertFalse(src.contains("a chat or one dispatch"), file)
        }
    }

    func testPreviewHasNoEmDash() {
        let all = [preview("wait"), preview("failover", links: ["model:a"]), preview("queue"), preview("")]
        for text in all { XCTAssertFalse(text.contains("\u{2014}"), text) }
    }
}
