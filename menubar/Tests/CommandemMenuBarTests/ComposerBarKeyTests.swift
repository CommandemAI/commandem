import XCTest
@testable import CommandemMenuBar

/// The composer bar's isolation-boundary key (phase 18): an index-matched
/// instrument must assert its count against the thing it names, and a guard
/// never seen red is not known to work -- so this pins count == names AND
/// that every single component actually moves the key.
final class ComposerBarKeyTests: XCTestCase {
    private func key(project: String = "p", agent: String = "claude",
                     account: String = "default", model: String = "opus", effort: String = "high",
                     mode: String = "default", pick: SessionPick = .auto,
                     sessionLabel: String = "Auto", canSend: Bool = false,
                     switchOnFlag: Bool = false, flagFallback: String = "sonnet",
                     models: [String] = ["opus"], efforts: [String] = ["high"],
                     sessionsIdentity: String = "s1",
                     appearanceMode: String = "system", accentName: String = "system",
                     themeGeneration: Int = 0, controlDensityName: String = "regular",
                     loadoutIdentity: String = "loadout-a|Focused") -> [AnyHashable] {
        ChatPaneView.makeBottomBarKey(
            project: project, agent: agent, account: account, model: model, effort: effort,
            mode: mode, pick: pick, sessionLabel: sessionLabel, canSend: canSend,
            switchOnFlag: switchOnFlag, flagFallback: flagFallback,
            models: models, efforts: efforts, sessionsIdentity: sessionsIdentity,
            appearanceMode: appearanceMode,
            accentName: accentName, themeGeneration: themeGeneration,
            controlDensityName: controlDensityName, loadoutIdentity: loadoutIdentity)
    }

    func testKeyCountMatchesNames() {
        XCTAssertEqual(key().count, ChatPaneView.bottomBarKeyNames.count,
                       "an index-matched instrument lies exactly when you need it")
    }

    func testEveryComponentMovesTheKey() {
        let base = key()
        let variants: [(String, [AnyHashable])] = [
            ("project", key(project: "q")), ("agent", key(agent: "codex")),
            ("account", key(account: "work")),
            ("model", key(model: "x")), ("effort", key(effort: "low")),
            ("mode", key(mode: "plan")), ("pick", key(pick: .fresh)),
            ("sessionLabel", key(sessionLabel: "S")), ("canSend", key(canSend: true)),
            ("switchOnFlag", key(switchOnFlag: true)), ("flagFallback", key(flagFallback: "y")),
            ("models", key(models: ["a", "b"])), ("efforts", key(efforts: ["z"])),
            ("sessionsIdentity", key(sessionsIdentity: "s2")),
            ("appearanceMode", key(appearanceMode: "light")),
            ("accentName", key(accentName: "purple")),
            ("themeGeneration", key(themeGeneration: 1)),
            ("controlDensityName", key(controlDensityName: "compact")),
            ("loadoutIdentity", key(loadoutIdentity: "loadout-b|Review")),
        ]
        XCTAssertEqual(variants.count, base.count, "every component gets a variant")
        for (name, v) in variants {
            XCTAssertNotEqual(v, base, "\(name) must move the key or its display freezes stale")
        }
    }

    /// Regression guard for the 2026-10-29 fix (owner report: "the chat
    /// flashed blank temporarily"; render_storms.log showed repeated "HOST
    /// reassign composerBar[canSend]" / "[promptTokens,outputTokens]" lines
    /// every few seconds during a streaming turn). `makeBottomBarKey` used to
    /// take 22 by-value components including `promptTokens`/`outputTokens`/
    /// `tokensReported` -- by-value SNAPSHOTS of live @Observable properties
    /// on `chat` that this file's own doc comment already says "stay live
    /// inside the host without re-keying." Every `usage`/`result` stream
    /// event therefore flipped the key and forced a full `IsolatedHost`
    /// reassign (rebuilding the bar's eager AppKit menus/pickers) on every
    /// turn, even though nothing in `bottomBar`'s body reads any of the
    /// three post-redesign. This pins the key at its NEW, correct width so a
    /// future re-add of a live-observable value by mistake is caught the
    /// same way `testKeyCountMatchesNames` already catches a shape drift.
    func testKeyNoLongerCarriesLiveObservableTokenCounters() {
        XCTAssertEqual(key().count, 19,
                       "promptTokens/outputTokens/tokensReported must stay OUT of the key -- " +
                       "they are live @Observable reads, not by-value captures")
        XCTAssertFalse(ChatPaneView.bottomBarKeyNames.contains("promptTokens"))
        XCTAssertFalse(ChatPaneView.bottomBarKeyNames.contains("outputTokens"))
        XCTAssertFalse(ChatPaneView.bottomBarKeyNames.contains("tokensReported"))
    }
}
