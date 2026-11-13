import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatAppearanceMenuTests: XCTestCase {
    private func withDefaults(_ body: (UserDefaults, String) throws -> Void) throws {
        let suite = "context-menu-appearance-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        try body(defaults, suite)
    }

    private func leaves(_ entries: [ContextMenuEntry<ChatAppearanceMenu.Action>])
        -> [ContextMenuAction<ChatAppearanceMenu.Action>] {
        entries.flatMap { entry in
            switch entry {
            case .action(let action): return [action]
            case .submenu(_, let children): return leaves(children)
            case .separator: return []
            }
        }
    }

    func testEveryExistingAppearanceChoiceWritesOnlyItsCanonicalKeyAndReopensChecked() throws {
        try withDefaults { defaults, suite in
            let choices: [(ChatAppearanceMenu.Action, String, String)] =
                ChatBackgroundCatalog.all.map { (.background($0.id), ChatBackgroundCatalog.key, $0.id) }
                + ChatAppearancePrefs.bubbleColors.map { (.bubbleColor($0), ChatAppearancePrefs.colorKey, $0) }
                + ChatAppearancePrefs.fontDesigns.map { (.fontDesign($0), ChatAppearancePrefs.designKey, $0) }
                + ChatAppearancePrefs.fontSizes.map { (.textSize($0), ChatAppearancePrefs.sizeKey, $0) }
                + ControlDensityPrefs.all.map { (.controlDensity($0), ControlDensityPrefs.key, $0) }
            for (action, key, value) in choices {
                defaults.removePersistentDomain(forName: suite)
                defaults.set("untouched", forKey: "synthetic.unrelated")
                XCTAssertTrue(ChatAppearanceMenu.perform(action, in: defaults, openSettings: {
                    XCTFail("display preference must not open Settings")
                }))
                let persistent = defaults.persistentDomain(forName: suite) ?? [:]
                XCTAssertEqual(Set(persistent.keys), [key, "synthetic.unrelated"])
                XCTAssertEqual(persistent[key] as? String, value)
                XCTAssertEqual(persistent["synthetic.unrelated"] as? String, "untouched")
                let rebuilt = leaves(ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in }))
                XCTAssertEqual(rebuilt.first { $0.id == action }?.checked, true, "\(action) must reopen checked")
            }
        }
    }

    func testCanonicalPreferenceWritesAreReflectedWithoutCopyingOrMutatingDuringConstruction() throws {
        try withDefaults { defaults, suite in
            defaults.set("Serif", forKey: ChatAppearancePrefs.designKey)
            defaults.set("130", forKey: ChatAppearancePrefs.sizeKey)
            defaults.set("None", forKey: ChatAppearancePrefs.colorKey)
            defaults.set(false, forKey: ChatAppearancePrefs.showThinkingKey)
            defaults.set(false, forKey: ChatAppearancePrefs.foldStepsKey)
            let before = defaults.persistentDomain(forName: suite)! as NSDictionary
            var effects = 0
            let entries = ChatAppearanceMenu.entries(snapshot: .read(in: defaults), dispatch: { _ in effects += 1 })
            let leaf = leaves(entries)
            XCTAssertEqual(leaf.first { $0.id == .fontDesign("Serif") }?.checked, true)
            XCTAssertEqual(leaf.first { $0.id == .textSize("130") }?.checked, true)
            XCTAssertEqual(leaf.first { $0.id == .bubbleColor("None") }?.checked, true)
            XCTAssertEqual(leaf.first { $0.id == .showThinking }?.checked, false)
            XCTAssertEqual(leaf.first { $0.id == .condenseSteps }?.checked, false)
            for _ in 0..<3 {
                _ = ContextMenuPresentation.nativeMenu(entries)
                _ = ContextMenuPresentation.deferredItems(entries)
            }
            XCTAssertEqual(effects, 0)
            XCTAssertEqual(defaults.persistentDomain(forName: suite)! as NSDictionary, before)
            XCTAssertEqual(ChatStylePreset.Values.read(from: defaults).design, "Serif",
                           "existing Settings/preset reader observes the same canonical key")
            XCTAssertEqual(ChatStylePreset.Values.read(from: defaults).size, "130")
            guard let first = entries.first, case .submenu(let title, let appearance) = first else {
                return XCTFail("appearance must be grouped with explicit scope")
            }
            XCTAssertEqual(title, "Appearance (All Chats)")
            XCTAssertTrue(appearance.contains {
                if case .submenu(let title, _) = $0 { return title == "Control Density (App-wide)" }
                return false
            })
        }
    }

    func testInvalidValuesRefuseWithoutWritingAndSettingsActionDoesNotWritePreferences() throws {
        try withDefaults { defaults, suite in
            let invalid: [ChatAppearanceMenu.Action] = [.background("unknown"), .bubbleColor("unknown"),
                .fontDesign("unknown"), .textSize("999"), .controlDensity("unknown")]
            var settings = 0
            for action in invalid {
                XCTAssertFalse(ChatAppearanceMenu.perform(action, in: defaults, openSettings: { settings += 1 }))
                XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, [:] as NSDictionary)
            }
            XCTAssertTrue(ChatAppearanceMenu.perform(.openSettings, in: defaults, openSettings: { settings += 1 }))
            XCTAssertEqual(settings, 1)
            XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, [:] as NSDictionary)
        }
    }

    func testToggleSelectionReadsLatestValueRatherThanOldOpenMenuCheckState() throws {
        try withDefaults { defaults, _ in
            let snapshot = ChatAppearanceMenu.Snapshot.read(in: defaults)
            XCTAssertTrue(snapshot.showThinking)
            XCTAssertTrue(snapshot.condenseSteps)
            let entries = ChatAppearanceMenu.entries(snapshot: snapshot) { action in
                ChatAppearanceMenu.perform(action, in: defaults, openSettings: {})
            }
            defaults.set(false, forKey: ChatAppearancePrefs.showThinkingKey)
            defaults.set(false, forKey: ChatAppearancePrefs.foldStepsKey)
            try XCTUnwrap(leaves(entries).first { $0.id == .showThinking }).perform()
            try XCTUnwrap(leaves(entries).first { $0.id == .condenseSteps }).perform()
            XCTAssertTrue(ChatAppearancePrefs.showThinking(in: defaults))
            XCTAssertEqual(defaults.bool(forKey: ChatAppearancePrefs.foldStepsKey), true)
        }
    }

    func testLegacySizesUseTheExistingResolverAndUnknownCatalogValuesFallBackWithoutWrites() throws {
        try withDefaults { defaults, suite in
            for value in ["Small", "Medium", "Large", "14", "130", "unknown"] {
                defaults.set(value, forKey: ChatAppearancePrefs.sizeKey)
                let before = defaults.persistentDomain(forName: suite)! as NSDictionary
                XCTAssertEqual(ChatAppearanceMenu.Snapshot.read(in: defaults).textSize,
                               String(ChatAppearancePrefs.percent(value)))
                XCTAssertEqual(defaults.persistentDomain(forName: suite)! as NSDictionary, before)
            }
            defaults.set("unknown", forKey: ChatBackgroundCatalog.key)
            defaults.set("unknown", forKey: ChatAppearancePrefs.designKey)
            defaults.set("unknown", forKey: ChatAppearancePrefs.colorKey)
            let fallback = ChatAppearanceMenu.Snapshot.read(in: defaults)
            XCTAssertEqual(fallback.background, "none")
            XCTAssertEqual(fallback.fontDesign, "System")
            XCTAssertEqual(fallback.bubbleColor, "Blue")
        }
    }
}
