import Foundation
import SwiftUI

// Swift mirror of contract/vocab.json `chat_carry_over` (mission m-ee802714),
// asserted by ChatCarryOverTests. Compare through these types, never literals.

/// What a chat does with a session recorded under another account
/// (`carry_over_mode`). The first case is the default.
enum ChatCarryOverMode: String, CaseIterable, Codable, Hashable {
    case carryOver = "carry_over"
    case full
    case digest
    case never

    var label: String {
        switch self {
        case .carryOver: return "Carry over (copy, fork, summary above the limit)"
        case .full: return "Always carry the full session"
        case .digest: return "Digest only (never copy)"
        case .never: return "Never (copy and seed nothing)"
        }
    }

    var detail: String {
        switch self {
        case .carryOver:
            return "After an account switch the chat copies its session into the new account and continues it as a fork. The original stays as a backup. A session over the size limit continues from its last summary instead."
        case .full:
            return "Always copy and fork the whole session, however long it is. Large sessions are slow to load."
        case .digest:
            return "Never copy a session between accounts. The chat starts from a digest of where it left off."
        case .never:
            return "Nothing is copied or carried between accounts, and new chats are not seeded from earlier sessions. The chat starts fresh and says so."
        }
    }
}

enum ChatCarryOverVocab {
    static let modeKey = "carry_over_mode"
    static let limitKey = "carry_over_limit"
    static let defaultLimit = 3000
    /// Notice category of a carried chat: the banner shows the start-fresh action.
    static let noticeCategory = "carry_over"
    /// Notice category when nothing was carried and the notice offers a choice.
    static let choiceCategory = "carry_over_choice"
    static let startFreshLabel = "Start fresh instead"
}

/// Settings model: reads and writes the Go preferences through `commandem prefs`
/// (the Go side owns the file). The last known values are mirrored into an
/// injected defaults suite so the pane paints at once; tests pass a throwaway one.
@MainActor
final class ChatCarryOverSettingsModel: ObservableObject {
    typealias Capture = @MainActor (String?, [String], TimeInterval) async -> CommandemExec.Result

    @Published private(set) var mode: ChatCarryOverMode
    @Published private(set) var limit: Int
    @Published private(set) var failure: String?

    static let modeDefaultsKey = "commandem.chatCarryOver.mode"
    static let limitDefaultsKey = "commandem.chatCarryOver.limit"

    private var commandemPath: String?
    private let defaults: UserDefaults
    private let capture: Capture

    init(commandemPath: String?, defaults: UserDefaults? = nil, capture: Capture? = nil) {
        let d = defaults ?? TestPrefsOverride.defaults
        self.defaults = d
        self.commandemPath = commandemPath
        self.capture = capture ?? { path, args, timeout in
            await CommandemExec.capture(commandemPath: path, args, timeout: timeout)
        }
        mode = d.string(forKey: Self.modeDefaultsKey).flatMap(ChatCarryOverMode.init(rawValue:)) ?? .carryOver
        let l = d.integer(forKey: Self.limitDefaultsKey)
        limit = l > 0 ? l : ChatCarryOverVocab.defaultLimit
    }

    func updateCommandemPath(_ path: String?) { commandemPath = path }

    /// Reads the saved values from the CLI.
    func refresh() async {
        async let m = capture(commandemPath, ["prefs", ChatCarryOverVocab.modeKey], 8)
        async let l = capture(commandemPath, ["prefs", ChatCarryOverVocab.limitKey], 8)
        let (mr, lr) = await (m, l)
        if mr.ok, let v = ChatCarryOverMode(rawValue: mr.output.trimmingCharacters(in: .whitespacesAndNewlines)) {
            adopt(mode: v)
        }
        if lr.ok, let n = Int(lr.output.trimmingCharacters(in: .whitespacesAndNewlines)), n > 0 {
            adopt(limit: n)
        }
    }

    func setMode(_ new: ChatCarryOverMode) async {
        let r = await capture(commandemPath, ["prefs", ChatCarryOverVocab.modeKey, new.rawValue], 12)
        guard r.ok else { failure = "Could not save the carry-over mode. Your choice was not applied; try again."; return }
        failure = nil
        adopt(mode: new)
    }

    func setLimit(_ new: Int) async {
        guard new > 0 else { failure = "The limit must be a positive message count."; return }
        let r = await capture(commandemPath, ["prefs", ChatCarryOverVocab.limitKey, String(new)], 12)
        guard r.ok else { failure = "Could not save the size limit. Your choice was not applied; try again."; return }
        failure = nil
        adopt(limit: new)
    }

    private func adopt(mode new: ChatCarryOverMode) {
        mode = new
        defaults.set(new.rawValue, forKey: Self.modeDefaultsKey)
    }

    private func adopt(limit new: Int) {
        limit = new
        defaults.set(new, forKey: Self.limitDefaultsKey)
    }
}

@MainActor
struct ChatCarryOverSettings: View {
    let commandemPath: String?
    @StateObject private var model: ChatCarryOverSettingsModel
    @State private var limitText = ""

    init(commandemPath: String?) {
        self.commandemPath = commandemPath
        _model = StateObject(wrappedValue: ChatCarryOverSettingsModel(commandemPath: commandemPath))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Picker("When a chat's account changes", selection: Binding(
                get: { model.mode },
                set: { new in Task { await model.setMode(new) } })) {
                ForEach(ChatCarryOverMode.allCases, id: \.self) { Text($0.label).tag($0) }
            }
            .accessibilityIdentifier("settings.chat.carryOverMode")
            Text(model.mode.detail)
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Text("Size limit (messages)")
                TextField("", text: $limitText)
                    .frame(width: 80)
                    .multilineTextAlignment(.trailing)
                    .accessibilityIdentifier("settings.chat.carryOverLimit")
                    .onSubmit { commitLimit() }
                Button("Save") { commitLimit() }
                    .disabled(Int(limitText) == nil || Int(limitText) == model.limit)
            }
            .disabled(model.mode != .carryOver)
            Text("Above this many messages a carried session continues from its last summary instead of its full history. Default \(ChatCarryOverVocab.defaultLimit).")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let f = model.failure {
                Text(f).font(.caption).foregroundStyle(.red)
            }
        }
        .onAppear {
            model.updateCommandemPath(commandemPath)
            limitText = String(model.limit)
            Task { await model.refresh(); limitText = String(model.limit) }
        }
        .onChange(of: commandemPath) { model.updateCommandemPath($0) }
    }

    private func commitLimit() {
        guard let n = Int(limitText) else { return }
        Task { await model.setLimit(n); limitText = String(model.limit) }
    }
}
