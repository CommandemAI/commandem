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
        let rolled_from: String?
        let missing: Bool?
        var id: String { ref }
    }

    // Checkpoint is a committed Mission's own `due` date with a state the Go
    // core computed against today's date (week_checkpoints.go). Derived, never
    // stored; this type only renders it.
    struct Checkpoint: Decodable, Identifiable, Equatable {
        let ref: String
        let project: String
        let mission: Int
        let title: String
        let due: String
        let state: String   // upcoming | due_today | overdue | done
        let days: Int
        var id: String { ref }

        static let maxVisible = 6

        // The same short phrase `commandem week` prints: "Nov 3 overdue 1d".
        var label: String {
            let when: String
            switch state {
            case "overdue": when = "overdue \(-days)d"
            case "due_today": when = "due today"
            case "upcoming": when = "in \(days)d"
            default: when = state
            }
            return "\(Self.shortDate(due)) \(when)"
        }

        static func shortDate(_ iso: String) -> String {
            let parts = iso.split(separator: "-")
            let names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
            guard parts.count == 3, let m = Int(parts[1]), (1...12).contains(m), let d = Int(parts[2]) else { return iso }
            return "\(names[m - 1]) \(d)"
        }

        static func visible(_ all: [Checkpoint]) -> (shown: [Checkpoint], hidden: Int) {
            (Array(all.prefix(maxVisible)), max(0, all.count - maxVisible))
        }
    }

    // CheckpointsWire decodes `checkpoints` element by element so one malformed
    // row drops only itself (counted in `dropped`) instead of failing the whole
    // Week decode, the same discipline as TheaterProgressWire.
    struct CheckpointsWire: Decodable, Equatable {
        let rows: [Checkpoint]
        let dropped: Int
        init(from decoder: Decoder) throws {
            var arr = try decoder.unkeyedContainer()
            (rows, dropped) = try decodeLossyArray(Checkpoint.self, from: &arr)
        }
    }

    // PRReviews says how current the PR part of needs_you is. Week serves PRs
    // from a last-good cache and never waits for GitHub; anything but
    // "current" means the Needs-you count may be missing PRs. Never throws:
    // an unreadable block is simply absent.
    struct PRReviews: Equatable {
        let state: String          // current | stale | not_checked
        let note: String
        let failedProjects: [String]
        /// Projects whose lookup keeps failing: listed once, backed off, and they
        /// do not make the whole list partial.
        let problemProjects: [String]
        var isCurrent: Bool { state == "current" }
        var hasProblem: Bool { !failedProjects.isEmpty || !problemProjects.isEmpty }
    }

    struct PRReviewsWire: Decodable, Equatable {
        let value: PRReviews?
        private enum Keys: String, CodingKey { case state, note, failed_projects, problem_projects }
        init(from decoder: Decoder) throws {
            guard let c = try? decoder.container(keyedBy: Keys.self),
                  let state = try? c.decode(String.self, forKey: .state) else { value = nil; return }
            let note = (try? c.decodeIfPresent(String.self, forKey: .note)) ?? ""
            let failed = (try? c.decodeIfPresent([String].self, forKey: .failed_projects)) ?? []
            let problem = (try? c.decodeIfPresent([String].self, forKey: .problem_projects)) ?? []
            value = PRReviews(state: state, note: note, failedProjects: failed, problemProjects: problem)
        }
    }

    struct Finished: Decodable, Identifiable, Equatable {
        let project: String
        let task: String
        let kind: String
        let agent: String?
        let account: String?
        let model: String?
        let reason: String
        let run_id: String?
        let session_id: String?
        let branch: String?
        let roadmap_refs: [String]?
        let graded: String?
        /// The trust state of this run from Go's one rule (additive since
        /// 2026-11-13). Nil on an older CLI.
        var trust: String? = nil
        var trust_state: String? = nil
        var trust_label: String? = nil
        var known_by: String? = nil
        let finished_at: String
        var id: String { run_id ?? "\(project):\(finished_at):\(task)" }
    }

    struct Review: Decodable, Identifiable, Equatable {
        let ref: String
        let project: String
        let mission: Int
        let title: String
        let status: String
        let receipt: Finished?
        var id: String { ref }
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
        /// Rows the decoder could not read (one bad row drops only itself).
        let dropped: Int
        private enum CodingKeys: String, CodingKey { case rows }
        // A section that timed out reaches us empty (or `rows: null` from an
        // older core); degrade to no rows instead of failing the whole Week
        // decode. The snapshot's source_errors says why it is empty.
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            (rows, dropped) = Self.lossy(c, .rows)
        }
        private static func lossy(_ c: KeyedDecodingContainer<CodingKeys>, _ key: CodingKeys) -> ([Row], Int) {
            guard var arr = try? c.nestedUnkeyedContainer(forKey: key),
                  let r = try? decodeLossyArray(Row.self, from: &arr) else { return ([], 0) }
            return r
        }
    }

    struct Digest: Decodable, Equatable {
        let total_commits: Int?
        let active_count: Int?
        let projects: [DigestProject]
        let dropped: Int
        private enum CodingKeys: String, CodingKey { case total_commits, active_count, projects }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            total_commits = try? c.decodeIfPresent(Int.self, forKey: .total_commits)
            active_count = try? c.decodeIfPresent(Int.self, forKey: .active_count)
            if var arr = try? c.nestedUnkeyedContainer(forKey: .projects),
               let r = try? decodeLossyArray(DigestProject.self, from: &arr) {
                (projects, dropped) = r
            } else {
                (projects, dropped) = ([], 0)
            }
        }
    }

    struct DigestProject: Decodable, Equatable {
        let name: String
        let commits: Int
    }

    // TheaterProgress is one cross-project theater's Mission/Campaign
    // rollup -- internal/roadmap.TheaterRollupRow (Go) decoded verbatim.
    // A project whose own Campaigns span more than one theater contributes
    // its full Mission rollup to every theater row it belongs to -- the Go
    // side discloses that rather than deduping it, and this type mirrors
    // it 1:1 rather than re-deriving anything client-side.
    struct TheaterProgress: Decodable, Identifiable, Equatable {
        let theater: String
        let projects: [String]
        let missions_done: Int
        let missions_total: Int
        let campaigns_done: Int
        let campaigns_total: Int
        // Go's own scope labels (additive, internal/roadmap.TheaterRollupRow);
        // rendered verbatim so the two-theater and hidden-lane caveats
        // come from one source. Absent on an older Go binary.
        var mission_scope: String? = nil
        var campaign_scope: String? = nil
        var project_scope: String? = nil
        var id: String { theater }
    }

    // TheaterProgressWire decodes the `theater_progress` array element-by-
    // element (decodeLossyArray), so one malformed theater row -- a shape
    // this build doesn't recognize yet -- drops only that one row instead
    // of failing the whole Week/roadmap decode (the same discipline
    // CommandemProject's own stream array uses). The `Decoder` handed to
    // this type's init(from:) IS the array value living at the enclosing
    // `theater_progress` key, so `unkeyedContainer()` reaches the elements
    // directly -- no nested-container indirection needed, unlike a wrapper
    // decoded from a top-level envelope.
    struct TheaterProgressWire: Decodable, Equatable {
        let rows: [TheaterProgress]
        let dropped: Int
        init(from decoder: Decoder) throws {
            var arr = try decoder.unkeyedContainer()
            (rows, dropped) = try decodeLossyArray(TheaterProgress.self, from: &arr)
        }
    }

    struct Snapshot: Decodable, Equatable {
        let schema_version: Int
        let week: String
        let generated_at: String
        let needs_you: [CommandemInbox.Item]
        let committed: [Commitment]
        // Additive: absent from older cores, [] when nothing is dated.
        let checkpoints: CheckpointsWire?
        let pr_reviews: PRReviewsWire?
        let carryover: [Commitment]?
        let review: [Review]?
        let candidates: [Mission]
        let finished: [Finished]
        let reminders: [HomeRemindersPanel.PReminder]
        let usage: Usage
        let digest: Digest
        let source_ms: [String: Int]
        let source_errors: [String: String]?
        // theater_progress is additive (theater synergy #2's Swift half):
        // absent entirely when no project declares a theater anywhere,
        // never an empty array (mirrors cmd/commandem/week.go's omitempty
        // field). Wrapped in TheaterProgressWire for the lossy per-row
        // decode above; `theaterProgress` is the flattened accessor views
        // read.
        let theater_progress: TheaterProgressWire?

        var theaterProgress: [TheaterProgress] { theater_progress?.rows ?? [] }

        /// Missions offerable to commit, or nil when the committed source is
        /// unavailable (timed out OR failed to load): without it we cannot tell
        /// which are already committed, and offering them would allow committing
        /// twice.
        func agentReadyCandidates() -> [Mission]? {
            if isUnavailable("committed") { return nil }
            let refs = Set(committed.map(\.ref))
            return candidates.filter { !refs.contains($0.ref) }
        }

        /// True when this source cannot be trusted to be complete. Sources that
        /// GATE an action or a claim (committed, carryover, receipts) are
        /// unavailable on ANY source error, including a plain load failure such
        /// as corrupt Week state: an error is not an empty result. Other
        /// sources are unavailable only when the core says they produced no data
        /// (a timeout or empty digest, the "section unavailable" marker); a
        /// merely partial source (e.g. "lower bound", "incomplete") is not.
        func isUnavailable(_ source: String) -> Bool {
            guard let message = source_errors?[source] else { return false }
            if Self.gatingSources.contains(source) { return true }
            return message.contains("section unavailable")
        }

        var checkpointList: [Checkpoint] { checkpoints?.rows ?? [] }
        var checkpointsDropped: Int { checkpoints?.dropped ?? 0 }

        /// The PR cache status, or nil when this core predates it.
        var prStatus: PRReviews? { pr_reviews?.value }
        /// True when the Needs-you count may be missing PR reviews (not checked
        /// yet, or older than the freshness window). A bare number would read
        /// as complete.
        var needsYouPartial: Bool { prStatus.map { !$0.isCurrent } ?? false }

        /// Why a source is unavailable: it ran out of time, or it failed to load.
        /// nil when the source is fine or merely partial.
        func unavailability(_ source: String) -> Unavailability? {
            guard isUnavailable(source), let message = source_errors?[source] else { return nil }
            return message.contains("section unavailable") ? .timedOut : .failed
        }

        enum Unavailability { case timedOut, failed }

        private static let gatingSources: Set<String> = ["committed", "carryover", "receipts"]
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

    static let rolloverArgs = ["week", "--rollover", "--json"]

    static func workDraft(project: String, mission: Int, title: String) -> String {
        "Let's work on roadmap mission \(project)#\(mission): \(title)."
    }

    // ref builds the canonical identity for a Mission draft: the durable
    // "Project@m-xxxxxxxx" form when a stable id is known (matching
    // CommandemWeek.Mission.ref and internal/roadmap.MissionRef.String() on
    // the Go side), else the legacy ordinal "Project#N" fallback for a
    // mission the manifest hasn't stamped an id onto yet.
    static func ref(project: String, stableID: String?, ordinal: Int) -> String {
        stableID.map { "\(project)@\($0)" } ?? "\(project)#\(ordinal)"
    }

    // Extract only the explicit identity emitted by workDraft/ref. The
    // metadata is attached at Send time, so editing away the canonical
    // reference also removes the association rather than leaving a hidden
    // stale link.
    static func workRef(in draft: String) -> String? {
        let markers = ["roadmap mission ", "roadmap phase "]
        guard let start = markers.compactMap({ draft.range(of: $0)?.upperBound }).min(),
              let colon = draft[start...].firstIndex(of: ":") else { return nil }
        let ref = draft[start..<colon].trimmingCharacters(in: .whitespacesAndNewlines)
        return isValidMissionRef(ref) ? ref : nil
    }

    // isValidMissionRef accepts both forms internal/roadmap.ParseRef (Go)
    // does: the durable "Project@m-xxxxxxxx" id, and the legacy ordinal
    // "Project#N". A draft's embedded ref is only treated as an anchor when
    // the Go side (sessiongraph.NormalizeMissionRef, which calls ParseRef)
    // would also accept it -- so the two sides of the anchor contract never
    // drift silently.
    static func isValidMissionRef(_ ref: String) -> Bool {
        if let at = ref.lastIndex(of: "@"), at != ref.startIndex {
            return isValidMissionID(String(ref[ref.index(after: at)...]))
        }
        guard let pound = ref.lastIndex(of: "#"), pound != ref.startIndex,
              let mission = Int(ref[ref.index(after: pound)...]), mission > 0,
              String(mission) == ref[ref.index(after: pound)...] else { return false }
        return true
    }

    // isValidMissionID mirrors validMissionID in internal/roadmap/mission_ref.go:
    // exactly "m-" followed by 8 lowercase-hex characters.
    private static func isValidMissionID(_ id: String) -> Bool {
        guard id.count == 10, id.hasPrefix("m-") else { return false }
        return id.dropFirst(2).allSatisfy { ("0"..."9").contains($0) || ("a"..."f").contains($0) }
    }

    // missionIdentity resolves only the LEGACY "Project#N" form, used today
    // to reopen a Mission by ordinal from a Week Finished receipt's
    // roadmap_refs. It does not yet resolve a durable "Project@m-xxxxxxxx"
    // ref to an ordinal (that needs the project's own mission list, which
    // this call site doesn't have loaded) -- a receipt anchored via the
    // modern form from RoadmapView/NextActionWidget won't show the "Mission"
    // open-button here yet. Known follow-up, not fixed by this change
    // (Mission m-fed79cd3 scoped the anchor plumbing, not this button).
    static func missionIdentity(_ ref: String) -> (project: String, mission: Int)? {
        guard let pound = ref.lastIndex(of: "#"), pound != ref.startIndex,
              let mission = Int(ref[ref.index(after: pound)...]), mission > 0,
              String(mission) == ref[ref.index(after: pound)...] else { return nil }
        return (String(ref[..<pound]), mission)
    }
}

extension CommandemWeek.Commitment {
    private enum CodingKeys: String, CodingKey {
        case ref, project, mission, legacyMission = "phase", title, status, committed_at, rolled_from, missing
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
        rolled_from = try c.decodeIfPresent(String.self, forKey: .rolled_from)
        missing = try c.decodeIfPresent(Bool.self, forKey: .missing)
    }
}

// TheaterProgressRow renders one theater's Mission/Campaign progress bar
// plus a jump into the Plan board. An equatable CHILD STRUCT per the
// render-performance doctrine (CLAUDE.md "any pane holding live state..."):
// `==` compares only `theater` data and excludes the `onOpen` closure by
// design, so a sibling row's data change never invalidates this one.
struct TheaterProgressRow: View, Equatable {
    let theater: CommandemWeek.TheaterProgress
    let onOpen: (String) -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.theater == rhs.theater }

    // Internal (not private) so WeekViewTests can assert the zero-total
    // guard directly rather than only indirectly via a rendered body.
    var fraction: Double {
        theater.missions_total > 0
            ? Double(theater.missions_done) / Double(theater.missions_total)
            : 0
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            VStack(alignment: .leading, spacing: 3) {
                Text(theater.theater).font(.callout.weight(.medium))
                ProgressView(value: fraction)
                    .tint(Color.accentColor)
                    .frame(maxWidth: 180)
            }
            Spacer()
            VStack(alignment: .trailing, spacing: 2) {
                Text("\(theater.missions_done)/\(theater.missions_total) project missions")
                    .font(.caption2).foregroundStyle(.secondary)
                Text("\(theater.campaigns_done)/\(theater.campaigns_total) theater campaigns")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            Button("Plan") { onOpen(theater.theater) }.controlSize(.small)
                .help("Open the Plan board filtered to \(theater.theater)")
        }
        .padding(.vertical, 3)
    }
}

// WeekCheckpointRow: an equatable child struct (value data only) per the
// render-performance doctrine. Color carries state; the text states it too.
struct WeekCheckpointRow: View, Equatable {
    let checkpoint: CommandemWeek.Checkpoint

    private var tint: Color {
        switch checkpoint.state {
        case "overdue": return StatusPalette.bad
        case "due_today": return StatusPalette.warn
        case "done": return StatusPalette.good
        default: return Color.secondary
        }
    }

    var body: some View {
        HStack(spacing: Space.sm) {
            Circle().fill(tint).frame(width: 7, height: 7)
            Text(checkpoint.label).font(.callout.monospacedDigit()).foregroundStyle(tint)
            Text(checkpoint.title).font(.callout).lineLimit(1)
            Text(checkpoint.project).font(.caption2).foregroundStyle(.secondary)
            Spacer(minLength: 0)
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

struct WeekView: View {
    let model: CommandemModel
    let onOpenProject: (String) -> Void
    let onOpenMission: (String, Int) -> Void
    let onWorkMission: (String, Int, String) -> Void
    let onOpenSession: (String, String, String, String) -> Void
    let onOpenReceipt: (String) -> Void
    // onOpenTheater is invoked with a theater name when the user taps
    // "Plan" on a theater progress row; the caller (CommandemWindow) scopes
    // the Plan board to it (RoadmapBoardView's own `commandem.plan.theater`
    // AppStorage key -- the exact filter the Plan board's own theater rail
    // already writes on tap, so this reuses that seam rather than inventing
    // a second one) and opens it.
    let onOpenTheater: (String) -> Void
    private let preview: CommandemWeek.Snapshot?

    @State private var snapshot: CommandemWeek.Snapshot?
    @State private var loading = true
    @State private var error = ""
    @State private var mutating: Set<String> = []

    init(model: CommandemModel,
         onOpenProject: @escaping (String) -> Void,
         onOpenMission: @escaping (String, Int) -> Void,
         onWorkMission: @escaping (String, Int, String) -> Void,
         onOpenSession: @escaping (String, String, String, String) -> Void,
         onOpenReceipt: @escaping (String) -> Void,
         onOpenTheater: @escaping (String) -> Void = { _ in },
         preview: CommandemWeek.Snapshot? = nil) {
        self.model = model
        self.onOpenProject = onOpenProject
        self.onOpenMission = onOpenMission
        self.onWorkMission = onWorkMission
        self.onOpenSession = onOpenSession
        self.onOpenReceipt = onOpenReceipt
        self.onOpenTheater = onOpenTheater
        self.preview = preview
        _snapshot = State(initialValue: preview)
        _loading = State(initialValue: preview == nil)
    }

    private func down(_ source: String) -> Bool { snapshot?.isUnavailable(source) ?? false }

    private func unavailableLine(_ source: String, extra: String? = nil) -> some View {
        Label(extra ?? CommandemWeek.unavailableText(source, snapshot?.unavailability(source)),
              systemImage: "exclamationmark.triangle")
            .font(.callout).foregroundStyle(StatusPalette.warn).padding(.vertical, 3)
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
                        if !snapshot.checkpointList.isEmpty || snapshot.source_errors?["checkpoints"] != nil
                            || snapshot.checkpointsDropped > 0 {
                            checkpointsSection(snapshot)
                        }
                        if !snapshot.theaterProgress.isEmpty {
                            theaterProgressSection(snapshot.theaterProgress)
                        }
                        if let errors = snapshot.source_errors, !errors.isEmpty {
                            sourceErrors(errors)
                        }
                        needsYou(snapshot.needs_you)
                        committed(snapshot.committed)
                        if !(snapshot.carryover ?? []).isEmpty {
                            carryover(snapshot.carryover ?? [])
                        }
                        weeklyReview(snapshot.review ?? [])
                        agentReady(snapshot.agentReadyCandidates())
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
                if s.isUnavailable("digest") || s.digest.active_count == nil || s.digest.total_commits == nil {
                    Text("Commit summary unavailable").font(.caption).foregroundStyle(StatusPalette.warn)
                } else {
                    Text("\(s.digest.active_count ?? 0) active projects · \(s.digest.total_commits ?? 0) commits"
                         + (s.digest.dropped > 0 ? " · \(s.digest.dropped) project row(s) unreadable" : ""))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer()
            metric("Needs you", s.isUnavailable("inbox") ? nil : s.needs_you.count, color: StatusPalette.warn,
                   partial: s.needsYouPartial ? s.prStatus?.note : nil)
            metric("Committed", s.isUnavailable("committed") ? nil : s.committed.count, color: Color.accentColor)
            metric("Finished", s.isUnavailable("receipts") ? nil : s.finished.count, color: StatusPalette.good)
            Button { Task { await refresh() } } label: {
                Image(systemName: "arrow.clockwise")
            }
            .buttonStyle(.borderless).disabled(loading).help("Refresh Week")
        }
    }

    private func metric(_ label: String, _ value: Int?, color: Color, partial: String? = nil) -> some View {
        VStack(alignment: .trailing, spacing: 2) {
            // A count that may be missing items carries a "+" and says why on
            // hover; a bare number would read as complete.
            Text(value.map { partial == nil ? String($0) : "\($0)+" } ?? "-")
                .font(.title3.bold().monospacedDigit()).foregroundStyle(color)
                .help(partial ?? "")
            Text(label).font(.caption2).foregroundStyle(.secondary)
        }
        .frame(minWidth: 62, alignment: .trailing)
    }

    private func sourceErrors(_ errors: [String: String]) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Label("Some Week sources could not load", systemImage: "exclamationmark.triangle.fill")
                .font(.callout.weight(.semibold)).foregroundStyle(StatusPalette.warn)
            ForEach(errors.keys.sorted(), id: \.self) { key in
                Text("\(CommandemWeek.sourceNoun(key)): \(errors[key] ?? "Unknown error")")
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

    // theaterProgressSection renders one compact row per theater (a short,
    // shallow list -- a handful of theaters at most -- so the render-
    // performance doctrine's "scrolled region is a document" rule does not
    // apply here; see CLAUDE.md's EXCEPTIONS paragraph). The section is
    // never shown when snapshot.theaterProgress is empty (checked by the
    // caller before calling this), so a fleet with no theaters declared
    // sees no new UI at all.
    private func theaterProgressSection(_ rows: [CommandemWeek.TheaterProgress]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Theaters", count: rows.count, icon: "theatermasks",
                          subtitle: rows.first?.mission_scope == nil
                            ? "Missions: all of each member project's. Campaigns: only those declaring the theater."
                            : "Counts use different scopes.")
            if let first = rows.first, let m = first.mission_scope {
                Text("Missions: \(m). Campaigns: \(first.campaign_scope ?? "only Campaigns that declare this theater"). Projects: \(first.project_scope ?? "registered projects").")
                    .font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(rows) { row in
                TheaterProgressRow(theater: row, onOpen: onOpenTheater)
            }
        }
        .weekCard()
    }

    // One short, shallow line per checkpoint (capped, no per-row state or
    // actions), so the render-performance doctrine's short-list exception holds.
    private func checkpointsSection(_ snapshot: CommandemWeek.Snapshot) -> some View {
        let all = snapshot.checkpointList
        let split = CommandemWeek.Checkpoint.visible(all)
        let unavailable = snapshot.isUnavailable("checkpoints")
        return VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Checkpoints", count: unavailable ? 0 : all.count, icon: "flag",
                          subtitle: "Due dates on committed Missions")
            if unavailable {
                unavailableLine("checkpoints")
            } else {
                ForEach(split.shown) { WeekCheckpointRow(checkpoint: $0) }
                if split.hidden > 0 {
                    Text("+\(split.hidden) more with due dates").font(.caption).foregroundStyle(.secondary)
                }
                // Partial, not unavailable: say what was skipped, never nothing.
                if let note = snapshot.source_errors?["checkpoints"] {
                    Text(note).font(.caption).foregroundStyle(StatusPalette.warn)
                }
                if snapshot.checkpointsDropped > 0 {
                    Text("\(snapshot.checkpointsDropped) checkpoint(s) could not be read")
                        .font(.caption).foregroundStyle(StatusPalette.warn)
                }
            }
        }
        .weekCard()
    }

    private func needsYou(_ items: [CommandemInbox.Item]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Needs you", count: items.count, icon: "person.crop.circle.badge.exclamationmark",
                          subtitle: "Judgment before more agent work")
            if down("inbox") { unavailableLine("inbox") } else if items.isEmpty { emptyLine(snapshot?.needsYouPartial == true ? "Nothing waiting among what was checked." : "Nothing is waiting for you.") }
            if let pr = snapshot?.prStatus, !pr.isCurrent || pr.hasProblem {
                // Not a warning banner: PRs come from a cache and the next
                // open picks up the refresh. Only a failed refresh is amber.
                Label(pr.note, systemImage: pr.hasProblem ? "exclamationmark.triangle" : "clock")
                    .font(.caption)
                    .foregroundStyle(pr.hasProblem ? StatusPalette.warn : Color.secondary)
            }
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
            if down("committed") { unavailableLine("committed") } else if items.isEmpty { emptyLine("Commit an agent-ready mission below to shape the week.") }
            ForEach(Array(items.prefix(12))) { item in
                HStack(spacing: Space.sm) {
                    Image(systemName: item.missing == true ? "questionmark.diamond" : "circle.inset.filled")
                        .foregroundStyle(item.missing == true ? StatusPalette.warn : Color.accentColor)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.callout).lineLimit(2)
                        Text(([item.ref, item.missing == true ? "mission moved or missing" : item.status ?? "planned"]
                            + (item.rolled_from.map { ["rolled from \($0)"] } ?? [])).joined(separator: " · "))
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

    private func carryover(_ items: [CommandemWeek.Commitment]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(alignment: .firstTextBaseline, spacing: 7) {
                Image(systemName: "arrow.forward.to.line").foregroundStyle(StatusPalette.warn)
                Text("Carry forward").font(.headline)
                Text("\(items.count)").font(.caption2.monospacedDigit())
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(StatusPalette.warn.opacity(0.14), in: Capsule())
                Text("Unfinished commitments from the prior ISO week")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("Roll all forward") { Task { await rollover() } }
                    .controlSize(.small).disabled(loading)
            }
            ForEach(Array(items.prefix(8))) { item in
                HStack(spacing: Space.sm) {
                    Image(systemName: "circle.dashed").foregroundStyle(StatusPalette.warn)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.callout).lineLimit(2)
                        Text("\(item.ref) · \(item.status ?? "unfinished")")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Open") { onOpenMission(item.project, item.mission) }
                        .controlSize(.small)
                }
            }
        }
        .weekCard()
    }

    private func weeklyReview(_ items: [CommandemWeek.Review]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Evidence review", count: items.count, icon: "checkmark.seal.text.page",
                          subtitle: "Every commitment names what its completion evidence proves")
            if down("committed") { unavailableLine("committed") } else if down("receipts") { unavailableLine("receipts") } else if items.isEmpty { emptyLine("Commit work to Week to review its outcome here.") }
            ForEach(Array(items.prefix(12))) { item in
                HStack(spacing: Space.sm) {
                    let shown = WeekReviewPresentation.display(item)
                    Image(systemName: shown.icon).foregroundStyle(shown.color).help(shown.help)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.title).font(.callout).lineLimit(2)
                        Text(shown.detail)
                            .font(.caption2).foregroundStyle(shown.warn ? StatusPalette.warn : .secondary)
                            .help(shown.help)
                    }
                    Spacer()
                    Button("Mission") { onOpenMission(item.project, item.mission) }.controlSize(.small)
                        .disabled(WeekReviewStatusVocab(rawValue: item.status) == .missing)
                    if let receipt = item.receipt,
                       let sessionID = receipt.session_id, !sessionID.isEmpty {
                        Button("Chat") {
                            onOpenSession(receipt.project, sessionID,
                                          receipt.agent ?? "claude", receipt.account ?? "default")
                        }
                        .controlSize(.small)
                        .help("Open the exact conversation linked to this Mission")
                    }
                    if let runID = item.receipt?.run_id, !runID.isEmpty {
                        Button(ProductWorkspace.replay.title) { onOpenReceipt(runID) }.controlSize(.small)
                    }
                }
                .padding(.vertical, 3)
            }
        }
        .weekCard()
    }

    @ViewBuilder private func agentReady(_ offered: [CommandemWeek.Mission]?) -> some View {
        let items = offered ?? []
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Agent-ready", count: items.count, icon: "bolt.horizontal.circle",
                          subtitle: "Now and Next missions available to commit")
            if offered == nil { unavailableLine("committed", extra: "Committed Missions could not be read, so Agent-ready cannot tell what is already committed.") } else if down("roadmap") { unavailableLine("roadmap") } else if items.isEmpty { emptyLine("Every active candidate is already committed.") }
            ForEach(Array(items.prefix(16))) { item in
                HStack(spacing: Space.sm) {
                    // Routes through the ONE shared MissionStatusPalette
                    // (AppTheme.swift, Mission m-fed79cd3) -- this view used
                    // to special-case only "now" against StatusPalette.good,
                    // one of five mutually inconsistent per-view mappings the
                    // design doc's audit found; "next" now also reads
                    // distinctly from "later" here, matching every other view.
                    Text(item.status.uppercased()).font(.caption2.weight(.bold))
                        .foregroundStyle(MissionStatusPalette.color(item.status))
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
                Text("Showing 16 of \(items.count). Open Plan for the full fleet.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .weekCard()
    }

    private func finished(_ items: [CommandemWeek.Finished]) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            sectionHeader("Finished", count: items.count, icon: "flag.checkered",
                          subtitle: "Runs that finished in the last 7 days, each with what checked it")
            if down("receipts") { unavailableLine("receipts") } else if items.isEmpty { emptyLine("No finished runs recorded yet.") }
            ForEach(Array(items.prefix(10))) { item in
                HStack(spacing: Space.sm) {
                    // The glyph is the run's trust state from Go, not a
                    // green check for having finished.
                    let trust = WeekReviewPresentation.trust(item)
                    TrustGlyphView(trust: trust.trust, state: trust.state, label: trust.label)
                        .help(trust.help)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.task).font(.callout).lineLimit(2)
                        Text(([trust.label, item.project, item.model].compactMap { $0 }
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
                    if let sessionID = item.session_id, !sessionID.isEmpty {
                        Button("Chat") {
                            onOpenSession(item.project, sessionID,
                                          item.agent ?? "claude", item.account ?? "default")
                        }
                        .controlSize(.small)
                        .help("Open the exact conversation linked to this receipt")
                    }
                    if let runID = item.run_id, !runID.isEmpty {
                        Button(ProductWorkspace.replay.title) { onOpenReceipt(runID) }.controlSize(.small)
                    } else if item.session_id?.isEmpty != false {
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
            if down("usage") { unavailableLine("usage") }
            if let dropped = snapshot?.usage.dropped, dropped > 0 {
                Label("\(dropped) capacity row(s) could not be read", systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(StatusPalette.warn)
            }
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

    @MainActor private func rollover() async {
        loading = true
        defer { loading = false }
        let result = await CommandemExec.capture(
            commandemPath: model.commandemPath, CommandemWeek.rolloverArgs, timeout: 35)
        guard result.ok, let data = result.output.data(using: .utf8),
              let next = decodeJSON(CommandemWeek.Snapshot.self, from: data, context: "week rollover") else {
            model.flash(result.stderr.isEmpty ? "Couldn't roll Week commitments forward." : result.stderr)
            return
        }
        snapshot = next
        model.flash("Rolled unfinished commitments into \(next.week).")
    }
}

private extension View {
    func weekCard() -> some View {
        self.padding(Space.md)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.055),
                           in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

extension CommandemWeek {
    /// Plain nouns for the source keys the core uses.
    static func sourceNoun(_ source: String) -> String {
        switch source {
        case "inbox": return "Needs you"
        case "committed": return "Committed Missions"
        case "carryover": return "Carried-over Missions"
        case "roadmap": return "Agent-ready Missions"
        case "receipts": return "Finished work"
        case "usage": return "Capacity"
        case "digest": return "The commit summary"
        case "checkpoints": return "Checkpoints"
        default: return source.capitalized
        }
    }

    /// "<Noun> did not finish in time" for a timeout, "<Noun> could not be read"
    /// for a load failure; either way it is not an empty result.
    static func unavailableText(_ source: String, _ why: CommandemWeek.Snapshot.Unavailability?) -> String {
        let noun = sourceNoun(source)
        switch why {
        case .timedOut: return "\(noun) did not finish in time. This is not an empty result."
        default: return "\(noun) could not be read. This is not an empty result."
        }
    }
}

/// What one Week review row and one Finished row show. Pure, so tests pin
/// it. The frozen review status "verified" (`WeekReviewStatusVocab.linkedRun`)
/// only says a run is linked; the word and glyph for that run come from the
/// trust fields Go put on its receipt (the same rule as the Mission card).
///
/// Trigger: branch audit 2026-11-13. This row read "Verified by receipt"
/// with a green seal for any done commitment with a linked run, whatever
/// checked that run.
enum WeekReviewPresentation {
    struct Trust: Equatable {
        var trust: String
        var state: String?
        var label: String
        var help: String
    }

    struct Display: Equatable {
        var icon: String
        var color: Color
        var detail: String
        var help: String
        var warn = false
    }

    /// The trust state Go reported for a receipt, or "Trust not reported"
    /// for a CLI that sent none. Nothing is inferred from `graded`.
    static func trust(_ r: CommandemWeek.Finished) -> Trust {
        guard let state = r.trust_state, !state.isEmpty else {
            return Trust(trust: MissionTrustVocab.unknown.rawValue, state: nil,
                         label: ReceiptTrustFallback.label, help: ReceiptTrustFallback.knownBy)
        }
        let word = r.trust ?? MissionTrustVocab.unknown.rawValue
        let label = TrustGlyph.label(for: word, goLabel: r.trust_label)
        return Trust(trust: word, state: state, label: label,
                     help: TrustGlyph.hoverText(label: label, knownBy: r.known_by, fallback: label))
    }

    static func display(_ item: CommandemWeek.Review) -> Display {
        switch WeekReviewStatusVocab(rawValue: item.status) {
        case .linkedRun:
            guard let receipt = item.receipt else {
                return Display(icon: "questionmark.circle", color: .secondary,
                               detail: "A run is linked, but its receipt was not sent", help: "")
            }
            let t = trust(receipt)
            let glyph = TrustGlyph.forState(t.state, trust: t.trust)
            return Display(icon: TrustGlyph.systemImage(for: glyph.shape), color: glyph.color,
                           detail: t.label + " · run \(receipt.run_id ?? "unknown")"
                               + (receipt.branch.map { " · \($0)" } ?? ""),
                           help: t.help)
        case .noReceipt:
            return Display(icon: "exclamationmark.triangle.fill", color: StatusPalette.warn,
                           detail: "Done in the roadmap · no exact receipt is linked", help: "", warn: true)
        case .notChecked:
            return Display(icon: "questionmark.circle", color: Color.accentColor,
                           detail: "Not checked · receipts could not be read in time", help: "")
        case .missing:
            return Display(icon: "questionmark.diamond.fill", color: StatusPalette.warn,
                           detail: "Mission moved or no longer resolves", help: "")
        case .unfinished, nil:
            return Display(icon: "circle.dashed", color: Color.accentColor,
                           detail: "Unfinished · remains committed until you remove or complete it", help: "")
        }
    }
}
