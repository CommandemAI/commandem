import Foundation

// Pure owned-motion admission state. No timers, dispatch, AppKit or fetches.
struct HistoryScrollIntentGate {
    typealias Token = HistoryReadingWindow.Token
    typealias Direction = HistoryReadingWindow.Direction
    struct EndIntent {
        let id = UUID()
        let token: Token
        let owner: UUID
        let direction: Direction
    }
    private struct Motion { let token: Token; let owner: UUID }
    private var motion: Motion?
    private var initialAttempted = false
    private(set) var pendingEnd: EndIntent?

    mutating func observeMotion(token: Token, owner: UUID) {
        if motion == nil || motion?.owner != owner { initialAttempted = false }
        motion = Motion(token: token, owner: owner)
        pendingEnd = nil
    }
    mutating func claimInitial(_ direction: Direction) -> Bool {
        guard motion != nil, !initialAttempted else { return false }
        initialAttempted = true
        return true
    }
    // Consume a real series ONCE, even if native admission is currently busy.
    // A duplicate end with no new motion leaves the one queued receipt intact.
    mutating func observeEnd(token: Token, owner: UUID, direction: Direction?) -> EndIntent? {
        guard let ended = motion else { return nil }
        motion = nil; initialAttempted = false; pendingEnd = nil
        guard ended.token == token, ended.owner == owner, let direction else { return nil }
        let value = EndIntent(token: token, owner: owner, direction: direction)
        pendingEnd = value
        return value
    }
    mutating func consumeEnd(id: UUID) -> EndIntent? {
        guard let value = pendingEnd, value.id == id else { return nil }
        pendingEnd = nil
        return value
    }
    mutating func clearQueuedEnd() { pendingEnd = nil }
    mutating func invalidate() { motion = nil; initialAttempted = false; pendingEnd = nil }
    static func mayDeliver(_ value: EndIntent, token: Token?, owner: UUID,
                           nearRequestedThreshold: Bool) -> Bool {
        value.token == token && value.owner == owner && nearRequestedThreshold
    }
}
