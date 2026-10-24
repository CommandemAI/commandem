import SwiftUI

// UserProfile is the single-user identity surface (owner: "is there a user
// profile with pfp?"). Commandem is local + single-user, so this is display
// only -- a name + avatar (emoji or monogram on a color) shown in the sidebar
// footer, the canonical "account" slot. It's a pure @AppStorage convenience
// (like the menubar's other display prefs); it feeds NO Go state, attention
// policy, or safety decision -- it's just you, in the corner of your own
// command center.
enum UserProfilePrefs {
    static let nameKey = "commandem.userName"
    static let emojiKey = "commandem.userEmoji"
    static let colorKey = "commandem.userColorHex"

    // A small, legible avatar palette (hex). Empty = follow the app accent.
    static let colors: [String] = [
        "", "#3B82F6", "#10B981", "#8B5CF6", "#F59E0B", "#EF4444", "#EC4899", "#14B8A6",
    ]
}

// ProfileAvatar renders the identity badge: the emoji if set, else the name's
// monogram, on a filled circle (chosen color or accent).
struct ProfileAvatar: View {
    let emoji: String
    let name: String
    let colorHex: String
    var size: CGFloat = 26

    private var fill: Color {
        colorHex.isEmpty ? Color.accentColor : Color(hex: colorHex)
    }
    private var monogram: String {
        let t = name.trimmingCharacters(in: .whitespaces)
        return t.isEmpty ? "?" : String(t.prefix(1)).uppercased()
    }

    var body: some View {
        ZStack {
            Circle().fill(fill.opacity(emoji.isEmpty ? 1 : 0.18))
            if emoji.isEmpty {
                Text(monogram)
                    .font(.system(size: size * 0.5, weight: .semibold))
                    .foregroundStyle(.white)
            } else {
                Text(emoji).font(.system(size: size * 0.62))
            }
        }
        .frame(width: size, height: size)
    }
}

// SidebarProfileFooter is the tappable footer row: avatar + name, opens the
// editor. Its own small view so reading its @AppStorage doesn't invalidate the
// window body (the render doctrine: hot/pref reads live in the smallest view).
struct SidebarProfileFooter: View {
    @AppStorage(UserProfilePrefs.nameKey) private var name = ""
    @AppStorage(UserProfilePrefs.emojiKey) private var emoji = ""
    @AppStorage(UserProfilePrefs.colorKey) private var colorHex = ""
    @State private var editing = false

    var body: some View {
        Button { editing = true } label: {
            HStack(spacing: 8) {
                ProfileAvatar(emoji: emoji, name: name, colorHex: colorHex, size: 24)
                Text(name.isEmpty ? "Set up your profile" : name)
                    .font(.callout)
                    .foregroundStyle(name.isEmpty ? .secondary : .primary)
                    .lineLimit(1)
                Spacer(minLength: 0)
                Image(systemName: "pencil").font(.caption2).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
            .padding(.horizontal, 10).padding(.vertical, 6)
        }
        .buttonStyle(.plain)
        .help("Edit your profile (name + avatar)")
        .sheet(isPresented: $editing) { ProfileEditorSheet() }
    }
}

// ProfileEditorSheet edits the name, avatar emoji (reusing the same emoji
// vocabulary as the project picker) and color.
struct ProfileEditorSheet: View {
    @AppStorage(UserProfilePrefs.nameKey) private var name = ""
    @AppStorage(UserProfilePrefs.emojiKey) private var emoji = ""
    @AppStorage(UserProfilePrefs.colorKey) private var colorHex = ""

    var body: some View {
        ProfileEditorContents(name: $name, emoji: $emoji, colorHex: $colorHex)
    }
}

// A small observed leaf owns the staged name. The persisted Binding comes
// from the original AppStorage so defaultAppStorage(privateSuite) is honored.
// Emoji and color remain direct, immediate AppStorage bindings.
@MainActor
private struct ProfileEditorContents: View {
    @Environment(\.dismiss) private var dismiss
    @Binding private var emoji: String
    @Binding private var colorHex: String
    @StateObject private var autosave: SettingsAutosaveController<String>
    @State private var pickEmoji = false
    @FocusState private var nameFocused: Bool

    init(name: Binding<String>, emoji: Binding<String>, colorHex: Binding<String>) {
        _emoji = emoji
        _colorHex = colorHex
        _autosave = StateObject(wrappedValue: SettingsAutosaveController(
            initialValue: name.wrappedValue,
            writer: { value in
                name.wrappedValue = value
                // Synchronous preference acceptance is not fsync durability.
            }))
    }

    private static let quickEmoji = ["🧑‍💻","👩‍💻","👨‍💻","🦊","🐙","🚀","⭐️","🔥","🎯","🧠","👑","🐳"]

    var body: some View {
        let name = autosave.draft
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                ProfileAvatar(emoji: emoji, name: name, colorHex: colorHex, size: 48)
                Text("Your profile").font(.title3.weight(.semibold))
                Spacer()
            }

            VStack(alignment: .leading, spacing: 4) {
                Text("Name").font(.caption).foregroundStyle(.secondary)
                TextField("Your name", text: Binding(
                    get: { autosave.draft },
                    set: { autosave.edit($0, kind: .text) }))
                    .textFieldStyle(.roundedBorder)
                    .focused($nameFocused)
                    .onSubmit { autosave.flush() }
                    .onChange(of: nameFocused) { old, new in
                        if old && !new { autosave.flush() }
                    }
            }

            VStack(alignment: .leading, spacing: 4) {
                Text("Avatar").font(.caption).foregroundStyle(.secondary)
                HStack(spacing: 6) {
                    ForEach(Self.quickEmoji, id: \.self) { e in
                        Button { emoji = e } label: {
                            Text(e).font(.system(size: 20))
                                .padding(4)
                                .background(emoji == e ? Color.accentColor.opacity(0.25) : .clear)
                                .clipShape(RoundedRectangle(cornerRadius: 6))
                        }
                        .buttonStyle(.plain)
                    }
                    Button("More…") { pickEmoji = true }.font(.caption)
                    if !emoji.isEmpty {
                        Button { emoji = "" } label: { Image(systemName: "xmark.circle") }
                            .buttonStyle(.plain).foregroundStyle(.tertiary)
                            .help("Clear emoji (use a monogram)")
                    }
                }
            }

            VStack(alignment: .leading, spacing: 4) {
                Text("Color").font(.caption).foregroundStyle(.secondary)
                HStack(spacing: 8) {
                    ForEach(UserProfilePrefs.colors, id: \.self) { hex in
                        Circle()
                            .fill(hex.isEmpty ? Color.accentColor : Color(hex: hex))
                            .frame(width: 22, height: 22)
                            .overlay(Circle().strokeBorder(.primary.opacity(colorHex == hex ? 0.8 : 0), lineWidth: 2))
                            .overlay(hex.isEmpty ? Text("A").font(.caption2).foregroundStyle(.white) : nil)
                            .onTapGesture { colorHex = hex }
                    }
                }
            }

            HStack {
                Spacer()
                SettingsAutosaveStatus(controller: autosave)
                Button("Done") { autosave.flush(); dismiss() }
                    .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
            }
        }
        .padding(18)
        .frame(width: 380)
        .onDisappear { autosave.flush() }
        .sheet(isPresented: $pickEmoji) {
            IconPickerSheet(project: name.isEmpty ? "you" : name, current: emoji,
                            onSet: { emoji = $0; pickEmoji = false },
                            onClear: { emoji = ""; pickEmoji = false },
                            onCancel: { pickEmoji = false })
        }
    }
}
