import AppKit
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

    /// Spoken and tooltip name for a swatch, so a colour is never chosen by
    /// sight alone.
    static func colorName(_ hex: String) -> String {
        switch hex {
        case "": "App accent"
        case "#3B82F6": "Blue"
        case "#10B981": "Green"
        case "#8B5CF6": "Purple"
        case "#F59E0B": "Amber"
        case "#EF4444": "Red"
        case "#EC4899": "Pink"
        case "#14B8A6": "Teal"
        default: hex
        }
    }

    /// The quick avatar choices with the name VoiceOver reads for each.
    static let quickEmoji: [(emoji: String, name: String)] = [
        ("🧑‍💻", "Technologist"), ("👩‍💻", "Woman technologist"), ("👨‍💻", "Man technologist"),
        ("🦊", "Fox"), ("🐙", "Octopus"), ("🚀", "Rocket"), ("⭐️", "Star"), ("🔥", "Fire"),
        ("🎯", "Target"), ("🧠", "Brain"), ("👑", "Crown"), ("🐳", "Whale"),
    ]
}

// ProfileAvatar renders the identity badge. Owner decision 2026-11-13: the
// macOS account picture, with the emoji as an override; the monogram on a
// filled circle (chosen color or accent) when there is neither.
struct ProfileAvatar: View {
    let emoji: String
    let name: String
    let colorHex: String
    var size: CGFloat = 26
    /// The macOS account picture, when the caller has it cached.
    var picture: NSImage? = nil

    private var fill: Color {
        colorHex.isEmpty ? Color.accentColor : Color(hex: colorHex)
    }
    private var monogram: String {
        let t = name.trimmingCharacters(in: .whitespaces)
        return t.isEmpty ? "?" : String(t.prefix(1)).uppercased()
    }

    var body: some View {
        ZStack {
            if emoji.isEmpty, let picture {
                Image(nsImage: picture).resizable().scaledToFill().clipShape(Circle())
            } else {
                Circle().fill(fill.opacity(emoji.isEmpty ? 1 : 0.18))
                if emoji.isEmpty {
                    Text(monogram)
                        .font(.system(size: size * 0.5, weight: .semibold))
                        .foregroundStyle(.white)
                } else {
                    Text(emoji).font(.system(size: size * 0.62))
                }
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

extension Notification.Name {
    /// The app-menu command "Accounts and Usage" opens the footer menu.
    static let commandemOpenProfileMenu = Notification.Name("CommandemOpenProfileMenu")
}

// ProfileFooterRow is the closed footer: avatar, name, and a usage figure only
// when it matters (80 percent or above). Pure values in, so each state is a
// snapshot case; it reads no preference and no store.
struct ProfileFooterRow: View {
    let name: String
    let emoji: String
    let colorHex: String
    var picture: NSImage? = nil
    var summary = ProfileFooterSummary()
    var updatePending = false

    var body: some View {
        HStack(spacing: 8) {
            ProfileAvatar(emoji: emoji, name: name, colorHex: colorHex, size: 24, picture: picture)
                .overlay(alignment: .topTrailing) {
                    if updatePending {
                        Circle().fill(Color.accentColor)
                            .frame(width: 7, height: 7)
                            .overlay(Circle().strokeBorder(Color(nsColor: .windowBackgroundColor), lineWidth: 1))
                            .offset(x: 2, y: -2)
                    }
                }
            Text(name.isEmpty ? "Set up your profile" : name)
                .font(.callout)
                .foregroundStyle(name.isEmpty ? .secondary : .primary)
                .lineLimit(1)
            Spacer(minLength: 0)
            if let figure = summary.figure {
                Text(figure)
                    .font(.caption.monospacedDigit().weight(summary.isAtLimit ? .semibold : .regular))
                    .foregroundStyle(summary.isAtLimit ? AnyShapeStyle(Color.orange) : AnyShapeStyle(HierarchicalShapeStyle.secondary))
            }
            Image(systemName: "chevron.up.chevron.down").font(.caption2).foregroundStyle(.tertiary)
        }
        .contentShape(Rectangle())
        .padding(.horizontal, 10).padding(.vertical, 6)
    }
}

/// An invisible AppKit view the native menu is positioned against.
private struct ProfileMenuAnchor: NSViewRepresentable {
    final class Box { weak var view: NSView? }
    let box: Box
    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        box.view = view
        return view
    }
    func updateNSView(_ view: NSView, context: Context) { box.view = view }
}

/// What the menu needs, gathered at click time from memory: the usage store,
/// the account cache, defaults. No command, XPC or file read happens here.
@MainActor
enum ProfileMenuState {
    nonisolated static func defaultAccounts() -> [String: String] {
        Dictionary(uniqueKeysWithValues: ProfileUsageText.switchable.map { ($0, AgentAccountPrefs.global(agent: $0)) })
    }

    /// Pure counter for the update row.
    nonisolated static func midTurnCount(_ busy: [Bool]) -> Int { busy.filter { $0 }.count }

    static func privacyPosture() -> ProfilePosture {
        let agent = ChatAgentPrefs.globalAgent
        return ProfilePosture(current: PrivacyModePrefs.effective().rawValue, options: PrivacyMode.allCases.map {
            .init(id: $0.rawValue, label: $0.label, enabled: $0.isSupported(agent: agent))
        })
    }

    static func agentModePosture() -> ProfilePosture {
        let stored = TestPrefsOverride.defaults.string(forKey: ChatModePrefs.defaultKey) ?? "default"
        return ProfilePosture(current: ChatModePrefs.all.contains(stored) ? stored : "default",
                              options: ChatModePrefs.all.map { .init(id: $0, label: ChatModePrefs.label($0)) })
    }

    static func input(ownerName: String, store: AccountUsageStore, updatePending: Bool = false,
                      now: Date = Date()) -> ProfileMenuInput {
        var input = ProfileMenuInput(ownerName: ownerName, rows: store.rows, usageError: store.lastError,
                                     defaultAccounts: defaultAccounts(), now: now)
        input.lanesAtLimit = store.lanesAtLimit
        input.updatePending = updatePending
        if updatePending {
            input.chatsMidTurn = midTurnCount(ChatRegistry.shared.allChats().map { $0.chat.busy })
        }
        input.privacy = privacyPosture()
        input.agentMode = agentModePosture()
        for provider in ProfileUsageText.providers {
            if ProfileUsageText.switchable.contains(provider) {
                input.accounts[provider] = AgentAccountProfiles.accounts(for: provider).map(\.name)
            }
            if let installed = AgentInstallCache.shared.isInstalled(provider) { input.installed[provider] = installed }
        }
        return input
    }
}

/// Switching the default account changes it for NEW chats only (owner decision
/// 2026-11-13). An open chat that was inheriting the old default is pinned to
/// the account it is on before the default moves, so it never changes account
/// underneath a conversation.
enum ProfileDefaultAccountSwitch {
    struct OpenChat: Equatable {
        var project: String
        var preferenceKey: String
        var agent: String
        /// The account this chat resolves to today.
        var account: String
        /// True when that account comes from the chat's or project's own choice.
        var hasOverride: Bool
    }

    /// Pure: the open chats that must be pinned before `provider` moves to `newDefault`.
    static func pins(open: [OpenChat], provider: String, newDefault: String) -> [OpenChat] {
        var seen = Set<String>()
        return open.filter {
            $0.agent == provider && !$0.hasOverride && $0.account != newDefault
                && seen.insert($0.preferenceKey).inserted
        }
    }

    @MainActor static func openChats(provider: String) -> [OpenChat] {
        ChatRegistry.shared.allChats().compactMap { entry in
            guard let started = entry.chat.startedAccount, started.agent == provider else { return nil }
            let key = entry.chat.registryPreferenceKey.isEmpty ? entry.project : entry.chat.registryPreferenceKey
            let own = AgentAccountPrefs.hasOverride(agent: provider, for: entry.project, preferenceKey: key)
                || (key != entry.project
                    && AgentAccountPrefs.hasOverride(agent: provider, for: entry.project, preferenceKey: entry.project))
            return OpenChat(project: entry.project, preferenceKey: key, agent: provider,
                            account: AgentAccountPrefs.account(agent: provider, for: entry.project, preferenceKey: key),
                            hasOverride: own)
        }
    }

    @MainActor static func apply(provider: String, account: String) {
        for chat in pins(open: openChats(provider: provider), provider: provider, newDefault: account) {
            AgentAccountPrefs.set(chat.account, agent: provider, for: chat.project, preferenceKey: chat.preferenceKey)
        }
        AgentAccountPrefs.setGlobal(account, agent: provider)
    }
}

// SidebarProfileFooter is the footer row in the sidebar's account slot. A click
// opens a native menu built at that moment from the shared usage store; the
// name, emoji and colour editor is one row inside it. Its own small view so its
// @AppStorage and store reads do not invalidate the window body.
struct SidebarProfileFooter: View {
    let model: CommandemModel
    @AppStorage(UserProfilePrefs.nameKey) private var name = ""
    @AppStorage(UserProfilePrefs.emojiKey) private var emoji = ""
    @AppStorage(UserProfilePrefs.colorKey) private var colorHex = ""
    @State private var editing = false
    @State private var defaults = ProfileMenuState.defaultAccounts()
    @State private var anchor = ProfileMenuAnchor.Box()

    var body: some View {
        let summary = ProfileFooterSummary.make(rows: AccountUsageStore.shared.rows, defaultAccounts: defaults)
        Button { openMenu() } label: {
            ProfileFooterRow(name: name, emoji: emoji, colorHex: colorHex, picture: OwnerMacProfile.cached,
                             summary: summary, updatePending: model.updateAvailable)
        }
        .buttonStyle(.plain)
        .background(ProfileMenuAnchor(box: anchor))
        .accessibilityLabel(summary.accessibilityLabel(name: name, updatePending: model.updateAvailable))
        .accessibilityHint("Opens menu")
        .help("Profile, accounts and usage")
        .onReceive(NotificationCenter.default.publisher(for: .commandemAgentAccountChanged)) { _ in
            let next = ProfileMenuState.defaultAccounts()
            if next != defaults { defaults = next }
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemOpenProfileMenu)) { _ in openMenu() }
        .sheet(isPresented: $editing) { ProfileEditorSheet() }
    }

    private func openMenu() {
        guard let view = anchor.view else { return }
        let rows = ProfileMenuBuilder.rows(ProfileMenuState.input(ownerName: name, store: .shared,
                                                                      updatePending: model.updateAvailable))
        ProfileMenuPresenter.pop(ProfileMenuPresenter.menu(rows) { handle($0) }, from: view)
    }

    private func handle(_ action: ProfileMenuAction) {
        switch action {
        case .setDefaultAccount(let provider, let account):
            ProfileDefaultAccountSwitch.apply(provider: provider, account: account)
            model.flash("New \(ProfileUsageText.label(provider)) chats now use \(account)")
        case .accountSignIn, .manageAccounts:
            model.openConfiguration(.profiles)
        case .openLimitedChats:
            // Bridge will filter to these chats; until it lands, the Inbox.
            model.pendingWindowCommand = "inbox"
        case .relaunch:
            // The one relaunch entry point; any confirmation lives there.
            AppUpdateWatch.relaunch()
        case .setPrivacy(let raw):
            guard let mode = PrivacyMode(rawValue: raw) else { return }
            let agent = ChatAgentPrefs.globalAgent
            guard mode.isSupported(agent: agent) else {
                model.flash("\(mode.label) is unavailable for \(ChatAgentPrefs.label(agent))")
                return
            }
            PrivacyModePrefs.set(mode)
            model.flash("Privacy: \(mode.label)")
        case .privacySettings:
            model.openConfiguration(.security)
        case .setAgentMode(let mode):
            guard ChatModePrefs.all.contains(mode) else { return }
            TestPrefsOverride.defaults.set(mode, forKey: ChatModePrefs.defaultKey)
            model.flash("Agent mode for new chats: \(ChatModePrefs.label(mode))")
        case .openUsage:
            model.pendingWindowCommand = "usage"
        case .editProfile:
            editing = true
        case .openSettings:
            model.pendingWindowCommand = "settings"
        }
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

    var body: some View {
        let name = autosave.draft
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                ProfileAvatar(emoji: emoji, name: name, colorHex: colorHex, size: 48)
                Text("Your profile").font(.title3.weight(.semibold))
                    .accessibilityAddTraits(.isHeader)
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
                    ForEach(UserProfilePrefs.quickEmoji, id: \.emoji) { choice in
                        Button { emoji = choice.emoji } label: {
                            Text(choice.emoji).font(.system(size: 20))
                                .padding(4)
                                .background(emoji == choice.emoji ? Color.accentColor.opacity(0.25) : .clear)
                                .clipShape(RoundedRectangle(cornerRadius: 6))
                        }
                        .buttonStyle(.plain)
                        .help(choice.name)
                        .accessibilityLabel("\(choice.name) avatar")
                        .accessibilityAddTraits(emoji == choice.emoji ? .isSelected : [])
                    }
                    Button("More…") { pickEmoji = true }.font(.caption)
                        .accessibilityLabel("More avatars")
                    if !emoji.isEmpty {
                        Button { emoji = "" } label: { Image(systemName: "xmark.circle") }
                            .buttonStyle(.plain).foregroundStyle(.tertiary)
                            .help("Clear the emoji. The avatar falls back to your picture or initial.")
                            .accessibilityLabel("Clear emoji")
                    }
                }
            }

            VStack(alignment: .leading, spacing: 4) {
                Text("Color").font(.caption).foregroundStyle(.secondary)
                HStack(spacing: 8) {
                    ForEach(UserProfilePrefs.colors, id: \.self) { hex in
                        // A real button: focusable from the keyboard and named
                        // for VoiceOver. It was a Circle with a tap gesture.
                        Button { colorHex = hex } label: {
                            Circle()
                                .fill(hex.isEmpty ? Color.accentColor : Color(hex: hex))
                                .frame(width: 22, height: 22)
                                .overlay(Circle().strokeBorder(.primary.opacity(colorHex == hex ? 0.8 : 0), lineWidth: 2))
                                .overlay(hex.isEmpty ? Text("A").font(.caption2).foregroundStyle(.white) : nil)
                        }
                        .buttonStyle(.plain)
                        .help(UserProfilePrefs.colorName(hex))
                        .accessibilityLabel("\(UserProfilePrefs.colorName(hex)) avatar color")
                        .accessibilityAddTraits(colorHex == hex ? .isSelected : [])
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
