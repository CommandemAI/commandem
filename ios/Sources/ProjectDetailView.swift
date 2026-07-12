import SwiftUI

// ProjectDetailView shows one project's state (summary, git, suggested action,
// tags) and the dispatch actions that make sense from a phone: ack, snooze, and
// open-on-the-Mac. Dispatch goes through /api/dispatch (needs the server started
// with --allow-dispatch); the result is surfaced inline.
struct ProjectDetailView: View {
    let project: Project
    @EnvironmentObject var api: CommandemAPI
    @State private var working = false
    @State private var message: String?

    var body: some View {
        Form {
            Section("Status") {
                LabeledContent("Bucket", value: project.bucket.capitalized)
                LabeledContent("Summary") { Text(project.summary).multilineTextAlignment(.trailing) }
                if let s = project.suggest, !s.isEmpty {
                    LabeledContent("Suggested") { Text(s).foregroundStyle(StatusPalette.warn).multilineTextAlignment(.trailing) }
                }
                if let t = project.tags, !t.isEmpty {
                    LabeledContent("Tags", value: t.trimmingCharacters(in: .whitespaces))
                }
            }

            if let branch = project.gitBranch, !branch.isEmpty {
                Section("Git") {
                    LabeledContent("Branch", value: branch)
                    LabeledContent("State", value: (project.gitDirty ?? false) ? "dirty" : "clean")
                    if (project.gitAhead ?? 0) > 0 || (project.gitBehind ?? 0) > 0 {
                        LabeledContent("Ahead / behind", value: "\(project.gitAhead ?? 0) / \(project.gitBehind ?? 0)")
                    }
                }
            }

            Section("Dispatch") {
                actionButton("Acknowledge", systemImage: "bell.slash", action: "ack")
                actionButton("Snooze 24h", systemImage: "clock", action: "snooze")
                actionButton("Open in Claude (on the Mac)", systemImage: "arrow.up.forward.app", action: "open")
            }
            if let message {
                Text(message).font(.callout).foregroundStyle(.secondary)
            }
        }
        .navigationTitle(project.name)
        .navigationBarTitleDisplayMode(.inline)
    }

    private func actionButton(_ title: String, systemImage: String, action: String) -> some View {
        Button {
            Task {
                working = true; message = nil
                do {
                    try await api.dispatch(action: action, project: project.name)
                    message = "\(title) sent."
                } catch {
                    message = error.localizedDescription
                }
                working = false
            }
        } label: {
            Label(title, systemImage: systemImage)
        }
        .disabled(working)
    }
}
