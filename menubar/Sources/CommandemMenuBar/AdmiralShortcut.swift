import AppKit
import Carbon.HIToolbox
import SwiftUI

enum AdmiralShortcutChord: String, CaseIterable, Identifiable {
    case optionSpace, commandEscape, optionA

    static let defaultChord: Self? = .optionSpace
    var id: String { rawValue }

    var key: String {
        switch self {
        case .optionSpace: return "space"
        case .commandEscape: return "escape"
        case .optionA: return "a"
        }
    }

    var keyCode: UInt32 {
        switch self {
        case .optionSpace: return UInt32(kVK_Space)
        case .commandEscape: return UInt32(kVK_Escape)
        case .optionA: return UInt32(kVK_ANSI_A)
        }
    }

    var modifier: UInt32 { UInt32(self == .commandEscape ? cmdKey : optionKey) }
    var appModifier: NSEvent.ModifierFlags { self == .commandEscape ? .command : .option }
    var label: String {
        switch self {
        case .optionSpace: return "⌥Space"
        case .commandEscape: return "⌘Esc"
        case .optionA: return "⌥A"
        }
    }

    var appKey: String {
        switch self {
        case .optionSpace: return " "
        case .commandEscape: return "\u{1b}"
        case .optionA: return "a"
        }
    }

    func conflicts(with binding: KeyBinding) -> Bool {
        binding.key.lowercased() == key && !binding.ctrl && !binding.shift &&
            binding.cmd == (self == .commandEscape) && binding.opt == (self != .commandEscape)
    }

    @MainActor
    func conflicts(in menu: NSMenu?) -> Bool {
        let modifiers: NSEvent.ModifierFlags = [.command, .option, .control, .shift]
        return menu?.items.contains { item in
            (item.keyEquivalent.lowercased() == appKey &&
                item.keyEquivalentModifierMask.intersection(modifiers) == appModifier)
                || conflicts(in: item.submenu)
        } ?? false
    }
}

@MainActor
final class AdmiralShortcutSettings: ObservableObject {
    static let shared = AdmiralShortcutSettings()
    static let preferenceKey = "commandem.admiral.globalShortcut.v1"

    @Published private(set) var selection: AdmiralShortcutChord?
    @Published private(set) var problem: String?
    private let defaults: UserDefaults

    init(defaults: UserDefaults = TestPrefsOverride.defaults) {
        self.defaults = defaults
        let raw = defaults.string(forKey: Self.preferenceKey)
        if let raw { selection = AdmiralShortcutChord(rawValue: raw) }
        else { selection = AdmiralShortcutChord.defaultChord }
    }

    func select(_ chord: AdmiralShortcutChord?) {
        selection = chord
        defaults.set(chord?.rawValue ?? "", forKey: Self.preferenceKey)
        refreshRegistration()
    }

    func refreshRegistration() {
        problem = GlobalHotKey.shared.registerAdmiral(selection)
    }
}

@MainActor
enum AdmiralShortcutRoute {
    static let focusCommand = "admiralTabFocus"

    static func open(setCommand: (String) -> Void, raiseWindow: () -> Void) {
        setCommand(focusCommand)
        raiseWindow()
    }
}

private struct AdmiralShortcutFocusKey: EnvironmentKey {
    static let defaultValue = 0
}

extension EnvironmentValues {
    var admiralShortcutFocus: Int {
        get { self[AdmiralShortcutFocusKey.self] }
        set { self[AdmiralShortcutFocusKey.self] = newValue }
    }
}

struct AdmiralShortcutSettingsRow: View {
    @ObservedObject var settings: AdmiralShortcutSettings

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Picker("Admiral global shortcut", selection: Binding(
                get: { settings.selection }, set: { settings.select($0) })) {
                Text("Off").tag(nil as AdmiralShortcutChord?)
                ForEach(AdmiralShortcutChord.allCases) { chord in
                    Text(chord.label).tag(Optional(chord))
                }
            }
            if let problem = settings.problem {
                Text(problem).font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}

/// Tooltip text for the Admiral controls. The global shortcut is an input, never
/// a literal, so a remap shows up the next time the view re-renders.
enum AdmiralHotkeyHelp {
    static let inWindowToggle = "Cmd-Shift-."

    static func toolbar(global: AdmiralShortcutChord?) -> String {
        var text = "\(AdmiralBranding.name): the master orchestrator. \(inWindowToggle)"
        if let global { text += " (\(global.label) from anywhere)" }
        return text
    }

    /// The close button names only the in-window toggle; the global chord opens.
    static let close = "Hide Admiral (\(inWindowToggle))"

    static let reload = "Reload Tab: restart the Admiral chat view"
}

/// Reload Tab: bumps the chat tab's reload nonce, which remounts the chat pane.
/// A counter bump only; no preference write, no I/O on the render path.
enum AdmiralReload {
    @MainActor static func request(_ state: ProjectViewState) { state.chatReloadNonce &+= 1 }
}

struct AdmiralMenuItemLabel: View {
    let unread: Int
    let shortcut: AdmiralShortcutChord?

    static func title(unread: Int, shortcut: AdmiralShortcutChord?) -> String {
        let badge = unread > 0 ? " (\(unread))" : ""
        let hint = shortcut.map { "  \($0.label)" } ?? ""
        return "Admiral" + badge + hint
    }

    var body: some View {
        Label(Self.title(unread: unread, shortcut: shortcut), systemImage: "exclamationmark.circle")
    }
}

struct AdmiralTrayMenuItem: View {
    @ObservedObject var steps: AdmiralStepsStore = .shared
    @ObservedObject var settings: AdmiralShortcutSettings = .shared

    var body: some View {
        Button {
            NotificationCenter.default.post(name: .commandemOpenAdmiral, object: nil)
        } label: {
            AdmiralMenuItemLabel(unread: steps.unreadAlertCount, shortcut: settings.selection)
        }
    }
}
