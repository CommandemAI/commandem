import SwiftUI

// DependenciesSettingsSection surfaces `commandem doctor --deps` -- every
// external CLI and local toolchain piece Commandem can use (claude/git
// required; gh, go, gemini, openai, local, apple, node, swift, xcodegen
// optional) -- as one settings list, the same shape as claude.ai's own
// "GitHub Integration" account page: what's connected, what's missing, and
// the exact fix for anything that isn't. Lives under Settings > System,
// next to Integrations, since both answer "what is this app hooked up to."
// Read-only: it reports what `commandem doctor` already checks rather than
// inventing new connect/disconnect flows -- sign-in stays on each provider's
// own native flow (`commandem model --agent <x> --sign-in`, `gh auth
// login`, ...), which this view points at via the fix text, not a new
// button per provider.
struct DependenciesSettingsSection: View {
    let commandemPath: String?

    @State private var report: CommandemDeps.Report?
    @State private var loading = false
    @State private var lastError: String?
    @State private var lastUpdated: Date?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Text("External CLIs (claude, git, gh, ...) and local toolchain pieces (node, swift, ...) Commandem can use.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer()
                if loading { ProgressView().controlSize(.small) }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Re-check dependencies")
                .accessibilityLabel("Re-check dependencies")
            }
            if let d = lastUpdated {
                Text("Checked \(dialogsShortTimeFmt.string(from: d))")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(StatusPalette.bad)
            } else if let r = report {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(r.deps) { d in
                        depRow(d)
                        if d.id != r.deps.last?.id { Divider() }
                    }
                }
            } else if !loading {
                Text("No dependency data yet.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        .task { await refresh() }
    }

    @ViewBuilder
    private func depRow(_ d: CommandemDeps.Dep) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Image(systemName: depIcon(d.status))
                    .font(.caption)
                    .foregroundStyle(depColor(d.status))
                    .accessibilityHidden(true)
                Text(depLabel(d.name)).font(.callout)
                if d.required {
                    Text("required").font(.caption2).foregroundStyle(.secondary)
                }
                Spacer()
            }
            Text(d.detail)
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, 20)
            if let fix = d.fix, !fix.isEmpty {
                Text(fix)
                    .font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, 20)
            }
        }
        .padding(.vertical, Space.xs)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(depLabel(d.name)): \(d.status), \(d.detail)")
    }

    private func depIcon(_ status: String) -> String {
        switch status {
        case "ok": return "checkmark.circle.fill"
        case "warn": return "exclamationmark.triangle.fill"
        case "missing": return "xmark.circle.fill"
        case "skip": return "minus.circle"
        default: return "questionmark.circle" // unrecognized wire string
        }
    }

    private func depColor(_ status: String) -> Color {
        switch status {
        case "ok": return StatusPalette.good
        case "warn": return StatusPalette.warn
        case "missing": return StatusPalette.bad
        case "skip": return .secondary
        default: return .secondary // unrecognized wire string
        }
    }

    // The Go side's dep names are stable identifiers (provider/tool keys),
    // not display strings -- same convention as HealthDialog's checkLabel.
    private func depLabel(_ name: String) -> String {
        let labels: [String: String] = [
            "claude": "Claude Code",
            "claude-training": "Claude data-use posture",
            "git": "git",
            "gh": "GitHub CLI",
            "go": "Go toolchain",
            "gemini": "Gemini",
            "openai": "OpenAI / Codex",
            "local": "Local model server",
            "apple": "On-device (Apple Intelligence)",
            "node": "Node.js",
            "swift": "Swift toolchain",
            "xcodegen": "XcodeGen",
        ]
        return labels[name] ?? name
    }

    private func refresh() async {
        loading = true
        lastError = nil
        let r = await CommandemDeps.fetch(commandemPath: commandemPath)
        if let r {
            report = r
            lastUpdated = Date()
        } else {
            lastError = "commandem doctor --deps --json failed or returned no output."
        }
        loading = false
    }
}
