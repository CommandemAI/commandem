import Foundation

/// Copy and bookkeeping for approval notifications and the Inbox's expired rows.
/// Pure (strings in, values out) so tests never need a notification center.
enum ApprovalAttention {
    /// The command preview a notification may carry: first line only, bounded.
    static let previewLimit = 80

    /// One single-line preview of at most `previewLimit` characters, or nil when
    /// there is nothing worth showing.
    static func boundedPreview(_ raw: String, limit: Int = previewLimit) -> String? {
        let firstLine = raw.split(whereSeparator: \.isNewline).first.map(String.init) ?? ""
        let collapsed = firstLine.split(whereSeparator: { $0 == " " || $0 == "\t" }).joined(separator: " ")
        guard !collapsed.isEmpty else { return nil }
        if collapsed.count <= limit { return collapsed }
        return String(collapsed.prefix(max(1, limit - 1))) + "\u{2026}"
    }

    /// Notification copy for one pending approval. The preview rides along only
    /// for a standard-privacy chat; an incognito or strict chat gets no preview.
    static func copy(for item: ApprovalItem, privacy: PrivacyMode) -> (title: String, body: String) {
        if item.kind == "cap" {
            return ("Touch ID needed \u{B7} \(item.project)",
                    "CapBroker is waiting for a fingerprint on this Mac.")
        }
        let title = "Approval needed \u{B7} \(item.project)"
        var body = "\(item.tool) is waiting for your decision."
        if privacy == .standard, let preview = boundedPreview(item.preview) {
            body = "\(item.tool): \(preview)"
        }
        return (title, body)
    }

    /// Where a notification or Inbox tap goes: the project's chat tab, where the
    /// pending card is pinned above the composer.
    static func chatRoute(project: String) -> NotificationDestination.Route {
        project.isEmpty ? .none : .projectTab(project, .chat)
    }

    /// Shown instead of the body while the screen is locked and the owner has
    /// previews hidden (UNNotificationCategory.hiddenPreviewsBodyPlaceholder).
    static let lockedPlaceholder = "An approval is waiting for you."
    static let category = "commandem.approval-needed"

    /// The timeout line the Go proxy posts into the chat when a card goes
    /// unanswered ("Waited 5 minutes for your answer. The request did not run...").
    /// Returns the wait ("5 minutes") or nil for any other text.
    static func waitedDuration(inChatLine text: String) -> String? {
        let prefix = "Waited "
        let marker = " for your answer."
        guard text.hasPrefix(prefix), text.contains("The request did not run"),
              let end = text.range(of: marker) else { return nil }
        let waited = String(text[text.index(text.startIndex, offsetBy: prefix.count)..<end.lowerBound])
        return waited.isEmpty || waited.count > 24 ? nil : waited
    }
}

/// A request that waited for an answer, expired, and never ran. Content-free:
/// the timeout line names no command, so neither does this.
struct ExpiredApproval: Identifiable, Equatable {
    let id: String
    let project: String
    let waited: String
    let at: Date

    var summary: String { "Waited \(waited) for your answer; not run" }
}

/// Recent expired approvals for the Inbox. In memory, bounded, newest first.
@MainActor
final class ExpiredApprovalLedger: ObservableObject {
    static let shared = ExpiredApprovalLedger()
    static let capacity = 20
    @Published private(set) var items: [ExpiredApproval] = []

    /// Records one expired request. The id dedupes a repeated delivery of the same line.
    @discardableResult
    func record(project: String, waited: String, at: Date = Date(), id: String? = nil) -> Bool {
        let key = id ?? "\(project)|\(waited)|\(Int(at.timeIntervalSince1970))"
        guard !items.contains(where: { $0.id == key }) else { return false }
        items.insert(ExpiredApproval(id: key, project: project, waited: waited, at: at), at: 0)
        if items.count > Self.capacity { items.removeLast(items.count - Self.capacity) }
        return true
    }

    func dismiss(_ id: String) { items.removeAll { $0.id == id } }
    func removeAll() { items = [] }
}
