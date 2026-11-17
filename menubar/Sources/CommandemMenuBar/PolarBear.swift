import SwiftUI

// BearMood maps "what's happening in the app" to the sunglasses: a lens
// tint + an optional symbol drawn in the lenses.
enum BearMood: Equatable {
    case quiet
    case attention(Int)
    case waitingInput
    case approvals(Int)
    case working
    case offline
    case failed(Int) // one or more agent runs failed -> the robot worries
    case proud       // runs finished clean, nothing else pressing -> the robot is proud

    var symbol: String? {
        switch self {
        case .attention, .approvals, .failed: return "!"
        case .waitingInput: return "?"
        case .working: return "•"
        case .proud: return "✓"
        case .quiet, .offline: return nil
        }
    }

    var tint: Color {
        switch self {
        case .attention, .approvals: return .orange
        case .failed: return .red
        case .waitingInput: return .yellow
        case .working: return .blue
        case .proud: return .green
        case .quiet: return .black
        case .offline: return Color(white: 0.45)
        }
    }

    var label: String {
        switch self {
        case .quiet: return "All quiet"
        case .attention(let n): return "\(n) need\(n == 1 ? "s" : "") attention"
        case .waitingInput: return "Chat waiting for you"
        case .approvals(let n): return "\(n) approval\(n == 1 ? "" : "s") pending"
        case .working: return "Working"
        case .offline: return "Reconnecting…"
        case .failed(let n): return "\(n) run\(n == 1 ? "" : "s") failed"
        case .proud: return "Work done"
        }
    }

    var isQuiet: Bool { if case .quiet = self { return true }; return false }
}

// bearMood derives the single most-important mood from live model state, in
// standing priority order (approvals > waiting > fresh failure > working >
// attention > proud > quiet) -- subject to BearMoodDebouncer deciding whether
// "offline" is actually allowed to win right now (see below).
@MainActor
func bearMood(_ model: CommandemModel, now: Date = Date()) -> BearMood {
    BearMoodDebouncer.resolve(standing: standingBearMood(model, now: now),
                              connected: model.streamConnected,
                              disconnectedSince: model.streamDisconnectedAt,
                              now: now)
}

// moodContributors names WHICH project(s) are driving a non-quiet mood.
// Diagnostics only -- bearMood's priority chain (and the mood it returns)
// are completely unchanged by this; it is read by MoodLog so a future
// "the Dock icon looks stuck" report can be diagnosed from the log alone
// instead of guessed at again.
//
// Trigger: Mission m-7349efdf's own 2026-10-18 comment named the real open
// question after the generation-ownership fix (66fd3da3) shipped: "this
// does not yet establish... unresolved failed runs still outrank working
// by existing policy, and source logs lack current-process attribution."
// A `mood=failed(1)` line proves the COUNT changed (or didn't); it cannot
// tell a human whether that 1 is the SAME lingering run every time (a mood
// pinned by one never-cleared failure, which reads as "the icon stopped
// changing" even though the pipeline is working exactly as designed) or a
// genuinely different project each time. Returns every contributor;
// MoodLog.bodyObserved caps what it actually writes to 5 names so a large
// fleet-wide spike (e.g. this orchestration swarm) doesn't bloat the log.
@MainActor
func moodContributors(_ mood: BearMood, model: CommandemModel, now: Date = Date()) -> [String] {
    switch mood {
    case .failed:
        return model.projects.filter { BearMoodFailureFreshness.contains($0, now: now) }.map(\.name).sorted()
    case .approvals:
        return Set(model.pendingApprovals.map(\.project)).sorted()
    case .attention:
        return model.attentionProjects.map(\.name)
    case .waitingInput:
        return model.projects.filter(\.hasWaitingChat).map(\.name).sorted()
    case .quiet, .working, .offline, .proud:
        return []
    }
}

// standingBearMood is bearMood's connectivity-UNAWARE core: the mood every
// signal OTHER than "is the stream currently up" would pick. Split out so
// BearMoodDebouncer can decide WHEN `.offline` is allowed to override it,
// rather than offline short-circuiting everything else unconditionally --
// see BearMoodDebouncer's doc comment for why that was the bug.
/// Timestamp policy only: acknowledgment/snooze projection is a separate unit.
/// Reuse the existing Go timestamp and shared literal parser; never restamp an old
/// terminal phase from snapshot receipt time or a different activity event.
enum BearMoodFailureFreshness {
    static let window: TimeInterval = 10 * 60

    static func contains(_ project: CommandemProject, now: Date) -> Bool {
        guard project.agent?.phase == "failed",
              let raw = project.agent?.updatedAt,
              let stamp = SharedLiteralISO8601Dates.parse(raw) else { return false }
        let age = now.timeIntervalSince(stamp)
        return age >= 0 && age < window
    }
}

@MainActor
private func standingBearMood(_ model: CommandemModel, now: Date) -> BearMood {
    let appr = model.pendingApprovals.count
    if appr > 0 { return .approvals(appr) }
    if model.projects.contains(where: { $0.hasWaitingChat }) { return .waitingInput }
    let failed = model.projects.filter { BearMoodFailureFreshness.contains($0, now: now) }.count
    if failed > 0 { return .failed(failed) }
    if !model.activeProjects.isEmpty { return .working }
    let attn = model.attentionProjects.count
    if attn > 0 { return .attention(attn) }
    // A clean finished run keeps the existing proud behavior.
    if model.projects.contains(where: { $0.agent?.phase == "done" }) { return .proud }
    return .quiet
}

// BearMoodDebouncer decides whether a stream disconnect is allowed to
// override the standing mood RIGHT NOW, as a pure function of elapsed
// wall-clock time -- so the debounce itself is unit-testable without a
// live model, a running `commandem stream` subprocess, or a sleep in the
// test (see MascotMoodUpdateTests/BearMoodDebouncerTests).
//
// Trigger (owner report, 2026-10-14): the real, running app's
// mood_updates.log showed the tray/Dock face flapping between
// "Reconnecting..." (.offline) and "1 failed" roughly every 1-5 minutes --
// 30 logged `body-onchange` transitions.
// Evidence: that same log records each blip's actual duration -- between
// 1 and 12 seconds from a `mood=offline` line to the next real-mood line
// (e.g. "06:42:15Z mood=offline" -> "06:42:23Z mood=failed(1)", 8s;
// "06:48:24Z" -> "06:48:36Z", 12s) -- i.e. `commandem stream`'s own
// crash-loop/reconnect cycle (CommandemStream's 2s initial backoff,
// doubling to a 30s cap) resolves itself well within a glance.
// Mechanism: `bearMood` checked `!model.streamConnected` FIRST and
// unconditionally, so every one of those sub-13-second blips repainted the
// face -- a genuine, SwiftUI-observed MOOD change (not a repaint-
// coalescing issue: MascotDock's separate 3s minGap already coalesces the
// PAINT, but the `body-onchange` log lines prove the computed mood itself
// flapped, upstream of that coalescing).
// Fix: `.offline` only wins once the stream has been disconnected
// CONTINUOUSLY for `offlineDebounceSeconds` -- comfortably above the
// observed 12s maximum blip, so none of the logged flaps would have shown
// offline at all. A genuinely sustained outage still surfaces it the next
// time its leaf reevaluates (including the 15s off-render clock).
enum BearMoodDebouncer {
    static let offlineDebounceSeconds: TimeInterval = 15

    /// resolve returns `standing` unless the stream has been disconnected
    /// continuously for at least `offlineDebounceSeconds`, in which case
    /// `.offline` wins over whatever the standing mood would be.
    ///
    /// The pure policy has no timer. MenuBarLabel reevaluates it off render
    /// every 15s, so a silent sustained disconnect is eventually reflected
    /// without a project mutation. The established 15s threshold and absolute
    /// offline override (including approvals) are unchanged.
    static func resolve(standing: BearMood, connected: Bool,
                        disconnectedSince: Date?, now: Date = Date()) -> BearMood {
        guard !connected else { return standing }
        guard let since = disconnectedSince,
              now.timeIntervalSince(since) >= offlineDebounceSeconds else {
            return standing
        }
        return .offline
    }
}
