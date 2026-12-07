import SwiftUI

// ProjectDetailView starts with the tapped status-row snapshot, then refreshes
// from /api/project so decisions use current git/check state. A failed refresh
// keeps the snapshot visible and labels it stale instead of turning the screen
// into an empty error page.
struct ProjectDetailView: View {
    let project: Project
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @Environment(\.mobileTheme) private var mobileTheme
    @State private var detail: ProjectDetail?
    @State private var loading = false
    @State private var loadError: String?
    @State private var working = false
    @State private var message: String?
    @State private var messageIsError = false

    var body: some View {
        Form {
            Section("Status") {
                LabeledContent("Bucket", value: MobileBucket.label(forWire: bucket))
                LabeledContent("Summary") {
                    Text(summary).multilineTextAlignment(.trailing)
                }
                if let suggested = suggest, !suggested.isEmpty {
                    LabeledContent("Suggested") {
                        Text(MobileInlineCode.attributed(suggested)).foregroundStyle(StatusPalette.warn(theme: mobileTheme))
                            .multilineTextAlignment(.trailing)
                    }
                }
                if let tags = project.tags, !tags.isEmpty {
                    LabeledContent("Tags", value: tags.trimmingCharacters(in: .whitespaces))
                }
            }
            .mobileThemedRowBackground()

            if let branch = gitBranch, !branch.isEmpty {
                Section("Git") {
                    LabeledContent("Branch", value: branch)
                    LabeledContent("State", value: gitDirty ? "dirty" : "clean")
                    if gitAhead > 0 || gitBehind > 0 {
                        LabeledContent("Ahead / behind", value: "\(gitAhead) / \(gitBehind)")
                    }
                }
            .mobileThemedRowBackground()
            }

            if let checks = detail?.checks, !checks.isEmpty {
                Section("Checks") {
                    ForEach(checks) { check in
                        HStack {
                            Image(systemName: check.ok ? "checkmark.circle.fill" : "xmark.circle.fill")
                                .foregroundStyle(check.ok ? StatusPalette.good(theme: mobileTheme) : StatusPalette.bad(theme: mobileTheme))
                            Text(check.name)
                            Spacer()
                            Text(check.ok ? "Pass" : "Fail").foregroundStyle(.secondary)
                        }
                    }
                }
            .mobileThemedRowBackground()
            }

            Section("Plan and review") {
                ForEach(MobileProjectSection.allCases) { section in
                    NavigationLink {
                        switch section {
                        case .plan: ProjectPlanView(project: project.name)
                        case .queue: ProjectQueueView(project: project.name)
                        case .review: ApprovalsView(project: project.name)
                        case .diff: ProjectDiffsView(project: project.name)
                        }
                    } label: {
                        Label(section.title, systemImage: section.symbol)
                    }
                    .accessibilityIdentifier("project.section.\(section.rawValue)")
                }
            }
            .mobileThemedRowBackground()

            Section("Dispatch") {
                actionButton("Acknowledge", systemImage: "bell.slash", action: "ack")
                actionButton("Snooze 24h", systemImage: "clock", action: "snooze")
                actionButton("Open in Claude (on the Mac)", systemImage: "arrow.up.forward.app", action: "open")
            }
            .mobileThemedRowBackground()
            if loading { ProgressView("Refreshing project…") }
            if let message {
                Label(message, systemImage: messageIsError ? "exclamationmark.triangle.fill" : "checkmark.circle")
                    .font(.callout)
                    .foregroundStyle(messageIsError ? .red : .secondary)
            }
        }
        .mobileThemedScrollableBackground()
        .navigationTitle(project.name)
        .navigationBarTitleDisplayMode(.inline)
        .safeAreaInset(edge: .top) {
            VStack(spacing: 8) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retry() } })
                if let loadError {
                    InlineErrorBanner(title: "Project details may be stale", message: loadError,
                                      onRetry: { Task { await load() } })
                }
            }
        }
        .loadedMarker("project.loaded", when: !loading && (detail != nil || loadError != nil))
        .refreshable { await load() }
        .task { await load() }
    }

    private var bucket: String { detail?.bucket ?? project.bucket }
    private var summary: String { detail?.summary ?? project.summary }
    private var suggest: String? { detail?.suggest ?? project.suggest }
    private var gitBranch: String? { detail?.gitBranch ?? project.gitBranch }
    private var gitDirty: Bool { detail?.gitDirty ?? project.gitDirty ?? false }
    private var gitAhead: Int { detail?.gitAhead ?? project.gitAhead ?? 0 }
    private var gitBehind: Int { detail?.gitBehind ?? project.gitBehind ?? 0 }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        loading = true
        do {
            detail = try await api.project(name: project.name)
            loadError = nil
        } catch {
            loadError = MobileReadFailure.reason(for: error)
        }
        loading = false
    }

    private func actionButton(_ title: String, systemImage: String, action: String) -> some View {
        Button {
            Task {
                working = true; message = nil; messageIsError = false
                do {
                    try await api.dispatch(action: action, project: project.name)
                    message = "\(title) sent."
                    messageIsError = false
                    await load()
                } catch {
                    message = MobileReadFailure.reason(for: error)
                    messageIsError = true
                }
                working = false
            }
        } label: {
            Label(title, systemImage: systemImage)
        }
        .disabled(working)
    }
}
