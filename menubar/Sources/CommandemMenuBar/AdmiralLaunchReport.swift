import SwiftUI

struct AdmiralLaunchReport: Equatable {
    enum Outcome: Equatable {
        case online(restored: Int, expected: Int)
        case unavailable(AdmiralBootstrap.Unavailability)
    }

    let outcome: Outcome
    var pendingWakes: Int? = nil
    var ownerSteps: Int? = nil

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
        return "@\(AdmiralBranding.name) Relaunch complete. \(greeting) Pending Lookout wakes: \(count(pendingWakes)). Owner steps: \(count(ownerSteps))."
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

    func show(_ report: AdmiralLaunchReport) {
        guard TestPrefsOverride.defaults.object(forKey: AdmiralLaunchReport.bubblePreference) as? Bool ?? true
        else { return }
        bubble = report
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(7))
            guard let self, self.bubble == report else { return }
            self.bubble = nil
        }
    }
}

struct AdmiralLaunchBubble: View {
    let report: AdmiralLaunchReport
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            Text(report.greeting)
                .font(.caption)
                .lineLimit(2)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("admiral.launch-greeting")
        .help("Open Admiral")
    }
}
