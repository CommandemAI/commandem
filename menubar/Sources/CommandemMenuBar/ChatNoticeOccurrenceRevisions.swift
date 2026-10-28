/// Fixed-size, in-memory presentation identity. No text, UUID, clock or store.
/// A stamp is local to one CommandemChat instance; the adapter must also bind
/// the displayed action to that same installed chat/owner generation.
struct ChatNoticeOccurrenceRevisions: Equatable, Sendable {
    enum Kind: Int, CaseIterable, Hashable, Sendable {
        case flaggedTurn, lastError, restoredUnsent, pendingAnnounceNote
        case reconnect, quotaHold, rateLimit, interrupted
    }
    struct Stamp: Equatable, Hashable, Sendable {
        let kind: Kind
        let revision: UInt64
    }
    private struct Slot: Equatable, Sendable {
        var revision: UInt64 = 0
        var active = false
        var exhausted = false
    }
    private var slots = Array(repeating: Slot(), count: Kind.allCases.count)

    func current(_ kind: Kind) -> Stamp? {
        let slot = slots[kind.rawValue]
        guard slot.active, !slot.exhausted else { return nil }
        return Stamp(kind: kind, revision: slot.revision)
    }
    func identityExhausted(_ kind: Kind) -> Bool { slots[kind.rawValue].exhausted }

    /// Each nonempty publication replaces even equal content. Callers clear
    /// separately; repeated/late cleared state cannot resurrect a stamp.
    mutating func published(_ kind: Kind) {
        let index = kind.rawValue
        guard !slots[index].exhausted else { return }
        guard slots[index].revision < UInt64.max else {
            slots[index].active = false
            slots[index].exhausted = true
            return
        }
        slots[index].revision += 1
        slots[index].active = true
    }
    mutating func cleared(_ kind: Kind) {
        guard slots[kind.rawValue].active else { return }
        slots[kind.rawValue].active = false
    }
    /// Whole-episode identity changes only on explicit start/replacement.
    /// Enrichment, counts, attempts and countdown redraws never call this.
    mutating func beganEpisode(_ kind: Kind) { published(kind) }
}
