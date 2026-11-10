import Foundation

/// Composer input history is independent of the painted transcript window.
/// Only an explicit recall action reads older pages; it never starts a provider turn.
@MainActor
final class ComposerRecallHistory {
    struct Entry: Identifiable, Equatable {
        let id: String
        let text: String
        let rewindBeforeIndex: Int?
    }

    typealias Reader = (HistoryPageFetch.Input) async -> HistoryPageFetch.Fetched

    private struct Binding: Equatable {
        let scope: HistoryPageStore.Scope
        let representation: String
        let initialCursor: String?
        let hasMore: Bool
        let limitation: String?
    }

    private let reader: Reader
    private var binding: Binding?
    private var generation: UInt64 = 0
    private var activeRead: UUID?
    private var cursor: String?
    private var older: [Entry] = [] // oldest first; only complete user bodies
    private var retainedBodyBytes = 0
    private var currentIdentities = Set<String>()
    private var retentionLimited = false
    private(set) var status: String?

    init(reader: @escaping Reader = { await HistoryPageFetch.read($0) }) {
        self.reader = reader
    }

    func bind(scope: HistoryPageStore.Scope, metadata: ChatHistoryPageMetadata) {
        guard ["codex", "claude"].contains(scope.provider),
              let validated = try? metadata.validated(account: scope.account, session: scope.session, provider: scope.provider) else {
            retire()
            status = "Saved input history is unavailable for this session."
            return
        }
        let next = Binding(scope: scope, representation: metadata.representation,
            initialCursor: validated.nextCursor, hasMore: validated.hasMore,
            limitation: validated.limitation)
        guard binding != next else { return }
        retire()
        binding = next
        cursor = validated.nextCursor
        if validated.hasMore && cursor == nil {
            status = "The saved history source cannot provide older inputs."
        }
    }

    func retire() {
        generation &+= 1
        binding = nil
        activeRead = nil
        cursor = nil
        older = []
        retainedBodyBytes = 0
        currentIdentities = []
        retentionLimited = false
        status = nil
    }

    /// Ordinary current messages retain their existing 1-based user ordinal.
    /// A paged tail cannot establish a full-session ordinal, even for a later
    /// live input. All entries in that bound scope therefore recall as new input.
    func entries(messages: [CommandemChat.ChatMessage]) -> [Entry] {
        let pagedSource = binding != nil || messages.contains { !$0.sourceID.isEmpty }
        var current: [Entry] = []
        var seen = Set<String>()
        var ordinal = 0
        var skippedPreview = false
        for message in messages where message.role == "user" {
            ordinal += 1
            let id = message.sourceID.isEmpty ? message.id.uuidString : message.sourceID
            guard seen.insert(id).inserted else { continue }
            guard !message.messageBodyTruncated else { skippedPreview = true; continue }
            current.append(Entry(id: id, text: message.text,
                rewindBeforeIndex: pagedSource ? nil : ordinal))
        }
        currentIdentities = seen
        if skippedPreview && status == nil {
            status = "Truncated saved inputs cannot be recalled."
        }
        return older.filter { !seen.contains($0.id) } + current
    }

    /// Returns true only when at least one new complete older user input was
    /// retained. No-user pages still advance the cursor for the next Up action.
    func loadOlder(executable: String, scope: HistoryPageStore.Scope,
                   representation: String) async -> Bool {
        guard !Task.isCancelled, activeRead == nil,
              let bound = binding, bound.scope == scope,
              bound.representation == representation else { return false }
        guard !retentionLimited else {
            status = "Saved input recall reached its 200-input or 512 KiB limit."
            return false
        }
        guard cursor != nil else {
            status = bound.limitation ?? "No older saved input is available."
            return false
        }
        let action = UUID()
        let requestGeneration = generation
        activeRead = action
        defer { if activeRead == action { activeRead = nil } }

        for _ in 0..<8 {
            guard !Task.isCancelled, generation == requestGeneration,
                  binding == bound, activeRead == action, let before = cursor else { return false }
            let request = HistoryPageStore.Request(id: UUID(), scope: scope,
                storeGeneration: requestGeneration, before: before)
            let input = HistoryPageFetch.Input(executable: executable, request: request,
                representation: representation, limit: 120)
            guard input.valid else {
                status = "The saved input history request is unavailable."
                return false
            }
            let fetched = await reader(input)
            // Neither a cancelled task nor a superseded session may publish
            // entries, cursor progress, or a failure into the current binding.
            guard !Task.isCancelled, !fetched.originCancelled,
                  generation == requestGeneration, binding == bound, activeRead == action,
                  cursor == before else { return false }
            guard fetched.input.request == request, fetched.input.executable == executable,
                  fetched.input.representation == representation, fetched.input.limit == input.limit,
                  fetched.capture.closed, fetched.capture.failure == nil,
                  !fetched.decodeRejected, let decoded = fetched.decoded else {
                status = "The local history reader did not return a complete input page."
                return false
            }
            switch decoded {
            case .serverError:
                status = "Saved input history is unavailable or changed. Reopen this session to reload it."
                return false
            case .page(let page):
                guard fetched.capture.exitCode == 0, page.representation == representation,
                      page.typedRows.count <= 120,
                      page.storePage.metadata.nextCursor != before else {
                    status = "The saved input page did not advance safely."
                    return false
                }
                let messages: [CommandemChat.ChatMessage]
                do { messages = try ChatHistoryRows.messages(page.typedRows, preserving: []) }
                catch {
                    status = "The saved input page contained unsupported records."
                    return false
                }
                var known = Set(older.map(\.id)).union(currentIdentities)
                var candidates: [Entry] = []
                var skippedPreview = false
                for message in messages where message.role == "user" {
                    guard !message.messageBodyTruncated else { skippedPreview = true; continue }
                    guard known.insert(message.sourceID).inserted else { continue }
                    candidates.append(Entry(id: message.sourceID, text: message.text, rewindBeforeIndex: nil))
                }
                // Retain the nearest older inputs first if a page reaches the
                // cache bound. Never silently skip into still older pages.
                var accepted: [Entry] = []
                var bytes = retainedBodyBytes
                for entry in candidates.reversed() {
                    let size = entry.text.utf8.count
                    guard older.count + accepted.count < 200, size <= 512 * 1024 - bytes else {
                        retentionLimited = true
                        break
                    }
                    accepted.append(entry)
                    bytes += size
                }
                older.insert(contentsOf: accepted.reversed(), at: 0)
                retainedBodyBytes = bytes
                cursor = page.storePage.metadata.nextCursor
                if retentionLimited {
                    status = "Saved input recall reached its 200-input or 512 KiB limit."
                } else if skippedPreview {
                    status = "Truncated saved inputs were skipped because previews cannot be recalled."
                } else {
                    status = page.storePage.metadata.limitation
                }
                if !accepted.isEmpty { return true }
                if retentionLimited { return false }
                if cursor == nil {
                    if status == nil { status = "No older saved input is available." }
                    return false
                }
            }
        }
        status = "No complete input found in eight history pages. Press Up again to keep looking."
        return false
    }
}
