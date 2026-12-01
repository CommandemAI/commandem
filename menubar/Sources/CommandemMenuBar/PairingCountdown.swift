import AppKit
import SwiftUI

// Owner request (2026-10-13), right after pairing an iPhone: "maybe we should
// make the pairing timer more generous like 5 minutes and at least indicate
// visually when it needs to be refreshed... or just refresh automatically if
// that page is open." The Go TTL bump to 5 min is pair.go's pairingCodeTTL;
// this file is the Swift-side "indicate + auto-refresh" half.
//
// PairingCountdownPolicy is the PURE decision core: no timers, no
// subprocess calls, no SwiftUI state. It owns exactly four questions --
// what phase is the pairing code in right now, what text describes it,
// whether an automatic re-arm is due, and whether the auto-refresh cap has
// been reached -- so PairingCountdownView (the ticking leaf) and
// PairingSection/ConnectPhonePanel (the panes that own the actual
// subprocess calls) can both be thin callers of the same tested logic.
enum PairingCountdownPolicy {
    /// Caps automatic re-arming so a forgotten-open panel doesn't poll/arm
    /// forever: 6 refreshes x the 5-minute TTL (cmd/commandem/pair.go's
    /// pairingCodeTTL) is ~30 minutes of unattended coverage before asking
    /// the owner to generate a new code by hand.
    static let maxAutoRefreshes = 6

    /// State is everything the policy needs about ONE pairing session
    /// (across possibly several auto-rearms) to decide the current phase.
    /// baselineDeviceNames is captured ONCE, when the session starts (the
    /// first manual arm) -- not reset on every auto-rearm -- so "a NEW
    /// device appeared" means "appeared since I opened this panel", not
    /// "appeared since the last refresh".
    struct State: Equatable {
        var expiresAt: Date
        var autoRefreshCount: Int
        var baselineDeviceNames: Set<String>

        static func initial(expiresAt: Date, currentDeviceNames: [String]) -> State {
            State(expiresAt: expiresAt, autoRefreshCount: 0, baselineDeviceNames: Set(currentDeviceNames))
        }

        /// afterAutoRearm advances to a freshly-armed code without resetting
        /// the baseline or the cap counter -- it's one more refresh spent.
        func afterAutoRearm(expiresAt: Date) -> State {
            State(expiresAt: expiresAt, autoRefreshCount: autoRefreshCount + 1, baselineDeviceNames: baselineDeviceNames)
        }
    }

    enum Phase: Equatable {
        /// A live, unexpired code. secondsRemaining is always >= 1 here;
        /// 0 or less is `.expired`/`.capReached` instead.
        case active(secondsRemaining: Int)
        /// Expired, and still under the auto-refresh cap: the caller should
        /// arm a fresh code.
        case expired
        /// Expired, auto-refresh cap reached: the caller should show a
        /// manual "Generate new code" action instead of refreshing again.
        case capReached
        /// A device not present in baselineDeviceNames showed up. This
        /// outranks everything else -- once a device has paired, further
        /// countdown/refresh activity is moot.
        case paired(deviceName: String)
    }

    /// phase computes what should be shown/done right now. currentDeviceNames
    /// is the latest poll of `pair --list`; pass whatever is on hand (even a
    /// stale or empty list on a failed poll -- a failed poll just means no
    /// new name will be noticed on this tick, never a false positive).
    static func phase(for state: State, now: Date, currentDeviceNames: [String]) -> Phase {
        if let newName = currentDeviceNames.first(where: { !state.baselineDeviceNames.contains($0) }) {
            return .paired(deviceName: newName)
        }
        let remaining = secondsRemaining(expiresAt: state.expiresAt, now: now)
        if remaining > 0 { return .active(secondsRemaining: remaining) }
        if state.autoRefreshCount >= maxAutoRefreshes { return .capReached }
        return .expired
    }

    static func secondsRemaining(expiresAt: Date, now: Date) -> Int {
        let remaining = expiresAt.timeIntervalSince(now)
        guard remaining.isFinite, remaining > 0 else { return 0 }
        guard remaining < Double(Int.max) else { return Int.max }
        return Int(remaining.rounded(.up))
    }

    /// shouldAutoRearm is true exactly on `.expired` -- `.capReached` means
    /// stop trying, `.paired` means the job is done, and `.active` means
    /// there's nothing to do yet.
    static func shouldAutoRearm(_ phase: Phase) -> Bool {
        phase == .expired
    }

    /// formattedRemaining renders a seconds count as "Expires in M:SS".
    static func formattedRemaining(_ seconds: Int) -> String {
        let seconds = max(0, seconds)
        return "Expires in \(seconds / 60):\(String(format: "%02d", seconds % 60))"
    }

    /// statusText is the one-line human description of a phase, used by the
    /// countdown leaf (and asserted directly by tests, since it's the
    /// visible contract).
    static func statusText(for phase: Phase) -> String {
        switch phase {
        case .active(let secondsRemaining):
            return formattedRemaining(secondsRemaining)
        case .expired:
            return "Refreshing the code…"
        case .capReached:
            return "Code expired. Generate a new code to keep pairing."
        case .paired(let deviceName):
            return "Paired \(deviceName)."
        }
    }
}

/// PairingCountdownView is the ticking leaf for the pairing-code block: the
/// QR (dimmed once the code is no longer active), the countdown/expired/
/// cap-reached/paired text, and the "Generate new code" button once the cap
/// is hit. It owns its OWN per-second clock (a .task loop, not
/// TimelineView(.periodic) -- this project measured that native per-second
/// painting can stall in some hosts, which is why ChatElapsedClock already
/// uses an explicit-state .task loop instead; this view follows the same,
/// validated pattern) so PairingSection/ConnectPhonePanel never re-render on
/// the clock: CLAUDE.md's render-performance doctrine puts hot/ticking state
/// in a tiny leaf view, never in the pane body. The loop is .task-bound, so
/// it dies the moment this view leaves the hierarchy.
///
/// Side effects (arming a fresh code, reporting a pairing success) are NOT
/// performed here -- this view only detects the phase TRANSITION and calls
/// back into the pane, which owns every subprocess call. That keeps this
/// leaf a pure renderer of PairingCountdownPolicy plus two edge-triggered
/// callbacks, never a second copy of the decision logic.
struct PairingCountdownView: View {
    @Environment(\.renderContext) private var renderContext
    let state: PairingCountdownPolicy.State
    let deviceNames: [String]
    let qrImage: NSImage?
    /// Called at most once per expiry (reset whenever `state` itself
    /// changes, i.e. on every rearm) while the policy says a refresh is due.
    let onAutoRearmDue: () async -> Void
    /// Called at most once, the first tick a new device is observed.
    let onPaired: (String) -> Void
    /// Manual escape hatch once the auto-refresh cap is reached.
    let onGenerateNewCode: () -> Void

    @State private var phase: PairingCountdownPolicy.Phase

    // A plain `= .expired` default would flash the wrong text on first
    // paint (and before this view's .task gets a chance to run, which could
    // be after a snapshot capture) whenever a fresh, unexpired code is
    // actually active. Compute the real phase synchronously at construction
    // instead -- the same fix ChatElapsedClock applies by computing its
    // initial text directly in `body`. This only seeds @State's FIRST
    // mount: a later reconstruction with new `state`/`deviceNames` (e.g.
    // after a rearm) is corrected by the restarted .task's first tick
    // instead, same as ChatElapsedClock's `.task(id:)` restart.
    init(state: PairingCountdownPolicy.State, deviceNames: [String], qrImage: NSImage?,
         onAutoRearmDue: @escaping () async -> Void, onPaired: @escaping (String) -> Void,
         onGenerateNewCode: @escaping () -> Void) {
        self.state = state
        self.deviceNames = deviceNames
        self.qrImage = qrImage
        self.onAutoRearmDue = onAutoRearmDue
        self.onPaired = onPaired
        self.onGenerateNewCode = onGenerateNewCode
        _phase = State(initialValue: PairingCountdownPolicy.phase(for: state, now: Date(), currentDeviceNames: deviceNames))
    }

    var body: some View {
        let _ = RenderWatch.tick("PairingCountdownView", context: renderContext)
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 16) {
                VStack(alignment: .leading, spacing: 4) {
                    statusLabel
                    if case .capReached = phase {
                        Button("Generate new code") { onGenerateNewCode() }
                            .buttonStyle(.bordered).controlSize(.small)
                    }
                }
                if let qrImage {
                    Image(nsImage: qrImage)
                        .interpolation(.none)
                        .resizable()
                        .frame(width: 132, height: 132)
                        .background(Color.white)
                        .cornerRadius(6)
                        .overlay(RoundedRectangle(cornerRadius: 6).stroke(.quaternary))
                        .opacity(qrOpacity)
                }
            }
        }
        .task(id: TaskKey(state: state, deviceNames: deviceNames)) {
            var requestedRearm = false
            var reportedPaired = false
            func tick(now: Date) async {
                let next = PairingCountdownPolicy.phase(for: state, now: now, currentDeviceNames: deviceNames)
                if phase != next { phase = next }
                switch next {
                case .expired:
                    if !requestedRearm {
                        requestedRearm = true
                        await onAutoRearmDue()
                    }
                case .paired(let name):
                    if !reportedPaired {
                        reportedPaired = true
                        onPaired(name)
                    }
                default:
                    break
                }
            }
            await tick(now: Date())
            while !Task.isCancelled {
                do {
                    try await Task.sleep(nanoseconds: 1_000_000_000)
                } catch {
                    return
                }
                guard !Task.isCancelled else { return }
                await tick(now: Date())
            }
        }
    }

    private var qrOpacity: Double {
        if case .active = phase { return 1.0 }
        return 0.25
    }

    @ViewBuilder
    private var statusLabel: some View {
        switch phase {
        case .active:
            Text(PairingCountdownPolicy.statusText(for: phase))
                .font(.caption2).foregroundStyle(.secondary)
        case .expired:
            Text(PairingCountdownPolicy.statusText(for: phase))
                .font(.caption2).foregroundStyle(.secondary)
        case .capReached:
            Text(PairingCountdownPolicy.statusText(for: phase))
                .font(.caption2.weight(.medium)).foregroundStyle(StatusPalette.warn)
        case .paired:
            Text(PairingCountdownPolicy.statusText(for: phase))
                .font(.caption2.weight(.semibold)).foregroundStyle(StatusPalette.good)
        }
    }

    private struct TaskKey: Equatable {
        let state: PairingCountdownPolicy.State
        let deviceNames: [String]
    }
}
