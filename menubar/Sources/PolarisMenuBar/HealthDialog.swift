import SwiftUI

// HealthView shows `polaris health --json` -- the cross-project
// engineering hygiene audit. Reached from the toolbar stethoscope
// icon; surfaces pre-commit hooks, test files, linter config,
// trunk-based dev, git cleanliness, CLAUDE.md brief, and gitignore
// coverage per project.
struct HealthView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var report: PolarisHealth.Report?
    @State private var loading = true
    @State private var lastError: String?
    @State private var expanded: Set<String> = []
    @State private var lastUpdated: Date?

    private var totalChecks: Int {
        (report?.projects ?? []).reduce(0) { $0 + $1.total }
    }
    private var totalPassed: Int {
        (report?.projects ?? []).reduce(0) { $0 + $1.passed }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Image(systemName: "stethoscope").font(.title2)
                Text("Health").font(.title2).bold()
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                if let d = lastUpdated {
                    Text("Updated \(formatTime(d))")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh health audit")
                .accessibilityLabel("Refresh health audit")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            if let r = report, !r.projects.isEmpty {
                HStack(spacing: 14) {
                    Text("\(r.projects.count) project(s)")
                    Text("\(totalChecks) checks")
                    Text("\(totalPassed) passed")
                        .foregroundStyle(totalPassed == totalChecks ? StatusPalette.good : StatusPalette.warn)
                }
                .font(.caption)
                .padding(.horizontal)
                .padding(.bottom, 8)
            }

            Divider()

            if let err = lastError {
                VStack(spacing: 8) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Retry") { Task { await refresh() } }
                }
                .padding()
                Spacer()
            } else if loading && report == nil {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let r = report {
                if r.projects.isEmpty {
                    ContentUnavailableCompat(
                        title: "No projects",
                        systemImage: "stethoscope",
                        description: "No registered projects to audit.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0) {
                            ForEach(r.projects) { p in
                                projectSection(p)
                            }
                        }
                    }
                }
            } else {
                ContentUnavailableCompat(
                    title: "No health data",
                    systemImage: "stethoscope",
                    description: "Could not load health audit.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(minWidth: 720, idealWidth: 720, minHeight: 540, idealHeight: 540)
        .task { await refresh() }
    }

    @ViewBuilder
    private func projectSection(_ p: PolarisHealth.ProjectHealth) -> some View {
        let isExpanded = expanded.contains(p.name)
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeInOut(duration: 0.15)) {
                    if isExpanded { expanded.remove(p.name) }
                    else { expanded.insert(p.name) }
                }
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: isExpanded
                          ? "chevron.down" : "chevron.right")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .frame(width: 10)
                        .accessibilityHidden(true)
                    Text(p.name).font(.callout).bold()
                    Spacer()
                    Text("\(p.passed)/\(p.total)")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(p.passed == p.total ? StatusPalette.good : StatusPalette.warn)
                }
                .contentShape(Rectangle())
                .padding(.horizontal, 14).padding(.vertical, 8)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("\(p.name): \(p.passed) of \(p.total) checks passed")

            if isExpanded {
                ForEach(p.checks) { c in
                    checkRow(c)
                }
            }

            Divider()
        }
    }

    @ViewBuilder
    private func checkRow(_ c: PolarisHealth.Check) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Image(systemName: checkIcon(c.status))
                    .font(.caption)
                    .foregroundStyle(checkColor(c.status))
                    .accessibilityHidden(true)
                Text(checkLabel(c.name))
                    .font(.callout)
                Spacer()
                Text(c.message)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            if c.status == CheckStatus.fail.rawValue, let hint = c.fixHint, !hint.isEmpty {
                Text(hint)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .padding(.leading, 22)
            }
        }
        .padding(.horizontal, 14).padding(.leading, 18).padding(.vertical, 4)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(checkLabel(c.name)): \(c.status), \(c.message)")
    }

    private func checkIcon(_ status: String) -> String {
        switch CheckStatus(rawValue: status) {
        case .pass: return "checkmark.circle.fill"
        case .fail: return "xmark.circle.fill"
        case .skip: return "minus.circle"
        case .none: return "questionmark.circle"  // unrecognized wire string
        }
    }

    private func checkColor(_ status: String) -> Color {
        switch CheckStatus(rawValue: status) {
        case .pass: return StatusPalette.good
        case .fail: return StatusPalette.bad
        case .skip: return .secondary
        case .none: return .secondary  // unrecognized wire string
        }
    }

    private func checkLabel(_ name: String) -> String {
        let labels: [String: String] = [
            "pre_commit_hooks":  "Pre-commit hooks",
            "test_files":        "Test files",
            "linter_configured": "Linter configured",
            "trunk_based":       "Trunk-based",
            "git_clean":         "Git",
            "claudemd_brief":    "CLAUDE.md brief",
            "gitignore":         "Gitignore",
            "working_dir":       "Working directory",
        ]
        return labels[name] ?? name
    }

    private func formatTime(_ date: Date) -> String {
        dialogsShortTimeFmt.string(from: date)
    }

    private func refresh() async {
        loading = true
        lastError = nil
        let r = await PolarisHealth.fetch(polarisPath: model.polarisPath)
        if let r {
            report = r
            lastUpdated = Date()
            // Auto-expand projects with failures.
            for p in r.projects where p.passed < p.total {
                expanded.insert(p.name)
            }
        } else {
            lastError = "polaris health --json failed or returned no output."
        }
        loading = false
    }
}
