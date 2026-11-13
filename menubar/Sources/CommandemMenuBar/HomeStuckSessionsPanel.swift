import SwiftUI

// HomeStuckSessionsPanel surfaces provider sessions that have gone quiet and may
// need a push -- a chat left waiting on you, or a session idle mid-task -- on
// the command center. The app owns no detection logic: it shells `commandem
// stalled --json` (which rides the same attention policy as the sidebar) and,
// for a session commandem OWNS, `commandem nudge` to auto-continue it. The honest
// capability boundary is rendered in the UI: an EXTERNAL provider/IDE
// session shows only Open (adopt via the chat) -- never Nudge, because commandem
// can't inject into a process it didn't spawn. Hidden when nothing is stuck.
// Mirrors HomeRemindersPanel: slow .task poll, assign-on-change, per-row spinner.
struct HomeStuckSessionsPanel: View {
    let model: CommandemModel
    let onSelect: (String) -> Void
    @State private var stuck: [StuckSession] = []
    @State private var acting: String?
    // The last read failed. A failed `stalled --json` used to look identical
    // to "nothing is stuck" (the panel returned silently and hid itself when
    // empty); now it says so (truth defect, home audit 2026-11-04).
    @State private var failedRead = false

    struct StuckSession: Decodable, Identifiable, Equatable {
        var id: String { "\(provider)\u{1f}\(profile)\u{1f}\(project)\u{1f}\(sessionID ?? "")" }
        let project: String
        let owned: Bool
        let role: String
        let idle: String
        let suggestion: String
        var source: String? = nil
        var account: String? = nil
        var sessionID: String? = nil

        enum CodingKeys: String, CodingKey {
            case project, owned, role, idle, suggestion, source, account
            case sessionID = "session_id"
        }

        var provider: String {
            guard let source, !source.isEmpty else { return "claude" }
            return source
        }
        var profile: String {
            guard let account, !account.isEmpty else { return "default" }
            return account
        }
        var providerIdentity: String { profile == "default" ? provider : "\(provider)/\(profile)" }
    }
    private struct StalledResult: Decodable { let stalled: [StuckSession] }

    var body: some View {
        Group {
            if !stuck.isEmpty || failedRead {
                VStack(alignment: .leading, spacing: Space.sm) {
                    HStack(spacing: 6) {
                        Image(systemName: "zzz").foregroundStyle(.secondary)
                        Text("Stuck sessions").font(.headline)
                        Text("\(stuck.count)").font(.caption2)
                            .padding(.horizontal, 6).padding(.vertical, 1)
                            .background(StatusPalette.warn.opacity(0.20), in: Capsule())
                        Spacer()
                    }
                    if failedRead {
                        HomeFailureLine(source: "stuck sessions",
                                        staleNote: stuck.isEmpty ? nil : "Showing the last read.",
                                        onRetry: { Task { await refresh() } })
                    }
                    ForEach(stuck) { s in row(s) }
                }
                .padding(Space.md)
                .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                               in: RoundedRectangle(cornerRadius: Radius.md))
            }
        }
        .task {
            while !Task.isCancelled {
                await refresh()
                try? await Task.sleep(nanoseconds: 20 * 1_000_000_000)
            }
        }
    }

    private func row(_ s: StuckSession) -> some View {
        HStack(spacing: Space.sm) {
            Image(systemName: s.owned ? "bubble.left.and.bubble.right" : "person.crop.circle.badge.questionmark")
                .foregroundStyle(.secondary).frame(width: 16)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 6) {
                    Text(s.project).font(.callout)
                    Text(s.owned ? "owned" : "external")
                        .font(.caption2).foregroundStyle(.secondary)
                        .padding(.horizontal, 5).padding(.vertical, 1)
                        .background(Color.secondary.opacity(0.12), in: Capsule())
                    Text(s.providerIdentity).font(.caption2).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                        .help(s.providerIdentity)
                    Text("idle \(s.idle)").font(.caption2).foregroundStyle(.secondary)
                }
                Text(s.suggestion)
                    .font(.caption2).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
            }
            Spacer(minLength: 8)
            if acting == s.id {
                ProgressView().controlSize(.small)
            } else {
                Button("Open") {
                    adopt(s)
                    onSelect(s.project)
                }.controlSize(.small)
                if s.owned {
                    Button("Nudge") { Task { await nudge(s) } }
                        .controlSize(.small)
                        .help("Auto-continue this owned session (bounded + killable via `commandem kill`)")
                }
            }
        }
        .padding(.vertical, 2)
    }

    private func refresh() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["stalled", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let res = try? JSONDecoder().decode(StalledResult.self, from: data) else {
            if !failedRead { failedRead = true }
            return
        }
        if failedRead { failedRead = false }
        if res.stalled != stuck { stuck = res.stalled }   // assign only on change
    }

    private func nudge(_ s: StuckSession) async {
        acting = s.id
        defer { acting = nil }
        // Runs one bounded claude turn under the denylist floor; may take a bit.
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["nudge", s.project, "--yes"],
            environment: CommandemDispatchPrivacy.environment(privacyMode: .standard))
        model.flash(r.ok ? "Nudged \(s.project)." : "Couldn't nudge \(s.project) (see `commandem stalled`).")
        await refresh()
    }

    private func adopt(_ s: StuckSession) {
        guard let sessionID = s.sessionID, !sessionID.isEmpty else { return }
        ChatRegistry.shared.viewState(for: s.project)
            .selectSession(sessionID, agent: s.provider, account: s.profile)
    }
}
