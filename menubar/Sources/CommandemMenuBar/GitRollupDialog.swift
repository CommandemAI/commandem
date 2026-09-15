import SwiftUI

// GitRollupView is the cross-project git-state rollup: which repos are dirty,
// ahead/behind origin, or carry extra branches -- situational awareness across
// every project at once. Pure transport over `commandem repos --json`.
struct GitRollupView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var repos: [RepoState] = []
    @State private var summary: ReposSummary? = nil
    @State private var loading = true
    @State private var dirtyOnly = true
    /// Project currently pushing (disables its button; one at a time is fine
    /// for a human-clicked affordance). Phase 144: push had no UI affordance.
    @State private var pushing: String?
    /// Row the Tag Release sheet is open for (phase 144: tagging was CLI-only).
    @State private var tagTarget: RepoState?
    @State private var notice = ""
    @State private var pulling = false

    var body: some View {
        let _ = RenderWatch.tick("GitRollupView")
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Git Across Projects", systemImage: "point.3.connected.trianglepath.dotted")
                    .font(.title2).bold()
                Spacer()
                Toggle("Dirty only", isOn: $dirtyOnly)
                    .toggleStyle(.switch).controlSize(.mini)
                    .onChange(of: dirtyOnly) { _, _ in Task { await load() } }
                Button("Pull all") { Task { await pullAll() } }
                    .disabled(pulling)
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()

            if let s = summary {
                HStack(spacing: Space.sm) {
                    chip("\(s.dirty) dirty", s.dirty > 0 ? StatusPalette.warn : StatusPalette.good)
                    chip("\(s.ahead) ahead", s.ahead > 0 ? StatusPalette.info : StatusPalette.good)
                    chip("\(s.behind) behind", s.behind > 0 ? StatusPalette.bad : StatusPalette.good)
                    chip("\(s.extra_branches) extra branches", s.extra_branches > 0 ? StatusPalette.info : StatusPalette.good)
                    Spacer()
                    Text("\(s.git)/\(s.total) git repos").font(.caption).foregroundStyle(.secondary)
                }
                .padding(.horizontal)
                if pulling { ProgressView().controlSize(.small).padding(.horizontal) }
            }
            Divider().padding(.top, Space.sm)

            if loading {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }.padding()
            } else if repos.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "checkmark.circle").font(.title).foregroundStyle(.secondary)
                    Text(dirtyOnly ? "Every repo is clean and pushed." : "No repos.").foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                if !notice.isEmpty {
                    Text(notice).font(.caption).foregroundStyle(StatusPalette.bad)
                        .padding(.horizontal).lineLimit(2)
                }
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.xs) {
                        ForEach(repos) { repoRow($0) }
                    }
                    .padding()
                }
            }
        }
        .frame(minWidth: 620, idealWidth: 740, minHeight: 440, idealHeight: 560)
        .task { await load() }
        .sheet(item: $tagTarget) { r in
            TagReleaseSheet(project: r.project, workingDir: r.working_dir) { msg in
                model.flash(msg)
                Task { await load() }
            }
        }
    }

    private func chip(_ text: String, _ color: Color) -> some View {
        Text(text).font(.caption)
            .padding(.horizontal, Space.sm).padding(.vertical, 2)
            .background(Capsule().fill(color.opacity(0.16)))
    }

    private func repoRow(_ r: RepoState) -> some View {
        HStack(spacing: Space.sm) {
            Circle().fill(r.stateColor).frame(width: 7, height: 7)
            Text(r.project).font(Typography.projectName).frame(width: 200, alignment: .leading)
                .lineLimit(1).truncationMode(.tail)
            Text(r.branch ?? "").font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                .frame(width: 120, alignment: .leading).lineLimit(1)
            Text(r.stateLabel).font(.caption).foregroundStyle(.secondary)
            Spacer()
            if r.ahead > 0 {
                // Phase 144: the push affordance, on the row that SHOWS the
                // ahead-count. A user click through the app's sanctioned git
                // side-channel -- not an agent path, so no floor involved.
                // A non-fast-forward (behind>0) fails cleanly; git's own
                // error is surfaced rather than pre-blocked.
                Button(pushing == r.project ? "Pushing…" : "Push +\(r.ahead)") {
                    Task { await push(r) }
                }
                .controlSize(.small).buttonStyle(.borderedProminent)
                .disabled(pushing != nil)
            }
            if r.is_git {
                Button("Tag…") { tagTarget = r }
                    .controlSize(.small).buttonStyle(.borderless)
                    .help("Create an annotated release tag (optional GitHub release).")
            }
            Button("Open") { openInCode(r.working_dir) }
                .controlSize(.small).buttonStyle(.borderless)
        }
        .padding(.vertical, Space.xs).padding(.horizontal, Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.04),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    // MARK: data

    private func load() async {
        loading = true
        defer { loading = false }
        var args = ["repos", "--json"]
        if dirtyOnly { args.append("--dirty") }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        guard let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ReposEnvelope.self, from: data) else {
            repos = []; return
        }
        repos = env.repos
        summary = env.summary
    }

    private func pullAll() async {
        pulling = true
        defer { pulling = false }
        _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["pull"])
        model.flash("Pulled across projects")
        await load()
    }

    private func push(_ r: RepoState) async {
        pushing = r.project
        defer { pushing = nil }
        let res = await CommandemExec.captureRaw(binary: "/usr/bin/git", args: ["push"], cwd: r.working_dir)
        if res.exitCode == 0 {
            model.flash("Pushed \(r.project) (+\(r.ahead))")
        } else {
            notice = "Push failed for \(r.project): \(res.combined.suffix(160))"
        }
        await load()
    }

    private func openInCode(_ dir: String) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        p.arguments = ["code", dir]
        try? p.run()
    }
}

// Matches `commandem repos --json`.
struct ReposEnvelope: Decodable {
    let repos: [RepoState]
    let summary: ReposSummary
}

struct RepoState: Decodable, Identifiable {
    let project: String
    let working_dir: String
    let is_git: Bool
    let branch: String?
    let dirty: Int
    let ahead: Int
    let behind: Int
    let branches: Int

    var id: String { project }
    var stateColor: Color {
        if !is_git { return .secondary }
        if behind > 0 { return StatusPalette.bad }
        if dirty > 0 { return StatusPalette.warn }
        if ahead > 0 || branches > 1 { return StatusPalette.info }
        return StatusPalette.good
    }
    var stateLabel: String {
        if !is_git { return "not a git repo" }
        var t: [String] = []
        if dirty > 0 { t.append("\(dirty) dirty") }
        if ahead > 0 { t.append("+\(ahead)") }
        if behind > 0 { t.append("-\(behind)") }
        if branches > 1 { t.append("\(branches) branches") }
        return t.isEmpty ? "clean" : t.joined(separator: ", ")
    }
}

// Equatable so Mission Control's change-detected refresh can skip a no-op assign.
struct ReposSummary: Decodable, Equatable {
    let total: Int
    let git: Int
    let dirty: Int
    let ahead: Int
    let behind: Int
    let extra_branches: Int
}
