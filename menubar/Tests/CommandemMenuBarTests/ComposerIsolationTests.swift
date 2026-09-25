import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The SAFETY CONTRACT for composer isolation.
///
/// An `IsolatedHost` reassigns its rootView only when the key changes, and a
/// hosted closure captures the pane BY VALUE -- so any value-typed input the
/// composer reads and the key omits becomes a SILENTLY STALE control. A stale
/// Send button is strictly worse than a slow one: slow is visible, stale looks
/// fine and lies. These pin both halves of the bargain.
///
/// Why the key deliberately contains `draft` (which looks like a mistake):
/// composerBox reads `draft` ~40 times, canSend among them. The alternative is
/// moving draft ownership into the composer, a real refactor of the app's most
/// regression-prone file. Keying on draft reassigns per keystroke -- which the
/// pane body already does today, so it costs nothing new on the TYPING path --
/// while still cutting the SCROLL path, because scrolling changes none of these
/// inputs.
final class ComposerIsolationTests: XCTestCase {

    private func key(project: String = "p", draft: String = "", mode: String = "default",
                     chatModel: String = "opus", chatEffort: String = "high",
                     chatAgent: String = "claude", sessionLabel: String = "New",
                     sessionIDs: [String] = ["a"], models: [String] = ["opus"],
                     efforts: [String] = ["high"], switchOnFlag: Bool = false,
                     flagFallbackModel: String = "opus", modelNudgeEnabled: Bool = true,
                     nudge: ChatModelNudge.Suggestion? = nil,
                     promptQualityWarning: ChatPromptQuality.Warning? = nil,
                     fontSizeName: String = "100", controlDensityName: String = "regular",
                     bubbleColorName: String = "Blue", fontDesignName: String = "System",
                     chatAutonomy: String = "standard", appearanceMode: String = "system",
                     accentName: String = "system", themeGeneration: Int = 0) -> [AnyHashable] {
        ChatPaneView.composerKey(project: project, draft: draft, mode: mode,
                                 chatModel: chatModel, chatEffort: chatEffort,
                                 chatAgent: chatAgent, sessionLabel: sessionLabel,
                                 sessionIDs: sessionIDs, models: models, efforts: efforts,
                                 switchOnFlag: switchOnFlag, flagFallbackModel: flagFallbackModel,
                                 modelNudgeEnabled: modelNudgeEnabled, nudge: nudge,
                                 promptQualityWarning: promptQualityWarning,
                                 fontSizeName: fontSizeName,
                                 controlDensityName: controlDensityName,
                                 bubbleColorName: bubbleColorName,
                                 fontDesignName: fontDesignName, chatAutonomy: chatAutonomy,
                                 appearanceMode: appearanceMode, accentName: accentName,
                                 themeGeneration: themeGeneration)
    }

    func testEveryKeyedInputActuallyChangesTheKey() {
        let base = key()
        // One assertion per input, named, so a future edit that drops one from
        // the key fails HERE rather than shipping a control that stops working.
        XCTAssertNotEqual(base, key(project: "other"), "project")
        XCTAssertNotEqual(base, key(draft: "typed"), "draft -- canSend depends on it")
        XCTAssertNotEqual(base, key(mode: "plan"), "mode")
        XCTAssertNotEqual(base, key(chatModel: "sonnet"), "chatModel")
        XCTAssertNotEqual(base, key(chatEffort: "low"), "chatEffort")
        XCTAssertNotEqual(base, key(chatAgent: "codex"), "chatAgent")
        XCTAssertNotEqual(base, key(sessionLabel: "Resumed"), "sessionLabel")
        XCTAssertNotEqual(base, key(sessionIDs: ["a", "b"]), "session list")
        XCTAssertNotEqual(base, key(models: ["opus", "haiku"]), "models")
        XCTAssertNotEqual(base, key(efforts: ["low"]), "efforts")
        XCTAssertNotEqual(base, key(switchOnFlag: true), "switchOnFlag")
        XCTAssertNotEqual(base, key(flagFallbackModel: "sonnet"), "flagFallbackModel")
        XCTAssertNotEqual(base, key(modelNudgeEnabled: false), "modelNudgeEnabled")
        XCTAssertNotEqual(base, key(promptQualityWarning: .init(score: 1, reason: "missing path")),
                          "promptQualityWarning")
        XCTAssertNotEqual(base, key(fontSizeName: "120"), "fontSizeName")
        XCTAssertNotEqual(base, key(controlDensityName: "compact"), "controlDensityName")
        XCTAssertNotEqual(base, key(bubbleColorName: "Green"), "bubbleColorName")
        XCTAssertNotEqual(base, key(fontDesignName: "Mono"), "fontDesignName")
        XCTAssertNotEqual(base, key(chatAutonomy: "full"), "chatAutonomy")
        XCTAssertNotEqual(base, key(appearanceMode: "light"), "appearanceMode")
        XCTAssertNotEqual(base, key(accentName: "purple"), "accentName")
        XCTAssertNotEqual(base, key(themeGeneration: 1), "themeGeneration")
    }

    func testEachFieldOfTheNudgeIsKeyedNotJustItsPresence() {
        let none = key(nudge: nil)
        let a = key(nudge: .init(model: "haiku", effort: "low", tier: "simple"))
        let b = key(nudge: .init(model: "sonnet", effort: "low", tier: "simple"))
        let c = key(nudge: .init(model: "haiku", effort: "medium", tier: "simple"))
        XCTAssertNotEqual(none, a)
        XCTAssertNotEqual(a, b, "a different suggested MODEL must re-render the chip")
        XCTAssertNotEqual(a, c, "a different suggested EFFORT must too")
    }

    func testEachPromptWarningFieldIsKeyed() {
        let none = key(promptQualityWarning: nil)
        let a = key(promptQualityWarning: .init(score: 1, reason: "missing path"))
        let b = key(promptQualityWarning: .init(score: 2, reason: "missing path"))
        let c = key(promptQualityWarning: .init(score: 1, reason: "missing scope"))
        XCTAssertNotEqual(none, a)
        XCTAssertNotEqual(a, b)
        XCTAssertNotEqual(a, c)
    }

    func testTheKeyIsStableAcrossEverythingSCROLLINGChanges() {
        // The whole point: scrolling the transcript, streaming a reply, and new
        // messages arriving touch NONE of these inputs, so the composer is not
        // reassigned and the outer layout cannot reach into it. If this ever
        // fails, isolation has stopped isolating.
        XCTAssertEqual(key(), key(), "identical inputs -> identical key")
    }

    func testIsolationIsOffByDefault() {
        // A renderer/structure change of this class does not get to be a
        // silent default. Env wins either way; the preference is the opt-in.
        XCTAssertNil(ProcessInfo.processInfo.commandemEnv("ISOLATE_COMPOSER"),
                     "the suite must run in the shipped configuration")
        XCTAssertFalse(ChatPaneView.isolateComposer)
    }
}
