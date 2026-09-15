import SwiftUI

// Customizable keyboard shortcuts for the desktop window.
//
// The package targets macOS 13, where `.onKeyPress` (14+) isn't
// available, so shortcuts are modifier-based via `.keyboardShortcut`.
// Those stay active even while a text field is focused, hence the
// ⌘-based defaults (safe to press while typing). Each binding (key +
// modifiers) persists in UserDefaults so it survives relaunch and is
// editable in the Keyboard Shortcuts settings sheet. Plain arrow keys
// already navigate a focused List natively, so nav needs no binding.

enum KBAction: String, CaseIterable, Identifiable {
    case openSelected, ackSelected, snoozeSelected
    case commandPalette, prevProject, nextProject
    // notificationCenter opens the unified notification center super-pane
    // (phase 138) -- one ranked stream of everything that needs you.
    case notificationCenter
    // projectSwitcher is the RECENCY sibling of prev/nextProject: prev/next walk
    // the sidebar as PAINTED (positional), the switcher jumps between the 2-3
    // projects you are actually alternating between (MRU), Cmd-Tab style. Its
    // binding is a HELD chord (default ⌃⇥): the first press jumps to the
    // previous project, holding ⌃ and repeating ⇥ advances down the MRU list,
    // releasing ⌃ commits. See ProjectSwitcher.swift.
    case projectSwitcher
    var id: String { rawValue }

    var title: String {
        switch self {
        case .openSelected:   return "Open selected project"
        case .ackSelected:    return "Dismiss selected from attention"
        case .snoozeSelected: return "Snooze selected (24h)"
        case .commandPalette: return "Open command palette"
        case .prevProject:    return "Select previous project"
        case .nextProject:    return "Select next project"
        case .projectSwitcher: return "Recent-project switcher (hold to cycle)"
        case .notificationCenter: return "Open notification center"
        }
    }

    var defaultBinding: KeyBinding {
        switch self {
        case .openSelected:   return KeyBinding(key: "o", cmd: true)
        case .ackSelected:    return KeyBinding(key: "d", cmd: true)
        case .snoozeSelected: return KeyBinding(key: "e", cmd: true)
        case .commandPalette: return KeyBinding(key: "p", cmd: true)
        case .prevProject:    return KeyBinding(key: "[", cmd: true)
        case .nextProject:    return KeyBinding(key: "]", cmd: true)
        // ⌃⇥ (Ctrl-Tab): VS Code's "Open Previous Editor in MRU" chord, free in
        // this app (Cmd-Tab is the OS app switcher; Ctrl-Tab isn't used here).
        // Ctrl is the held modifier whose release commits the selection.
        case .projectSwitcher: return KeyBinding(key: "tab", ctrl: true)
        // ⌘⇧B (bell): free -- ⌘B is the sidebar toggle, ⌘⇧B is unused.
        case .notificationCenter: return KeyBinding(key: "b", cmd: true, shift: true)
        }
    }
}

// KeyBinding is a key plus modifier flags. `key` is a single letter or a
// named key ("return"/"space"); everything else is treated as the first
// character.
struct KeyBinding: Equatable {
    var key: String
    var cmd = false
    var opt = false
    var ctrl = false
    var shift = false

    var keyEquivalent: KeyEquivalent {
        switch key {
        case "return": return .return
        case "space": return .space
        case "tab": return .tab
        default:
            return KeyEquivalent(key.lowercased().first ?? "?")
        }
    }

    var modifiers: EventModifiers {
        var m: EventModifiers = []
        if cmd { m.insert(.command) }
        if opt { m.insert(.option) }
        if ctrl { m.insert(.control) }
        if shift { m.insert(.shift) }
        return m
    }

    // "cmd+opt+d" — the on-disk form.
    var serialized: String {
        var parts: [String] = []
        if cmd { parts.append("cmd") }
        if opt { parts.append("opt") }
        if ctrl { parts.append("ctrl") }
        if shift { parts.append("shift") }
        parts.append(key)
        return parts.joined(separator: "+")
    }

    static func parse(_ s: String) -> KeyBinding? {
        let parts = s.split(separator: "+").map(String.init)
        guard let key = parts.last, !key.isEmpty else { return nil }
        // The key must be a single character or a known named key — this
        // rejects malformed forms like "cmd+" (where split drops the
        // trailing empty and "cmd" would masquerade as the key).
        guard key.count == 1 || key == "return" || key == "space" || key == "tab" else { return nil }
        var b = KeyBinding(key: key)
        for p in parts.dropLast() {
            switch p {
            case "cmd": b.cmd = true
            case "opt": b.opt = true
            case "ctrl": b.ctrl = true
            case "shift": b.shift = true
            default: break
            }
        }
        return b
    }

    // Human glyph form like "⌘D" / "⌘⏎".
    var display: String {
        var s = ""
        if ctrl { s += "⌃" }
        if opt { s += "⌥" }
        if shift { s += "⇧" }
        if cmd { s += "⌘" }
        switch key {
        case "return": s += "⏎"
        case "space": s += "␣"
        case "tab": s += "⇥"
        default: s += key.uppercased()
        }
        return s
    }

    var hasModifier: Bool { cmd || opt || ctrl || shift }
}

enum KeyBindingsPrefs {
    static func storeKey(_ a: KBAction) -> String { "commandem.kb.\(a.rawValue)" }

    static func binding(for a: KBAction) -> KeyBinding {
        if let raw = UserDefaults.standard.string(forKey: storeKey(a)),
           let b = KeyBinding.parse(raw) {
            return b
        }
        return a.defaultBinding
    }

    static func set(_ b: KeyBinding, for a: KBAction) {
        UserDefaults.standard.set(b.serialized, forKey: storeKey(a))
    }

    static func reset(_ a: KBAction) {
        UserDefaults.standard.removeObject(forKey: storeKey(a))
    }
}

// KeyBindingsView is the editor sheet: one row per action with a key
// field, modifier toggles, the live glyph, and a reset. A binding with
// no modifier is allowed but flagged (it would fire while typing).
struct KeyBindingsView: View {
    @Environment(\.dismiss) private var dismiss
    // Re-read on every change so the displayed glyphs update live.
    @State private var refresh = 0

    // Fixed shortcuts, shown for discoverability (not user-editable).
    static let builtins: [(String, String)] = [
        ("Command palette / quick-switch", "⌘K · ⌘P"),
        ("This shortcut cheatsheet", "⌘/"),
        ("Filter: All / Attention / Active", "⌃⌘1 · ⌃⌘2 · ⌃⌘3"),
        ("Previous / next project", "⌘[ · ⌘]"),
        ("Detail tab 1–9", "⌘1 … ⌘9"),
        ("Previous / next tab", "⌘⌥[ · ⌘⌥]"),
        ("New window (opens as a tab)", "⌘N"),
        ("New project", "⌘⇧N"),
        ("Previous / next window tab", "⌘⇧[ · ⌘⇧]"),
        ("Current / condensed sidebar · second pane", "⌘B · ⌘\\"),
        ("Find in conversation", "⌘F"),
        ("Recall last message (empty composer)", "↑"),
        ("Move selection", "↑ · ↓"),
        ("Send message", "⏎"),
        ("New line in message", "⇧⏎"),
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Keyboard shortcuts", systemImage: "keyboard")
                    .font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    Text("Act on the selected sidebar project. Arrow keys move the selection.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    ForEach(KBAction.allCases) { action in
                        KBRow(action: action, refresh: $refresh)
                        Divider()
                    }

                    Text("Built-in").font(.caption).foregroundStyle(.secondary).padding(.top, Space.xs)
                    ForEach(Self.builtins, id: \.0) { name, key in
                        HStack {
                            Text(name)
                            Spacer()
                            Text(key)
                                .font(.system(.caption, design: .monospaced))
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                .padding()
            }
        }
        .frame(width: 460, height: 400)
        .id(refresh)
    }
}

private struct KBRow: View {
    let action: KBAction
    @Binding var refresh: Int

    @State private var binding: KeyBinding = KeyBinding(key: "?")
    @State private var keyText = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                Text(action.title)
                Spacer()
                Text(binding.display)
                    .font(.system(.body, design: .monospaced).weight(.semibold))
                    .padding(.horizontal, Space.sm).padding(.vertical, 2)
                    .background(binding.hasModifier ? Color.secondary.opacity(0.15) : Color.orange.opacity(0.2))
                    .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
            }
            HStack(spacing: 10) {
                modToggle("⌘", \.cmd)
                modToggle("⌥", \.opt)
                modToggle("⌃", \.ctrl)
                modToggle("⇧", \.shift)
                TextField("key", text: $keyText)
                    .frame(width: 44)
                    .onChange(of: keyText) { _ in commitKey() }
                Spacer()
                Button("Reset") {
                    KeyBindingsPrefs.reset(action)
                    load()
                    bump()
                }
                .font(.caption)
            }
            if !binding.hasModifier {
                Text("No modifier; this fires while typing in any field.")
                    .font(.caption2)
                    .foregroundStyle(.orange)
            }
        }
        .onAppear(perform: load)
    }

    private func modToggle(_ glyph: String, _ kp: WritableKeyPath<KeyBinding, Bool>) -> some View {
        Toggle(glyph, isOn: Binding(
            get: { binding[keyPath: kp] },
            set: { binding[keyPath: kp] = $0; save() }))
            .toggleStyle(.button)
            .font(.system(.caption, design: .monospaced))
    }

    private func load() {
        binding = KeyBindingsPrefs.binding(for: action)
        switch binding.key {
        case "return": keyText = "⏎"
        case "space":  keyText = "␣"
        case "tab":    keyText = "⇥"
        default:       keyText = binding.key.uppercased()
        }
    }

    private func commitKey() {
        let t = keyText.trimmingCharacters(in: .whitespaces)
        guard let c = t.lowercased().first else { return }
        binding.key = String(c)
        // Keep the field showing a single uppercased char.
        keyText = String(c).uppercased()
        save()
    }

    private func save() {
        KeyBindingsPrefs.set(binding, for: action)
        bump()
    }

    private func bump() { refresh &+= 1 }
}
