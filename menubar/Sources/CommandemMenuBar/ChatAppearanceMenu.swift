import Foundation
import SwiftUI

private struct OpenChatAppearanceSettingsKey: EnvironmentKey {
    static let defaultValue: (() -> Void)? = nil
}

extension EnvironmentValues {
    /// Navigation is supplied by the pane; isolated native fixtures have none.
    /// This carries no model, source lookup or new preference subscription.
    var openChatAppearanceSettings: (() -> Void)? {
        get { self[OpenChatAppearanceSettingsKey.self] }
        set { self[OpenChatAppearanceSettingsKey.self] = newValue }
    }
}

/// U1 exposed existing global display preferences; U2 adds the four approved
/// global transcript values (font family, line spacing, transcript density,
/// code wrap; see TranscriptLookPrefs). Scoped overlays are the separate U3 unit.
enum ChatAppearanceMenu {
    enum Action: ContextMenuActionID {
        case background(String)
        case bubbleColor(String)
        case fontDesign(String)
        case textSize(String)
        case currentFontFamily
        case chooseFontFamily
        case useFontDesign
        case lineSpacing(String)
        case transcriptDensity(String)
        case wrapCode
        case controlDensity(String)
        case showThinking
        case condenseSteps
        case openSettings

        var menuIdentifier: String {
            switch self {
            case .background(let value): return "chat.appearance.background." + value
            case .bubbleColor(let value): return "chat.appearance.bubbleColor." + value
            case .fontDesign(let value): return "chat.appearance.fontDesign." + value
            case .textSize(let value): return "chat.appearance.textSize." + value
            case .currentFontFamily: return "chat.appearance.fontFamily.current"
            case .chooseFontFamily: return "chat.appearance.fontFamily.choose"
            case .useFontDesign: return "chat.appearance.fontFamily.useDesign"
            case .lineSpacing(let value): return "chat.appearance.lineSpacing." + value
            case .transcriptDensity(let value): return "chat.appearance.transcriptDensity." + value
            case .wrapCode: return "chat.appearance.wrapCode"
            case .controlDensity(let value): return "chat.appearance.controlDensity." + value
            case .showThinking: return "chat.appearance.showThinking"
            case .condenseSteps: return "chat.appearance.condenseSteps"
            case .openSettings: return "chat.appearance.settings"
            }
        }
    }

    struct Snapshot: Equatable {
        var background = "none"
        var bubbleColor = "Blue"
        var fontDesign = "System"
        var textSize = "100"
        var controlDensity = ControlDensityPrefs.defaultName
        /// Selected transcript family (nil = use the font design).
        var fontFamily: String? = nil
        var lineSpacing = TranscriptLookPrefs.LineSpacing.default.rawValue
        var transcriptDensity = TranscriptLookPrefs.Density.default.rawValue
        var wrapCode = false
        var showThinking = true
        var condenseSteps = true

        /// Called at menu-open time, with the same defaults domain as Settings.
        /// No observer is installed on the pane/window by this read.
        static func read(in defaults: UserDefaults = TestPrefsOverride.defaults) -> Snapshot {
            let look = TranscriptLookPrefs.Values.read(from: defaults)
            return Snapshot(
                background: ChatBackgroundCatalog.byID(
                    defaults.string(forKey: ChatBackgroundCatalog.key) ?? "none").id,
                bubbleColor: value(defaults.string(forKey: ChatAppearancePrefs.colorKey),
                                   in: ChatAppearancePrefs.bubbleColors, fallback: "Blue"),
                fontDesign: value(defaults.string(forKey: ChatAppearancePrefs.designKey),
                                  in: ChatAppearancePrefs.fontDesigns, fallback: "System"),
                textSize: String(ChatAppearancePrefs.percent(
                    defaults.string(forKey: ChatAppearancePrefs.sizeKey) ?? "100")),
                controlDensity: ControlDensityPrefs.effective(
                    defaults.string(forKey: ControlDensityPrefs.key) ?? ControlDensityPrefs.defaultName),
                fontFamily: look.family,
                lineSpacing: look.lineSpacing.rawValue,
                transcriptDensity: look.density.rawValue,
                wrapCode: look.wrapCode,
                showThinking: ChatAppearancePrefs.showThinking(in: defaults),
                condenseSteps: defaults.object(forKey: ChatAppearancePrefs.foldStepsKey) as? Bool ?? true)
        }

        private static func value(_ candidate: String?, in values: [String], fallback: String) -> String {
            candidate.flatMap { values.contains($0) ? $0 : nil } ?? fallback
        }
    }

    static func entries(snapshot: Snapshot, settingsDisabledReason: String? = nil,
                        dispatch: @escaping (Action) -> Void)
        -> [ContextMenuEntry<Action>] {
        func choice(_ title: String, _ action: Action, checked: Bool) -> ContextMenuEntry<Action> {
            .action(ContextMenuAction(id: action, title: title, checked: checked) { dispatch(action) })
        }
        // Bounded: one selected-family string and fixed entries. No installed-
        // family enumeration or font preview is built while the menu opens.
        func fontFamilyItems() -> [ContextMenuEntry<Action>] {
            var items: [ContextMenuEntry<Action>] = []
            if let family = snapshot.fontFamily {
                let available = TranscriptLookPrefs.FamilyResolver.isAvailable(family)
                items.append(.action(ContextMenuAction(
                    id: .currentFontFamily,
                    title: available ? family : "\(family) (unavailable; using \(snapshot.fontDesign))",
                    checked: available ? true : nil,
                    disabledReason: "Current font family. Use Choose Font\u{2026} to change it.") {}))
                items.append(.separator)
            }
            items.append(.action(ContextMenuAction(id: .chooseFontFamily, title: "Choose Font\u{2026}") {
                dispatch(.chooseFontFamily)
            }))
            items.append(choice("Use Font Design", .useFontDesign, checked: snapshot.fontFamily == nil))
            return items
        }
        let display: [ContextMenuEntry<Action>] = [
            .submenu(title: "Background", items: ChatBackgroundCatalog.all.map {
                choice($0.name, .background($0.id), checked: snapshot.background == $0.id)
            }),
            .submenu(title: "Bubble Color", items: ChatAppearancePrefs.bubbleColors.map {
                choice($0, .bubbleColor($0), checked: snapshot.bubbleColor == $0)
            }),
            .submenu(title: "Font Design", items: ChatAppearancePrefs.fontDesigns.map {
                choice($0, .fontDesign($0), checked: snapshot.fontDesign == $0)
            }),
            .submenu(title: "Text Size", items: ChatAppearancePrefs.fontSizes.map {
                choice($0 + "%", .textSize($0), checked: snapshot.textSize == $0)
            }),
            .submenu(title: "Font Family", items: fontFamilyItems()),
            .submenu(title: "Line Spacing", items: TranscriptLookPrefs.LineSpacing.allCases.map {
                choice($0.label, .lineSpacing($0.rawValue), checked: snapshot.lineSpacing == $0.rawValue)
            }),
            .submenu(title: "Transcript Density", items: TranscriptLookPrefs.Density.allCases.map {
                choice($0.label, .transcriptDensity($0.rawValue), checked: snapshot.transcriptDensity == $0.rawValue)
            }),
            .submenu(title: "Control Density (App-wide)", items: ControlDensityPrefs.all.map {
                choice(ControlDensityPrefs.label($0), .controlDensity($0), checked: snapshot.controlDensity == $0)
            }),
            .separator,
            choice("Show Thinking", .showThinking, checked: snapshot.showThinking),
            choice("Condense Steps", .condenseSteps, checked: snapshot.condenseSteps),
            choice("Wrap Code", .wrapCode, checked: snapshot.wrapCode)
        ]
        return [
            .submenu(title: "Appearance (All Chats)", items: display),
            .action(ContextMenuAction(id: .openSettings, title: "Appearance Settings…",
                                      disabledReason: settingsDisabledReason) {
                dispatch(.openSettings)
            })
        ]
    }

    /// One write route for contextual entries. Existing Settings bindings keep
    /// their canonical keys; no copied preference namespace or cache is added.
    /// Toggles read at selection time so an open menu cannot invert stale state.
    @discardableResult
    static func perform(_ action: Action, in defaults: UserDefaults = TestPrefsOverride.defaults,
                        openSettings: (() -> Void)? = nil,
                        chooseFont: (() -> Void)? = nil) -> Bool {
        switch action {
        case .background(let value):
            guard ChatBackgroundCatalog.all.contains(where: { $0.id == value }) else { return false }
            defaults.set(value, forKey: ChatBackgroundCatalog.key)
        case .bubbleColor(let value):
            guard ChatAppearancePrefs.bubbleColors.contains(value) else { return false }
            defaults.set(value, forKey: ChatAppearancePrefs.colorKey)
        case .fontDesign(let value):
            guard ChatAppearancePrefs.fontDesigns.contains(value) else { return false }
            defaults.set(value, forKey: ChatAppearancePrefs.designKey)
        case .textSize(let value):
            guard ChatAppearancePrefs.fontSizes.contains(value) else { return false }
            defaults.set(value, forKey: ChatAppearancePrefs.sizeKey)
        case .currentFontFamily:
            return false
        case .chooseFontFamily:
            // The panel is opened only by this explicit selection; cancelling it
            // writes nothing (the coordinator persists on a font change only).
            if let chooseFont { chooseFont() }
            else { MainActor.assumeIsolated { TranscriptFontPanelCoordinator.shared.present() } }
        case .useFontDesign:
            defaults.removeObject(forKey: TranscriptLookPrefs.familyKey)
        case .lineSpacing(let value):
            guard TranscriptLookPrefs.LineSpacing(rawValue: value) != nil else { return false }
            defaults.set(value, forKey: TranscriptLookPrefs.lineSpacingKey)
        case .transcriptDensity(let value):
            guard TranscriptLookPrefs.Density(rawValue: value) != nil else { return false }
            defaults.set(value, forKey: TranscriptLookPrefs.densityKey)
        case .wrapCode:
            let current = defaults.object(forKey: TranscriptLookPrefs.wrapCodeKey) as? Bool ?? false
            defaults.set(!current, forKey: TranscriptLookPrefs.wrapCodeKey)
        case .controlDensity(let value):
            guard ControlDensityPrefs.all.contains(value) else { return false }
            defaults.set(value, forKey: ControlDensityPrefs.key)
        case .showThinking:
            defaults.set(!ChatAppearancePrefs.showThinking(in: defaults),
                         forKey: ChatAppearancePrefs.showThinkingKey)
        case .condenseSteps:
            let current = defaults.object(forKey: ChatAppearancePrefs.foldStepsKey) as? Bool ?? true
            defaults.set(!current, forKey: ChatAppearancePrefs.foldStepsKey)
        case .openSettings:
            guard let openSettings else { return false }
            openSettings()
        }
        return true
    }
}
