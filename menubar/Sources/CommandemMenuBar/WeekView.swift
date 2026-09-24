import SwiftUI

// App transport for `commandem week --json`. The Go core owns aggregation,
// ordering, persistence, and verification semantics; this view renders the one
// concurrent snapshot rather than rebuilding a weekly model from six subprocesses.
enum CommandemWeek {
    enum LoadResult {
        case success(Snapshot)
        case failure(String)
    }
    struct Mission: Decodable, Identifiable, Equatable {
        let project: String
        let missionID: String?
        let index: Int
        let title: String
        let status: String
        let note: String?
        let due: String?
        var id: String { "\(project)\t\(missionID ?? String(index))" }
        var ref: String { missionID.map { "\(project)@\($0)" } ?? "\(project)#\(index)" }

        private enum CodingKeys: String, CodingKey {
            case project, index, title, status, note, due
            case missionID = "id"
        }
    }

    struct Commitment: Decodable, Identifiable, Equatable {
        let ref: String
        let project: String
        let mission: Int
        let title: String
        let status: String?
        let committed_at: String
        let missing: Bool?
        var id: String { ref }
    }

    struct Finished: Decodable, Identifiable, Equatable {
        let project: String
        let task: String
        let kind: String
        let model: String?
        let reason: String
        let run_id: String?
        let branch: String?
        let roadmap_refs: [String]?
        let graded: String?
        let finished_at: String
        var id: String { run_id ?? "\(project):\(finished_at):\(task)" }
    }

    struct Usage: Decodable, Equatable {
        struct Row: Decodable, Identifiable, Equatable {
            let provider: String
            let kind: String
            let window: String
            let used_pct: Double?
            let amount_usd: Double?
            let freshness: Int?
            let source: String
            var id: String { "\(provider):\(kind):\(window)" }
        }
        let rows: [Row]
    }

    struct Digest: Decodable, Equatable {
        let total_commits: Int?
        let active_count: Int?
        let projects: [DigestProject]
    }

    struct DigestProject: Decodable, Equatable {
        let name: String
        let commits: Int
    }

    struct Snapshot: Decodable, Equatable {
        let schema_version: Int
        let week: String
        let generated_at: String
        let needs_you: [CommandemInbox.Item]
        let committed: [Commitment]
        let candidates: [Mission]
        let finished: [Finished]
        let reminders: [HomeRemindersPanel.PReminder]
        let usage: Usage
        let digest: Digest
        let source_ms: [String: Int]
        let source_errors: [String: String]?
    }

    static func fetch(commandemPath: String?) async -> LoadResult {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["week", "--json"], timeout: 35)
        guard result.ok else {
            return .failure(result.stderr.isEmpty ? "Week snapshot failed." : result.stderr)
        }
        guard let data = result.output.data(using: .utf8),
              let snapshot = decodeJSON(Snapshot.self, from: data, context: "week") else {
            return .failure("Commandem returned an unreadable Week snapshot.")
        }
        return .success(snapshot)
    }

    static func mutationArgs(ref: String, committed: Bool) -> [String] {
        ["week", committed ? "--uncommit" : "--commit", ref, "--json"]
    }

    static func workDraft(project: String, mission: Int, title: String) -> String {
        "Let's work on roadmap mission \(project)#\(mission): \(title)."
    }

    // Extract only the explicit identity emitted by workDraft. The metadata is
    // attached at Send time, so editing away the canonical reference also
    // removes the association rather than leaving a hidden stale link.
    static func workRef(in draft: String) -> String? {
        let markers = ["roadmap mission ", "roadmap phase "]
        guard let start = markers.compactMap({ draft.range(of: $0)?.upperBound }).min(),
              let colon = draft[start...].firstIndex(of: ":") else { return nil }
        let ref = draft[start..<colon].trimmingCharacters(in: .whitespacesAndNewlines)
        guard let pound = ref.lastIndex(of: "#"), pound != ref.startIndex,
              let mission = Int(ref[ref.index(after: pound)...]), mission > 0,
              String(mission) == ref[ref.index(after: pound)...] else { return nil }
        return ref
    }

    static func missionIdentity(_ ref: String) -> (project: String, mission: Int)? {
        guard let pound = ref.lastIndex(of: "#"), pound != ref.startIndex,
              let mission = Int(ref[ref.index(after: pound)...]), mission > 0,
              String(mission) == ref[ref.index(after: pound)...] else { return nil }
        return (String(ref[..<pound]), mission)
    }
}

extension CommandemWeek.Commitment {
    private enum CodingKeys: String, CodingKey {
        case ref, project, mission, legacyMission = "phase", title, status, committed_at, missing
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ref = try c.decode(String.self, forKey: .ref)
        project = try c.decode(String.self, forKey: .project)
        mission = try c.decodeIfPresent(Int.self, forKey: .mission)
            ?? c.decode(Int.self, forKey: .legacyMission)
        title = try c.decode(String.self, forKey: .title)
        status = try c.decodeIfPresent(String.self, forKey: .status)
        committed_at = try c.decode(String.self, forKey: .committed_at)
        missing = try c.decodeIfPresent(Bool.self, forKey: .missing)
    }
}

struct WeekView: View {
    let model: CommandemModel
    let onOpenProject: (String) -> Void
    let onOpenMission: (String, Int) -> Void
    let onWorkMission: (String, Int, String) -> Void
    let onOpenReceipt: (String) -> Void
    private let preview: CommandemWeek.Snapshot?

    @State private var snapshot: CommandemWeek.Snapshot?
    @State private var loading = true
    @State private var error = ""
    @State private var mutating: Set<String> = []

    init(model: CommandemModel,
         onOpenProject: @escaping (String) -> Void,
         onOpenMission: @escaping (String, Int) -> Void,
         onWorkMission: @escaping (String, Int, String) -> Void,
         onOpenReceipt: @escaping (String) -> Void,
         preview: CommandemWeek.Snapshot? = nil) {
        self.model = model
        self.onOpenProject = onOpenProject
        self.onOpenMission = onOpenMission
        self.onWorkMission = onWorkMission
        self.onOpenReceipt = onOpenReceipt
        self.preview = preview
        _snapshot = State(initialValue: preview)
        _loading = State(initialValue: preview == nil)
    }

    private var committedRefs: Set<String> {
        Set(snapshot?.committed.map(\.ref) ?? [])
    }

    var body: some View {
        Group {
            if loading, snapshot == nil {
                ProgressView("Building this week's view…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let snapshot {
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.lg) {
                        summary(snapshot)
                        if let errors = snapshot.source_errors, !errors.isEmpty {
                            sourceErrors(errors)
                        }
                        needsYou(snapshot.needs_you)
                        committed(snapshot.committed)
                        agentReady(snapshot.candidates.filter { !committedRefs.contains($0.ref) })
                        finished(snapshot.finished)
                        capacity(snapshot.usage.rows)
                    }
                    .padding(Space.lg)
                    .frame(maxWidth: 980, alignment: .leading)
                    .frame(maxWidth: .infinity)
                }
                // bounded-scroller: every rendered section is capped below;
                // the single outer scroll owns Week's vertical movement.
                .refreshable { await refresh() }
            } else {
                ContentUnavailableView("Week unavailable", systemImage: "calendar.badge.exclamationmark",
                                       description: Text(error))
            }
        }
        .task {
            guard preview == nil else { return }
            await refresh()
        }
    }

    private func summary(_ s: CommandemWeek.Snapshot) -> some View {
        HStack(alignment: .top, spacing: Space.lg) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Weekly Review").font(.title2.bold())
                Text(s.week.replacingOccurrences(of: "-", with: " · "))
                    .font(.callout.monospacedDigit()).foregroundStyle(.secondary)
                Text("\(s.digest.active_count ?? 0) active projects · \(s.digest.total_commits ?? 0) commits")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            metric("Needs you", s.needs_you.count, color: StatusPalette.warn)
            metric("Committed", s.committed.count, color: Color.accentColor)
            metric("Finished", s.finished.count, color: StatusPalette.good)
            Button { Task { await refresh() } } label: {
                Image(systemName: "arrow.clockwise")
            }
            .buttonStyle(.borderless).disabled(loading).help("Refresh Week")
        }
    }

    private func metric(_ label: String, _ value: Int, color: Color) -> some View {
        VStack(alignment: .trailing, spacing: 2) {
            Text("\(value)").font(.title3.bold().monospacedDigit()).foregroundStyle(color)
            Text(label).font(.caption2).foregroundStyle(.secondary)
        }
        .frame(minWidth: 62, alignment: .trailing)
    }

    private func sourceErrors(_ errors: [String: String]) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Label("Some Week sources could not load", systemImage: "exclamationmark.triangle.fill")
                .font(.callout.weight(.semibold)).foregroundStyle(StatusPalette.warn)
            ForEach(errors.keys.sorted(), id: \.self) { key in
                Text("\(key): \(errors[key] ?? "Unknown error")")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(Space.md)
        .themedSurface(.elevated, fallback: StatusPalette.warn.opacity(0.08),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }

    private func sectionHeader(_ title: String, count: Int, icon: String,
                               subtitle: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Image(systemName: icon).foregroundStyle(.secondary)
            Text(title).font(.headline)
            Text("\(count)").font(.caption2.monospacedDigit())
                .padding(.horizontal, 6).padding(.vertical, 1)
                .background(Color.secondary.opacity(0.14), in: Capsule())
            Text(subtitle).font(.caption).foregroundStyle(.secondary)
            Spacer()
        }
    }

    private func needsYou(_ items: [CommandemInbox.Item]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Needs you", count: items.count, icon: "person.crop.circle.badge.exclamationmark",
                          subtitle: "Judgment before more agent work")
            if items.isEmpty { emptyLine("Nothing is waiting for you.") }
            ForEach(Array(items.prefix(8))) { item in
                HStack(spacing: Space.sm) {
                    Circle().fill(StatusPalette.warn).frame(width: 7, height: 7)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.callout).lineLimit(2)
                        Text([item.project, item.kind].filter { !$0.isEmpty }.joined(separator: " · "))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Open") { onOpenProject(item.project) }.controlSize(.small)
                }
                .padding(.vertical, 3)
            }
        }
        .weekCard()
    }

    private func committed(_ items: [CommandemWeek.Commitment]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Committed", count: items.count, icon: "checklist",
                          subtitle: "Roadmap work selected for this week")
            if items.isEmpty { emptyLine("Commit an agent-ready mission below to shape the week.") }
            ForEach(Array(items.prefix(12))) { item in
                HStack(spacing: Space.sm) {
                    Image(systemName: item.missing == true ? "questionmark.diamond" : "circle.inset.filled")
                        .foregroundStyle(item.missing == true ? StatusPalette.warn : Color.accentColor)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.callout).lineLimit(2)
                        Text("\(item.ref) · \(item.missing == true ? "mission moved or missing" : item.status ?? "planned")")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Work") { onWorkMission(item.project, item.mission, item.title) }
                        .controlSize(.small).disabled(item.missing == true)
                    Button("Open") { onOpenMission(item.project, item.mission) }.controlSize(.small)
                        .disabled(item.missing == true)
                    mutationButton(ref: item.ref, committed: true)
                }
                .padding(.vertical, 3)
            }
        }
        .weekCard()
    }

    private func agentReady(_ items: [CommandemWeek.Mission]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Agent-ready", count: items.count, icon: "bolt.horizontal.circle",
                          subtitle: "Now and Next missions available to commit")
            if items.isEmpty { emptyLine("Every active candidate is already committed.") }
            ForEach(Array(items.prefix(16))) { item in
                HStack(spacing: Space.sm) {
                    Text(item.status.uppercased()).font(.caption2.weight(.bold))
                        .foregroundStyle(item.status == "now" ? StatusPalette.good : .secondary)
                        .frame(width: 34, alignment: .leading)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.callout).lineLimit(2)
                        Text("\(item.project)#\(item.index)" + (item.due.map { " · due \($0)" } ?? ""))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Open") { onOpenMission(item.project, item.index) }.controlSize(.small)
                    mutationButton(ref: item.ref, committed: false)
                }
                .padding(.vertical, 3)
            }
            if items.count > 16 {
                Text("Showing 16 of \(items.count). Open the roadmap board for the full fleet.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .weekCard()
    }

    private func finished(_ items: [CommandemWeek.Finished]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Finished", count: items.count, icon: "checkmark.seal",
                          subtitle: "Receipt-backed completions from the last 7 days")
            if items.isEmpty { emptyLine("No verified completions recorded yet.") }
            ForEach(Array(items.prefix(10))) { item in
                HStack(spacing: Space.sm) {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(StatusPalette.good)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.task).font(.callout).lineLimit(2)
                        Text(([item.project, item.model, item.graded].compactMap { $0 }
                            + (item.roadmap_refs ?? [])
                            + [item.branch].compactMap { $0 }).joined(separator: " · "))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    if let ref = item.roadmap_refs?.first,
                       let mission = CommandemWeek.missionIdentity(ref) {
                        Button("Mission") { onOpenMission(mission.project, mission.mission) }.controlSize(.small)
                            .help("Open \(ref)")
                    }
                    if let runID = item.run_id, !runID.isEmpty {
                        Button(ProductWorkspace.replay.title) { onOpenReceipt(runID) }.controlSize(.small)
                    } else {
                        Button("Open") { onOpenProject(item.project) }.controlSize(.small)
                    }
                }
                .padding(.vertical, 3)
            }
        }
        .weekCard()
    }

    private func capacity(_ rows: [CommandemWeek.Usage.Row]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Capacity", count: rows.count, icon: "gauge.with.dots.needle.67percent",
                          subtitle: "Provider evidence available before dispatch")
            ForEach(Array(rows.prefix(8))) { row in
                HStack {
                    Text(row.provider.capitalized).font(.callout.weight(.medium)).frame(width: 95, alignment: .leading)
                    Text(row.window).font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    Spacer()
                    if let pct = row.used_pct {
                        Text("\(Int(pct.rounded()))% used").font(.caption.monospacedDigit())
                    } else if let amount = row.amount_usd {
                        Text(amount, format: .currency(code: "USD")).font(.caption.monospacedDigit())
                    } else {
                        Text("No numeric quota feed").font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
        }
        .weekCard()
    }

    private func emptyLine(_ text: String) -> some View {
        Text(text).font(.callout).foregroundStyle(.secondary).padding(.vertical, 3)
    }

    @ViewBuilder private func mutationButton(ref: String, committed: Bool) -> some View {
        if mutating.contains(ref) {
            ProgressView().controlSize(.small).frame(width: 68)
        } else {
            Button(committed ? "Remove" : "Commit") {
                Task { await mutate(ref: ref, committed: committed) }
            }
            .controlSize(.small)
        }
    }

    @MainActor private func refresh() async {
        loading = true
        defer { loading = false }
        switch await CommandemWeek.fetch(commandemPath: model.commandemPath) {
        case .success(let next):
            snapshot = next
            error = ""
        case .failure(let message):
            error = message
        }
    }

    @MainActor private func mutate(ref: String, committed: Bool) async {
        mutating.insert(ref)
        defer { mutating.remove(ref) }
        let result = await CommandemExec.capture(
            commandemPath: model.commandemPath,
            CommandemWeek.mutationArgs(ref: ref, committed: committed), timeout: 35)
        guard result.ok, let data = result.output.data(using: .utf8),
              let next = decodeJSON(CommandemWeek.Snapshot.self, from: data, context: "week mutation") else {
            model.flash(result.stderr.isEmpty ? "Couldn't update Week." : result.stderr)
            return
        }
        snapshot = next
        model.flash(committed ? "Removed \(ref) from Week." : "Committed \(ref) to Week.")
    }
}

private extension View {
    func weekCard() -> some View {
        self.padding(Space.md)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.055),
                           in: RoundedRectangle(cornerRadius: Radius.md))
    }
}
