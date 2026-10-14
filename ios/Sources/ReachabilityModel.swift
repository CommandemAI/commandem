import SwiftUI

// ReachabilityModel is the app's honesty engine: it polls /api/health and
// exposes a truthful state so the UI never silently looks dead. It also stamps
// the last successful contact, so every stale view can label its own age
// ("updated 4m ago") instead of pretending the data is live.
@MainActor
final class ReachabilityModel: ObservableObject {
    @Published var state: Reachability = .unknown
    @Published var lastReachable: Date?

    private var task: Task<Void, Never>?

    // start polls on an interval while a view is on screen; stop tears it down.
    func start(_ api: CommandemAPI, every seconds: Double = 15) {
        task?.cancel()
        task = Task { [weak self] in
            while !Task.isCancelled {
                await self?.refresh(api)
                try? await Task.sleep(for: .seconds(seconds))
            }
        }
    }

    func stop() { task?.cancel(); task = nil }

    func refresh(_ api: CommandemAPI) async {
        if case .unknown = state { state = .checking }
        let previous = state
        let s = await api.checkReachability()
        state = s
        await api.recordReachabilityTransition(from: previous, to: s)
        if s.isReachable { lastReachable = Date() }
    }
}

// ReachabilityBanner renders the state as a compact, honest strip. It only
// appears when there's something to say (unreachable / bad token / stale).
struct ReachabilityBanner: View {
    let state: Reachability
    let lastReachable: Date?
    var onRetry: (() -> Void)?

    var body: some View {
        switch state {
        case .reachable:
            EmptyView()
        case .unknown, .checking:
            strip(icon: "antenna.radiowaves.left.and.right", tint: .secondary,
                  title: "Checking your Mac…", detail: nil)
        case .unreachable:
            strip(icon: "moon.zzz.fill", tint: .orange,
                  title: "Your Mac is asleep or off the tailnet",
                  detail: staleDetail ?? "Wake it (or keep it awake while agents run) to reconnect.")
        case .badToken:
            strip(icon: "key.slash.fill", tint: .red,
                  title: "This device isn't authorized",
                  detail: "The token was revoked or is wrong. In Settings (the gear icon), remove this Mac and add it again to re-pair.")
        case let .error(msg):
            strip(icon: "exclamationmark.triangle.fill", tint: .red,
                  title: "Can't reach the server", detail: msg)
        }
    }

    private var staleDetail: String? {
        guard let last = lastReachable else { return nil }
        let mins = Int(Date().timeIntervalSince(last) / 60)
        if mins < 1 { return "Last reachable just now." }
        return "Last reachable \(mins)m ago."
    }

    private func strip(icon: String, tint: Color, title: String, detail: String?) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: icon).foregroundStyle(tint).font(.headline)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.subheadline.weight(.semibold))
                if let detail { Text(detail).font(.caption).foregroundStyle(.secondary) }
            }
            Spacer()
            if let onRetry {
                Button("Retry", action: onRetry).font(.caption.weight(.semibold)).buttonStyle(.bordered)
            }
        }
        .padding(12)
        .background(tint.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
        .padding(.horizontal)
        .accessibilityIdentifier("connection.banner")
    }
}

// A request can fail while /api/health still succeeds (for example a missing
// transcript). Keep that operation error visible beside the shared connection
// state, with recovery in place so a draft is never discarded by navigation.
struct InlineErrorBanner: View {
    let title: String
    let message: String
    let onRetry: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.red).font(.headline)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.subheadline.weight(.semibold))
                Text(message).font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            Button("Retry", action: onRetry)
                .font(.caption.weight(.semibold)).buttonStyle(.bordered)
        }
        .padding(12)
        .background(Color.red.opacity(0.12), in: RoundedRectangle(cornerRadius: 12))
        .padding(.horizontal)
        .accessibilityIdentifier("error.banner")
    }
}

// StalenessLabel: a tiny "updated Nm ago" caption a live view shows so the user
// always knows how fresh the data is (vs Cursor's always-live cloud state).
struct StalenessLabel: View {
    let date: Date?
    var body: some View {
        if let date {
            Text("updated \(relativeAge(date))")
                .font(.caption2).foregroundStyle(.tertiary)
        }
    }
    private func relativeAge(_ d: Date) -> String {
        let s = Date().timeIntervalSince(d)
        if s < 60 { return "just now" }
        if s < 3600 { return "\(Int(s / 60))m ago" }
        if s < 86400 { return "\(Int(s / 3600))h ago" }
        return "\(Int(s / 86400))d ago"
    }
}

// UpdatingIndicator: a subtle, non-blocking inline marker shown while the
// Chat tab displays CACHED content and a background fetch is confirming it
// (stale-while-revalidate, TestFlight "loads too slowly" report). Small and
// quiet on purpose -- this is not a loading screen, it's a courtesy that the
// visible list/transcript might be a moment stale.
struct UpdatingIndicator: View {
    var body: some View {
        HStack(spacing: 6) {
            ProgressView().controlSize(.mini)
            Text("Updating…").font(.caption2).foregroundStyle(.secondary)
        }
        .accessibilityIdentifier("chat.updatingFromCache")
    }
}
