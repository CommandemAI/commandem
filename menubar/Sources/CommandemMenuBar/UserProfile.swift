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

    static func applyAgentModeForNewChats(_ mode: String, model: CommandemModel) {
        guard ChatModePrefs.all.contains(mode) else { return }
        TestPrefsOverride.defaults.set(mode, forKey: ChatModePrefs.defaultKey)
        model.flash("Agent mode for new chats: \(ChatModePrefs.label(mode))")
    }

    static func input(ownerName: String, store: AccountUsageStore, updatePending: Bool = false,
                      now: Date = Date()) -> ProfileMenuInput {
        var input = ProfileMenuInput(ownerName: ownerName, rows: store.rows, usageError: store.lastError ?? store.lastWarmError,
                                     defaultAccounts: defaultAccounts(), now: now)
        input.lanesAtLimit = store.lanesAtLimit
        input.lanesAtLimitStatus = store.lanesAtLimitStatus
        input.updatePending = updatePending
        if updatePending {
            input.chatsMidTurn = midTurnCount(ChatRegistry.shared.allChats().map { $0.chat.busy })
        }
        input.privacy = privacyPosture()
        input.agentMode = agentModePosture()
        for provider in ProfileUsageText.providers {
            if ProfileUsageText.switchable.contains(provider) {
                let names = AgentAccountProfiles.accounts(for: provider).map(\.name)
                input.accounts[provider] = names
                for name in names {
                    if let kind = AccountBillingStore.kind(provider: provider, account: name) {
                        input.billing[AccountBillingStore.key(provider, name)] = kind
                    }
                }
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
        var account: String
        var hasOverride: Bool
    }
    static func pins(open: [OpenChat], provider: String, newDefault: String) -> [OpenChat] {
        var seen = Set<[Data]>()
        return open.filter {
            $0.agent == provider && !$0.hasOverride && $0.account != newDefault
                && seen.insert([Data($0.project.utf8), Data($0.preferenceKey.utf8)]).inserted
        }
    }
    private struct Key: Hashable {
        let project: Data
        let namespace: Data
        let provider: Data
        init(_ project: String, _ namespace: String, _ provider: String) {
            self.project = Data(project.utf8); self.namespace = Data(namespace.utf8); self.provider = Data(provider.utf8)
        }
    }
    private struct PrivatePin {
        let account: String
        let witness: OpenChatTabMounts.AccountPinWitness
    }
    @MainActor private static var privatePins: [Key: PrivatePin] = [:]

    /// Private pins are process-local and bound to the actual lease identity.
    /// Closing/replacing a tab never transfers its account to a new tab.
    @MainActor static func account(agent: String, for project: String, preferenceKey: String? = nil,
                                   startedOn: String? = nil) -> String {
        let namespace = preferenceKey?.isEmpty == false ? preferenceKey! : project
        let key = Key(project, namespace, agent)
        if let pin = privatePins[key] {
            if OpenChatTabMounts.shared.isCurrentAccountPin(pin.witness) { return pin.account }
            privatePins[key] = nil
        }
        // A chat that already started on a named account keeps it when nothing
        // is saved for its key. Falling to "default" there looks in another
        // history home and the visible chat appeared lost (2026-11-19).
        if let startedOn, startedOn != "default", !startedOn.isEmpty,
           !AgentAccountPrefs.hasOverride(agent: agent, for: project, preferenceKey: preferenceKey),
           !AgentAccountPrefs.hasOverride(agent: agent, for: project, preferenceKey: project) {
            return startedOn
        }
        // A NEW Claude chat with no saved choice anywhere starts on the account
        // with the fewest live lanes. Any saved choice (this key, the project,
        // or the owner's default for new chats) wins; so does a pick already
        // made for this key, which keeps the answer stable until the chat
        // starts and its account is saved.
        if agent == "claude",
           !AgentAccountPrefs.hasOverride(agent: agent, for: project, preferenceKey: preferenceKey),
           !AgentAccountPrefs.hasOverride(agent: agent, for: project, preferenceKey: project),
           !AgentAccountPrefs.hasExplicitGlobal(agent: agent) {
            if let chosen = balancedPicks[key] { return chosen }
            if AgentAccountProfiles.isLoaded("claude"),
               let chosen = ClaudeLaneBalanceCache.pick(accounts: AgentAccountProfiles.accounts(for: "claude")) {
                balancedPicks[key] = chosen
                return chosen
            }
        }
        return AgentAccountPrefs.account(agent: agent, for: project, preferenceKey: preferenceKey)
    }
    @MainActor private static var balancedPicks: [Key: String] = [:]
    @MainActor static func resetBalancedPicksForTesting() { balancedPicks = [:] }
    /// The account the live chat for this key started on, if any.
    @MainActor static func startedAccount(agent: String, project: String, preferenceKey: String) -> String? {
        let started = ChatRegistry.shared.existingChat(project: project, key: preferenceKey, agent: agent)?.startedAccount
        return started?.agent == agent ? started?.account : nil
    }
    /// Once a chat has started on a named account, save that choice for its key
    /// so a relaunch resolves the same account. An account the key already
    /// inherits (its own override, a private pin, or the provider default)
    /// needs no write, so "Use inherited account" is not undone.
    @MainActor @discardableResult
    static func persistStartedAccount(_ account: String, agent: String, project: String,
                                      preferenceKey: String) -> Bool {
        guard AgentAccountPrefs.supports(agent), !account.isEmpty, account != "default",
              !AgentAccountPrefs.hasOverride(agent: agent, for: project, preferenceKey: preferenceKey),
              !AgentAccountPrefs.hasOverride(agent: agent, for: project, preferenceKey: project),
              privatePins[Key(project, preferenceKey, agent)] == nil,
              AgentAccountPrefs.global(agent: agent) != account else { return false }
        AgentAccountPrefs.set(account, agent: agent, for: project, preferenceKey: preferenceKey)
        return true
    }
    @MainActor static func clearPrivatePin(agent: String, project: String, preferenceKey: String) {
        privatePins[Key(project, preferenceKey, agent)] = nil
        balancedPicks[Key(project, preferenceKey, agent)] = nil
    }
    /// Only a committed explicit choice retires a volatile default-preservation
    /// pin. Unchanged and deferred requests leave the pin intact.
    @MainActor static func commitExplicitAccount(_ name: String, agent: String, project: String,
                                                 preferenceKey: String, clearOverride: Bool = false) {
        clearPrivatePin(agent: agent, project: project, preferenceKey: preferenceKey)
        if clearOverride {
            AgentAccountPrefs.clear(agent: agent, for: project, preferenceKey: preferenceKey)
        } else {
            AgentAccountPrefs.set(name, agent: agent, for: project, preferenceKey: preferenceKey)
        }
    }
    @MainActor private static func capture(_ tab: OpenChatTabMount) -> OpenChat {
        let key = Key(tab.project, tab.preferenceKey, tab.agent)
        let volatile = privatePins[key].map { OpenChatTabMounts.shared.isCurrentAccountPin($0.witness) } == true
        let own = volatile || AgentAccountPrefs.hasOverride(agent: tab.agent, for: tab.project, preferenceKey: tab.preferenceKey)
            || (tab.preferenceKey != tab.project && AgentAccountPrefs.hasOverride(agent: tab.agent, for: tab.project, preferenceKey: tab.project))
        let lastStart = tab.chatStarted
            ? ChatRegistry.shared.existingChat(project: tab.project, key: tab.preferenceKey, agent: tab.agent)?.startedAccount
            : nil
        let current = lastStart?.agent == tab.agent ? lastStart?.account : nil
        return OpenChat(project: tab.project, preferenceKey: tab.preferenceKey, agent: tab.agent,
                        account: current ?? account(agent: tab.agent, for: tab.project, preferenceKey: tab.preferenceKey),
                        hasOverride: own)
    }
    @MainActor static func openChats(provider: String) -> [OpenChat] {
        guard case .ready(let witnesses) = OpenChatTabMounts.shared.accountSwitchSnapshot else { return [] }
        return witnesses.filter { $0.tab.agent == provider }.map { capture($0.tab) }
    }
    private struct Pinned {
        let chat: OpenChat
        let witness: OpenChatTabMounts.AccountPinWitness
    }
    @MainActor final class Change {
        let provider: String
        let previous: String
        let selected: String
        private let records: [Pinned]
        var pinned: [OpenChat] { records.map(\.chat) }
        private var consumed = false
        fileprivate init(provider: String, previous: String, selected: String,
                         records: [(OpenChat, OpenChatTabMounts.AccountPinWitness)]) {
            self.provider = provider; self.previous = previous; self.selected = selected
            self.records = records.map { Pinned(chat: $0.0, witness: $0.1) }
        }
        @discardableResult func undo() -> Bool {
            guard !consumed else { return false }
            consumed = true
            guard AgentAccountPrefs.global(agent: provider) == selected,
                  case .ready = OpenChatTabMounts.shared.accountSwitchSnapshot else { return false }
            // Preserve chats opened since the original click before moving back.
            _ = ProfileDefaultAccountSwitch.apply(provider: provider, account: previous)
            for record in records where OpenChatTabMounts.shared.isCurrentAccountPin(record.witness) {
                let pin = record.chat
                let key = Key(pin.project, pin.preferenceKey, provider)
                // A fresh privacy decision can create a volatile pin while
                // the heartbeat witness still says standard. Undo the actual
                // effect, rather than trusting that older privacy snapshot.
                if let value = privatePins[key], value.account == pin.account,
                   OpenChatTabMounts.shared.isCurrentAccountPin(value.witness) {
                    privatePins[key] = nil
                } else if AgentAccountPrefs.hasOverride(agent: provider, for: pin.project, preferenceKey: pin.preferenceKey),
                          AgentAccountPrefs.account(agent: provider, for: pin.project, preferenceKey: pin.preferenceKey) == pin.account {
                    AgentAccountPrefs.clear(agent: provider, for: pin.project, preferenceKey: pin.preferenceKey)
                }
            }
            NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: provider)
            return true
        }
    }
    /// One synchronous authority for footer, Dock and chat-menu defaults.
    /// Ambiguous mounts refuse before the first preference write.
    @MainActor @discardableResult static func apply(provider: String, account selected: String) -> Change? {
        guard AgentAccountPrefs.supports(provider), !selected.isEmpty,
              case .ready(let witnesses) = OpenChatTabMounts.shared.accountSwitchSnapshot else { return nil }
        let previous = AgentAccountPrefs.global(agent: provider)
        guard previous != selected else { return nil }
        privatePins = privatePins.filter { OpenChatTabMounts.shared.isCurrentAccountPin($0.value.witness) }
        let candidates = witnesses.filter { $0.tab.agent == provider }
        let selectedPins = pins(open: candidates.map { capture($0.tab) }, provider: provider, newDefault: selected)
        let records = candidates.compactMap { witness -> (OpenChat, OpenChatTabMounts.AccountPinWitness)? in
            guard let pin = selectedPins.first(where: {
                Data($0.project.utf8) == Data(witness.tab.project.utf8)
                    && Data($0.preferenceKey.utf8) == Data(witness.tab.preferenceKey.utf8)
            }), let owner = OpenChatTabMounts.shared.captureAccountPin(witness) else { return nil }
            return (pin, owner)
        }
        guard records.count == selectedPins.count else { return nil }
        for (pin, witness) in records {
            let tab = witness.tab
            // Mount privacy refreshes on a heartbeat. The current exact
            // pane decision must prevent a private auto-pin immediately;
            // a still-private witness remains a conservative veto too.
            let ephemeral = tab.ephemeral || PrivacyModePrefs.effective(
                project: tab.project, paneKey: tab.preferenceKey).usesEphemeralRetention
            if ephemeral {
                privatePins[Key(tab.project, tab.preferenceKey, provider)] = PrivatePin(account: pin.account, witness: witness)
            } else {
                AgentAccountPrefs.set(pin.account, agent: provider, for: pin.project, preferenceKey: pin.preferenceKey)
            }
        }
        AgentAccountPrefs.setGlobal(selected, agent: provider)
        AccountUsageStore.shared.refreshAfterAccountSwitch()
        return Change(provider: provider, previous: previous, selected: selected, records: records)
    }
    @MainActor static func select(provider: String, account: String, model: CommandemModel) {
        if case .ambiguous = OpenChatTabMounts.shared.accountSwitchSnapshot {
            model.flash("Account default was not changed because an open tab has conflicting identities.")
            return
        }
        guard let change = apply(provider: provider, account: account) else { return }
        let kept = change.pinned.count
        announce(provider: provider, account: account, kept: kept, model: model) { change.undo() }
    }

    /// How long the "New chats now use ..." banner stays (Undo works until then).
    static let bannerLifetime: TimeInterval = 8

    @MainActor static func announce(provider: String, account: String, kept: Int, model: CommandemModel,
                                    lifetime: TimeInterval = bannerLifetime, undo: @escaping () -> Bool) {
        let disclosure = kept == 0 ? "" : ". Kept \(kept) open chat\(kept == 1 ? "" : "s") on their current account"
        model.flash("New \(ProfileUsageText.label(provider)) chats now use \(account)\(disclosure)",
                    actionTitle: "Undo", autoDismissAfter: lifetime) { [weak model] in
            if !undo() { model?.flash("The account default changed again. Nothing was undone.") }
        }
    }
}

struct ProfileAccountSetupTarget: Identifiable {
    let id = UUID()
    let identity: AgentSetupIdentity
    init(provider: String, account: String, commandemPath: String?) {
        identity = AgentSetupIdentity(provider: provider, profile: account, commandemPath: commandemPath,
            scopeKey: "profile-footer:" + provider, generation: 0, ownerID: UUID().uuidString)
    }
}

struct SidebarProfileFooter: View {
    let model: CommandemModel
    @AppStorage(UserProfilePrefs.nameKey) private var name = ""
    @AppStorage(UserProfilePrefs.emojiKey) private var emoji = ""
    @AppStorage(UserProfilePrefs.colorKey) private var colorHex = ""
    @State private var editing = false
    @State private var accountSetup: ProfileAccountSetupTarget?
    @State private var defaults = ProfileMenuState.defaultAccounts()
    /// The provider whose default was last switched (else the chat agent): its
    /// usage shows even below the at-risk floor.
    @State private var focus: String? = ChatAgentPrefs.globalAgent
    @State private var anchor = ProfileMenuAnchor.Box()

    var body: some View {
        let summary = ProfileFooterSummary.make(rows: AccountUsageStore.shared.rows, defaultAccounts: defaults, focus: focus)
        Button { openMenu() } label: {
            ProfileFooterRow(name: name, emoji: emoji, colorHex: colorHex, picture: OwnerMacProfile.cached,
                             summary: summary, updatePending: model.updateAvailable)
        }
        .buttonStyle(.plain)
        .background(ProfileMenuAnchor(box: anchor))
        .accessibilityLabel(summary.accessibilityLabel(name: name, updatePending: model.updateAvailable))
        .accessibilityHint("Opens menu")
        .help("Profile, accounts and usage")
        .onReceive(NotificationCenter.default.publisher(for: .commandemAgentAccountChanged)) { note in
            let next = ProfileMenuState.defaultAccounts()
            if next != defaults { defaults = next }
            if let provider = note.object as? String, provider != focus { focus = provider }
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemOpenProfileMenu)) { _ in openMenu() }
        .sheet(isPresented: $editing) { ProfileEditorSheet() }
        .sheet(item: $accountSetup) { target in
            AgentSetupView(identity: target.identity, commandemModel: model)
        }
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
            ProfileDefaultAccountSwitch.select(provider: provider, account: account, model: model)
        case .accountSignIn(let provider):
            accountSetup = ProfileAccountSetupTarget(provider: provider, account: AgentAccountPrefs.global(agent: provider), commandemPath: model.commandemPath)
        case .manageAccounts:
            model.openConfiguration(.profiles)
        case .openLimitedChats:
            // Bridge will filter to these chats; until it lands, the Inbox.
            model.pendingWindowCommand = "inbox"
        case .relaunch:
            // The one relaunch entry point; any confirmation lives there.
            AppUpdateWatch.relaunch(requester: .button)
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
            ProfileMenuState.applyAgentModeForNewChats(mode, model: model)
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
                VStack(alignment: .leading, spacing: 6) {
                    // Six choices fit without competing with the text action.
                    ForEach(0..<2, id: \.self) { row in
                        HStack(spacing: 6) {
                            ForEach(Array(UserProfilePrefs.quickEmoji.dropFirst(row * 6).prefix(6)), id: \.emoji) { choice in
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
                        }
                    }
                    HStack(spacing: 8) {
                        Button("More…") { pickEmoji = true }.font(.caption)
                            .fixedSize(horizontal: true, vertical: false)
                            .accessibilityLabel("More avatars")
                        if !emoji.isEmpty {
                            Button { emoji = "" } label: { Image(systemName: "xmark.circle") }
                                .buttonStyle(.plain).foregroundStyle(.tertiary)
                                .help("Clear the emoji. The avatar falls back to your picture or initial.")
                                .accessibilityLabel("Clear emoji")
                        }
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
