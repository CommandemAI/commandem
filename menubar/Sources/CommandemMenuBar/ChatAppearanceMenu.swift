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

/// U1 exposes existing global display preferences. New font-family, spacing,
/// wrap, transcript-density and scoped overlays have separate schema units.
enum ChatAppearanceMenu {
    enum Action: ContextMenuActionID {
        case background(String)
        case bubbleColor(String)
        case fontDesign(String)
        case textSize(String)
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
        var showThinking = true
        var condenseSteps = true

        /// Called at menu-open time, with the same defaults domain as Settings.
        /// No observer is installed on the pane/window by this read.
        static func read(in defaults: UserDefaults = TestPrefsOverride.defaults) -> Snapshot {
            Snapshot(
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
            .submenu(title: "Control Density (App-wide)", items: ControlDensityPrefs.all.map {
                choice(ControlDensityPrefs.label($0), .controlDensity($0), checked: snapshot.controlDensity == $0)
            }),
            .separator,
            choice("Show Thinking", .showThinking, checked: snapshot.showThinking),
            choice("Condense Steps", .condenseSteps, checked: snapshot.condenseSteps)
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
                        openSettings: (() -> Void)? = nil) -> Bool {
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
