import SwiftUI

struct AdmiralLaunchReport: Equatable {
    enum Outcome: Equatable {
        case online(restored: Int, expected: Int)
        case unavailable(AdmiralBootstrap.Unavailability)
    }

    let outcome: Outcome
    var pendingWakes: Int? = nil
    var ownerSteps: Int? = nil
    /// Lane invariant violations from this launch's diff (instrument); named in the wake note, capped.
    var laneProblems: [LaneInvariant.Violation] = []

    var greeting: String {
        switch outcome {
        case .online(let restored, let expected):
            guard expected > 0 else { return "Admiral online." }
            let needsAttention = expected - restored
            let base = "Admiral online. \(restored) of \(expected) lanes back"
            if needsAttention == 1 { return base + ", 1 needs you." }
            return needsAttention > 1 ? base + ", \(needsAttention) need you." : base + "."
        case .unavailable(let reason):
            switch reason {
            case .quota: return "Admiral unavailable: usage limit reached. Check the reset in Admiral."
            case .signInRequired: return "Admiral unavailable: sign-in required. Sign in from Settings."
            case .sessionOwned: return "Admiral unavailable: the session is open elsewhere. Go to the owning tab."
            case .exited: return "Admiral unavailable: the chat exited. Open Admiral to retry."
            case .readinessTimeout: return "Admiral unavailable: the chat did not become ready. Open Admiral to retry."
            case .crashLoop: return "Admiral unavailable: the chat repeatedly exited. Open Admiral to retry."
            }
        }
    }

    func wake(interrupted: Bool) -> String {
        let count: (Int?) -> String = { value in value.map(String.init) ?? "unknown" }
        let named = LaneInvariant.namedList(laneProblems)
        let lanes = named.isEmpty ? "" : " Lanes that need you: \(named)"
        return "@\(AdmiralBranding.name) Relaunch complete. \(greeting)\(lanes) Pending Lookout wakes: \(count(pendingWakes)). Owner steps: \(count(ownerSteps))."
            + (interrupted ? " Continue where you left off." : "")
    }

    static let bubblePreference = "commandem.showAdmiralLaunchGreeting"
}

/// Each recovery instance publishes one launch report. Only the live app
/// instance uses the shared presentation store.
@MainActor
final class AdmiralLaunchGreetingStore: ObservableObject {
    static let shared = AdmiralLaunchGreetingStore()
    @Published private(set) var bubble: AdmiralLaunchReport?
    /// How long the bubble stays up. nil keeps it until dismissed (the live
    /// snapshot pins it past the normal 7 s to measure it).
    var visibleFor: Duration? = .seconds(7)

    func show(_ report: AdmiralLaunchReport) {
        guard TestPrefsOverride.defaults.object(forKey: AdmiralLaunchReport.bubblePreference) as? Bool ?? true
        else { return }
        bubble = report
        guard let visibleFor else { return }
        Task { [weak self] in
            try? await Task.sleep(for: visibleFor)
            guard let self, self.bubble == report else { return }
            self.bubble = nil
        }
    }

    func dismiss() { bubble = nil }
}

/// The launch greeting. It is shown in a popover anchored to the Admiral
/// icon (the arrow is its tail), so it never competes for titlebar width:
/// inside the titlebar HStack with only vertical fixedSize it was squeezed to
/// about zero width and the owner saw nothing (beta bug, 2026-12-06).
struct AdmiralLaunchBubble: View {
    let report: AdmiralLaunchReport
    let open: () -> Void

    static let width: CGFloat = 280
#if DEBUG
    /// Red control for the live snapshot and the unit test: forces the old
    /// zero-width failure. COMMANDEM_LIVE_SNAPSHOT_PLANT=greeting-zero-width.
    static var plantZeroWidth = ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT_PLANT"] == "greeting-zero-width"
    /// Last laid-out frames in global coordinates, for the live check.
    static var measuredBubble: CGRect = .zero
    static var measuredText: CGRect = .zero
    static var effectiveWidth: CGFloat { plantZeroWidth ? 0 : width }
#else
    static var effectiveWidth: CGFloat { width }
#endif

    var body: some View {
        Button(action: open) {
            Text(report.greeting)
                .font(.callout)
                .lineLimit(3)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
#if DEBUG
                .background(GeometryReader { g in
                    Color.clear.onAppear { Self.measuredText = g.frame(in: .global) }
                        .onChange(of: g.size) { _, _ in Self.measuredText = g.frame(in: .global) }
                })
#endif
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .frame(width: Self.effectiveWidth)
                .clipped()
#if DEBUG
                .background(GeometryReader { g in
                    Color.clear.onAppear { Self.measuredBubble = g.frame(in: .global) }
                        .onChange(of: g.size) { _, _ in Self.measuredBubble = g.frame(in: .global) }
                })
#endif
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("admiral.launch-greeting")
        .help("Open Admiral")
    }
}
