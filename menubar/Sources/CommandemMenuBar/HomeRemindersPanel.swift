import SwiftUI

// HomeRemindersPanel surfaces commandem's OWN upcoming reminders -- snoozes (a
// project un-mutes at a time) and an active focus session -- on the command
// center, each cancellable in one tap. The app owns no timer logic: it shells
// `commandem reminders --json` to list and `commandem reminders --disable <id>` to
// cancel; the Go core is the source of truth. Hidden when there are none, so it
// never clutters the home. Polls on a slow cadence in .task (dies with the view)
// and assigns state only on change, per the render doctrine.
struct HomeRemindersPanel: View {
    let model: CommandemModel
    @State private var reminders: [PReminder] = []
    @State private var disabling: String?
    // The last read failed: shown, never silently equal to "no reminders"
    // (truth defect, home audit 2026-11-04).
    @State private var failedRead = false

    struct PReminder: Decodable, Identifiable, Equatable {
        let id: String
        let kind: String
        let label: String
        let project: String?
        let remaining: String
        let fires_at: String
    }
    private struct RemindersResult: Decodable { let reminders: [PReminder] }

    var body: some View {
        Group {
            if !reminders.isEmpty || failedRead {
                VStack(alignment: .leading, spacing: Space.sm) {
                    HStack(spacing: 6) {
                        Image(systemName: "bell").foregroundStyle(.secondary)
                        Text("Reminders").font(.headline)
                        Text("\(reminders.count)").font(.caption2)
                            .padding(.horizontal, 6).padding(.vertical, 1)
                            .background(Color.secondary.opacity(0.15), in: Capsule())
                        Spacer()
                    }
                    if failedRead {
                        HomeFailureLine(source: "reminders",
                                        staleNote: reminders.isEmpty ? nil : "Showing the last read.",
                                        onRetry: { Task { await refresh() } })
                    }
                    ForEach(reminders) { r in row(r) }
                }
                .padding(Space.md)
                .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                               in: RoundedRectangle(cornerRadius: Radius.md))
            }
        }
        .task {
            // Slow poll: remaining counts down and reminders appear/expire. Dies
            // with the view.
            while !Task.isCancelled {
                await refresh()
                try? await Task.sleep(nanoseconds: 20 * 1_000_000_000)
            }
        }
    }

    private func row(_ r: PReminder) -> some View {
        HStack(spacing: Space.sm) {
            Image(systemName: r.kind == "focus" ? "hourglass" : "moon.zzz")
                .foregroundStyle(.secondary).frame(width: 16)
            VStack(alignment: .leading, spacing: 1) {
                Text(r.project.map { "\(r.label) · \($0)" } ?? r.label)
                    .font(.callout)
                Text("fires in \(r.remaining)")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            Spacer(minLength: 8)
            if disabling == r.id {
                ProgressView().controlSize(.small)
            } else {
                Button("Disable") { Task { await disable(r) } }
                    .controlSize(.small)
                    .help(r.kind == "snooze"
                          ? "Clear the snooze -- \(r.project ?? "the project") re-enters attention now"
                          : "Stop the focus session")
            }
        }
        .padding(.vertical, 2)
    }

    private func refresh() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["reminders", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let res = try? JSONDecoder().decode(RemindersResult.self, from: data) else {
            if !failedRead { failedRead = true }
            return
        }
        if failedRead { failedRead = false }
        if res.reminders != reminders { reminders = res.reminders }   // assign only on change
    }

    private func disable(_ r: PReminder) async {
        disabling = r.id
        defer { disabling = nil }
        let out = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["reminders", "--disable", r.id])
        if out.ok {
            model.flash(r.kind == "focus" ? "Stopped the focus session."
                        : "Cleared snooze for \(r.project ?? "project").")
        } else {
            model.flash("Couldn't disable the reminder.")
        }
        await refresh()
    }
}
