import Foundation

struct LiveChatSessionIdentity: Hashable {
    private let provider: Data
    private let account: Data
    private let session: Data

    static func canonicalAccount(_ value: String) -> String {
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty || trimmed.lowercased() == "default" ? "default" : trimmed
    }

    init?(provider: String, account: String, session: String?) {
        guard let session, !session.isEmpty, session != "@latest", session != "latest" else { return nil }
        self.provider = Data(provider.utf8)
        self.account = Data(Self.canonicalAccount(account).utf8)
        self.session = Data(session.utf8)
    }
}

@MainActor
final class LiveChatSessionOwnership {
    private struct Entry {
        weak var chat: CommandemChat?
    }

    static let shared = LiveChatSessionOwnership()
    private var reservations: [LiveChatSessionIdentity: Entry] = [:]
    /// How many times reserve rebuilt the dictionary (a test hook: the rebuild
    /// belongs to the case where an owner is gone, not to every call).
    private(set) var pruneCount = 0

    func owner(of identity: LiveChatSessionIdentity) -> CommandemChat? {
        reservations[identity]?.chat
    }

    /// Returns the competing owner, or reserves synchronously for this chat.
    func reserve(_ identity: LiveChatSessionIdentity, for chat: CommandemChat) -> CommandemChat? {
        if let owner = owner(of: identity), owner !== chat { return owner }
        if reservations.contains(where: { $0.value.chat == nil }) {
            pruneCount += 1
            reservations = reservations.filter { $0.value.chat != nil }
        }
        reservations[identity] = Entry(chat: chat)
        return nil
    }

    func release(_ identity: LiveChatSessionIdentity, for chat: CommandemChat) {
        if owner(of: identity) === chat { reservations.removeValue(forKey: identity) }
    }
}
