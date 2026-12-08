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
    /// Touch ID approvals are exact-command, one-use and need the fingerprint
    /// sheet, so they carry no Allow/Deny buttons (open the card instead).
    static let capCategory = "commandem.approval-needed-cap"
    static let allowAction = "commandem.approval.allow"
    static let denyAction = "commandem.approval.deny"
    /// A blocked-command notification is a denial that already happened, so it
    /// has no approval id to answer. Its one action writes the same allow rule
    /// the Notifications pane's "Allow here" button writes.
    static let blockedCategory = "commandem.blocked"
    static let blockedAllowAction = "commandem.blocked.allow"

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

/// A request that waited for an answer, expired, and never ran. The preview is
/// the Go gate's redacted 80-character first line, absent for incognito.
struct ExpiredApproval: Identifiable, Equatable, Codable {
    let id: String
    let project: String
    let waited: String
    let at: Date
    /// The chat tab's identity (navigation hint only). Optional: older rows lack it.
    var preferenceKey: String? = nil
    var preview: String? = nil

    var summary: String {
        let base = "Waited \(waited) for your answer; not run"
        guard let preview, !preview.isEmpty else { return base }
        return base + ": " + preview
    }
}

extension ApprovalAttention {
    /// The preview an expired row may keep: only for a standard-privacy chat,
    /// re-bounded here so a stored row never exceeds the notification limit.
    static func expiredPreview(_ toolInput: String?, privacy: PrivacyMode) -> String? {
        guard privacy == .standard, let toolInput else { return nil }
        return boundedPreview(toolInput)
    }
}

/// Resolves a preference_key to a local tab id, only inside one project's own
/// pane. A key from another project, or for a closed tab, resolves to nil and
/// the caller falls back to the project's chat.
enum ChatTabRouting {
    static func localTabID(preferenceKey: String?, namespaces: [(id: Int, namespace: String)]) -> Int? {
        guard let key = preferenceKey, !key.isEmpty else { return nil }
        return namespaces.first { Data($0.namespace.utf8) == Data(key.utf8) }?.id
    }

    /// Selects the exact chat tab of `project` when `preferenceKey` still names
    /// one of its open chat tabs; always lands on the project's chat otherwise.
    /// Returns whether the exact tab was found and selected.
    @MainActor @discardableResult
    static func open(project: String, preferenceKey: String?, model: CommandemModel?) -> Bool {
        guard let model else { return false }
        NotificationRouteApplier.apply(ApprovalAttention.chatRoute(project: project), model: model)
        guard model.projects.contains(where: { $0.name == project }) else { return false }
        let pane = ChatRegistry.shared.viewState(for: project).prefKey
        let state = ChatTabStore.state(for: pane)
        let spaces = state.ids.filter { id in !(state.fileTabs ?? []).contains { $0.id == id } }.map {
            (id: $0, namespace: ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: pane))
        }
        if let id = localTabID(preferenceKey: preferenceKey, namespaces: spaces) {
            ChatTabStore.select(id, in: pane)
            return true
        }
        return false
    }
}

/// Recent expired approvals for the Inbox. Newest first, bounded by count and
/// bytes, persisted atomically in the support directory so a relaunch keeps
/// them. Written only when a row is recorded or dismissed, never per message.
@MainActor
final class ExpiredApprovalLedger: ObservableObject {
    static let shared = ExpiredApprovalLedger(
        fileURL: CommandemSupportDir.resolved.appendingPathComponent("expired-approvals.json"))
    static let capacity = 20
    static let maxBytes = 16 * 1024
    static let schema = 1
    @Published private(set) var items: [ExpiredApproval] = []
    /// nil keeps the ledger in memory only (snapshots, tests that do not persist).
    var fileURL: URL?

    private struct Disk: Codable { var v: Int; var items: [ExpiredApproval] }

    init(fileURL: URL? = nil) {
        self.fileURL = fileURL
        load()
    }

    /// Records one expired request. The confirm id dedupes a repeated delivery.
    @discardableResult
    func record(project: String, waited: String, at: Date = Date(), id: String? = nil,
                preferenceKey: String? = nil, preview: String? = nil) -> Bool {
        let key = id ?? "\(project)|\(waited)|\(Int(at.timeIntervalSince1970))"
        guard !items.contains(where: { $0.id == key }) else { return false }
        items.insert(ExpiredApproval(id: key, project: project, waited: waited, at: at,
                                     preferenceKey: preferenceKey, preview: preview), at: 0)
        trim()
        save()
        return true
    }

    func dismiss(_ id: String) { items.removeAll { $0.id == id }; save() }
    func removeAll() { items = []; save() }

    private func encoded() -> Data? {
        let enc = JSONEncoder()
        enc.dateEncodingStrategy = .secondsSince1970
        return try? enc.encode(Disk(v: Self.schema, items: items))
    }

    /// Oldest drop first until both the count and the byte cap hold.
    private func trim() {
        if items.count > Self.capacity { items.removeLast(items.count - Self.capacity) }
        while items.count > 1, (encoded()?.count ?? 0) > Self.maxBytes { items.removeLast() }
    }

    private func load() {
        guard let url = fileURL, let data = try? Data(contentsOf: url) else { return }
        let dec = JSONDecoder()
        dec.dateDecodingStrategy = .secondsSince1970
        guard let disk = try? dec.decode(Disk.self, from: data) else {
            // Corrupt: quarantine, read as empty, never overwrite in place.
            try? FileManager.default.removeItem(at: url.appendingPathExtension("corrupt"))
            try? FileManager.default.moveItem(at: url, to: url.appendingPathExtension("corrupt"))
            return
        }
        // A newer schema is left alone: items load, but this writer must not rewrite it.
        if disk.v > Self.schema { fileURL = nil }
        items = disk.items
        trim()
    }

    private func save() {
        guard let url = fileURL, let data = encoded() else { return }
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(),
                                                 withIntermediateDirectories: true)
        try? data.write(to: url, options: [.atomic])
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
}

/// Allow and Deny from a notification. The decision goes through the same
/// `approve-tool` verb the in-app card uses (`CommandemDispatch.approveToolArgs`),
/// so owner deny rules, the floor and the audit apply unchanged. "Allow always"
/// is not offered here: its scope choice needs the card.
enum ApprovalNotificationAnswer {
    enum Outcome: Equatable {
        case answered(allow: Bool)
        /// The card expired or was answered elsewhere: nothing was decided here.
        case alreadyHandled
        case failed(String, category: FailureCategory = .command)
    }

    enum FailureCategory: String {
        case launch = "approval_launch_failed"
        case command = "approval_command_failed"
    }

    struct Decision: Equatable {
        let id: String
        let allow: Bool
    }

    /// Maps a notification action to a decision, or nil for any other action
    /// (default tap, dismiss) or a payload with no approval reference.
    static func decision(actionIdentifier: String, info: [AnyHashable: Any]) -> Decision? {
        let allow: Bool
        switch actionIdentifier {
        case ApprovalAttention.allowAction: allow = true
        case ApprovalAttention.denyAction: allow = false
        default: return nil
        }
        guard (info["commandem_kind"] as? String) == NotifKind.approval.rawValue,
              let id = info["reference"] as? String, !id.isEmpty else { return nil }
        return Decision(id: id, allow: allow)
    }

    /// The Go verb exits 1 with "no pending approval ... (already answered or
    /// expired)" when the card is gone; that is a no-op, not a failure.
    static func classify(ok: Bool, text: String, allow: Bool) -> Outcome {
        if ok { return .answered(allow: allow) }
        if text.contains("no pending approval") { return .alreadyHandled }
        return .failed(text.isEmpty ? "the answer was not delivered" : text)
    }

    /// Retry only when process admission failed. An exited CLI may already
    /// have reached the gate, even if its acknowledgement did not return.
    static func answer(
        _ decision: Decision,
        resolve: () -> String? = { CommandemExec.commandemBinaryPath() },
        execute: (String?, [String]) async -> CommandemExec.Result = { binary, args in
            await CommandemExec.capture(commandemPath: binary, args)
        }
    ) async -> Outcome {
        let args = CommandemDispatch.approveToolArgs(id: decision.id, allow: decision.allow,
                                                    source: "notification")
        var result = await execute(resolve(), args)
        if result.didNotStart {
            result = await execute(resolve(), args)
        }
        if result.didNotStart {
            return .failed("The approval command could not start.", category: .launch)
        }
        return classify(ok: result.ok, text: result.combined, allow: decision.allow)
    }

    static let handledTitle = "Already handled"
    static let handledBody = "That approval was already answered or expired."
}
