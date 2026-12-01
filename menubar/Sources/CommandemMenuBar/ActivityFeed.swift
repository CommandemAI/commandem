import SwiftUI

// The home news-feed: a cross-project activity stream (commits, agent runs,
// check transitions, deploys) with LOCAL comments, like a project-history
// timeline. Fetches `commandem activity --json`; a comment shells `commandem
// comment`. Rows are Equatable child structs (the render-perf doctrine,
// ChatMessageRow pattern) so a reload or a keystroke in one composer
// re-renders only what changed, not the whole feed.
//
// Visual identity: every row leads with the PROJECT'S avatar (emoji / color /
// monogram, resolved Go-side) badged with a colored KIND pip, over a leading
// status stripe -- so the feed scans as a colorful timeline, not a wall of
// gray text. Events are grouped under day separators (Today / Yesterday / date).
struct ActivityFeedView: View {
    let model: CommandemModel
    /// Snapshot/preview seed. The harness previously hand-built feed ROWS,
    /// which meant the real view -- its chips, its curation fold, its empty
    /// states -- appeared in no snapshot at all and could regress unseen.
    var fixture: [CommandemActivity.Event]? = nil
    @State private var events: [CommandemActivity.Event] = []
    @State private var loading = true
    // Exactly one event's inline composer is open at a time (feed-level state),
    // so we never mount N live text fields.
    @State private var commentingOn: String?
    @State private var detailEvent: CommandemActivity.Event? // tapped item -> detail sheet

    // CUSTOMIZATION, and it PERSISTS. This was a transient single-select
    // filter: you could look at one kind at a time and the choice reset the
    // moment the view remounted. A preference that forgets is not a
    // preference -- if you never want check noise in your feed, you had to
    // re-say so every time you opened it.
    //
    // Two independent knobs, because they answer different questions.
    // hiddenKinds is "never show me these" (durable taste). signalOnly is
    // "curate the kinds I do want down to what matters" (a per-session
    // reading mode that still persists, since it is also taste).
    @AppStorage("commandem.feed.hiddenKinds") private var hiddenKindsRaw = ""
    @AppStorage("commandem.feed.signalOnly") private var signalOnly = true

    // Significance filtering (owner request 2026-10-20), on top of the
    // existing kind-hiding/signal curation above: a THIRD, orthogonal knob
    // over the classification `ActivitySignificance` already computes.
    // Client-side only -- a parallel Go lane is adding matching CLI flags,
    // but this filter never depends on them. Default is "All" + maintenance
    // shown-but-collapsed, i.e. byte-identical to the behavior already
    // built, so upgrading never silently narrows anyone's feed.
    @AppStorage("commandem.feed.significanceFilter") private var significanceFilterRaw = ActivitySignificanceFilter.all.rawValue
    @AppStorage("commandem.feed.showMaintenance") private var showMaintenance = true
    // Empty = every project. Home-only (the project-news region is already
    // scoped to one project, so it has no equivalent knob).
    @AppStorage("commandem.feed.projectFilter") private var projectFilterRaw = ""

    private var significanceFilter: ActivitySignificanceFilter {
        ActivitySignificanceFilter(rawValue: significanceFilterRaw) ?? .all
    }

    /// Every project name present in the CURRENT fetch, sorted -- the
    /// per-project filter's menu options. Derived from `events`, not a
    /// separate fetch; cheap (at most a few dozen entries) and recomputed
    /// only when the feed itself reloads, not on a hot path.
    private var projectsInFeed: [String] {
        Array(Set(events.map(\.project))).sorted()
    }

    private var hiddenKinds: Set<String> {
        Set(hiddenKindsRaw.split(separator: ",").map(String.init)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty })
    }

    private func toggleKind(_ k: String) {
        var h = hiddenKinds
        if h.contains(k) { h.remove(k) } else { h.insert(k) }
        hiddenKindsRaw = h.sorted().joined(separator: ",")
    }

    /// Every kind the feed can render. Not private: the chip row is built from
    /// it, and a test pins that a hidden kind always has a chip to come back
    /// through -- a preference you cannot reach is a trap.
    static let kindOrder = ["commit", "run", "check", "deploy", "instruction_change"]

    // Curate to the signal. A feed spanning many repos is mostly routine check
    // polling (a check that merely started, or is still passing) -- noise. What
    // is worth a glance: a failure, a recovery, a deploy, a finished agent run,
    // or a commit. Applied ONLY to the default all-kinds view; picking a kind
    // chip shows every event of that kind (you asked for it).
    private func isSignificant(_ e: CommandemActivity.Event) -> Bool {
        switch e.kind {
        case "commit", "run", "deploy":
            return true
        case "check":
            if e.ok == false { return true }            // a failure
            let t = e.title.lowercased()
            return t.contains("recover") || t.contains("fail") || t.contains("error")
        default:
            return true
        }
    }

    /// The visible feed, as a PURE function of the events and the two prefs --
    /// so the customization has a contract a test can hold, rather than only a
    /// look someone eyeballs once.
    static func visible(_ events: [CommandemActivity.Event],
                        hidden: Set<String>, signalOnly: Bool,
                        significant: (CommandemActivity.Event) -> Bool)
        -> (shown: [CommandemActivity.Event], curated: Int) {
        let byKind = events.filter { !hidden.contains($0.kind) }
        guard signalOnly else { return (byKind, 0) }
        let shown = byKind.filter(significant)
        return (shown, byKind.count - shown.count)
    }

    /// The SECOND, orthogonal filter stage: significance selection + the
    /// maintenance toggle + an optional per-project scope, applied AFTER
    /// `visible()`'s kind-hiding/signal curation. Pure, so the composed
    /// behavior (including "All + maintenance shown" being a no-op, byte-
    /// identical to pre-filter behavior) has a contract a test can hold.
    static func applySignificanceFilter(_ events: [CommandemActivity.Event],
                                        filter: ActivitySignificanceFilter,
                                        showMaintenance: Bool,
                                        project: String) -> [CommandemActivity.Event] {
        events.filter { e in
            (project.isEmpty || e.project == project)
                && filter.admits(e.classifiedSignificance, showMaintenance: showMaintenance)
        }
    }

    /// Folds consecutive MAINTENANCE-classified events of the SAME KIND, on
    /// the SAME day, into one collapsed summary row -- the "12 maintenance
    /// commits" row that expands in place. A feature/attention event, a kind
    /// change, or a day boundary always breaks a run (a maintenance group
    /// must never swallow a day separator), and a lone maintenance event
    /// never collapses by itself -- "1 maintenance commit" is not a
    /// simplification. Pure, so the collapse has a contract a test can hold.
    static func groupedForDisplay(_ events: [CommandemActivity.Event]) -> [ActivityFeedRow] {
        var out: [ActivityFeedRow] = []
        var run: [CommandemActivity.Event] = []
        func flush() {
            if run.count > 1 { out.append(.maintenanceGroup(kind: run[0].kind, events: run)) }
            else if let only = run.first { out.append(.single(only)) }
            run = []
        }
        for e in events {
            // `run` can hold a single NON-maintenance event too (the pending
            // buffer before it flushes as its own `.single` row), so the
            // "same kind" / "same day" checks alone are not enough --
            // without this, a lone feature event sitting in `run` could be
            // wrongly absorbed into the NEXT maintenance event's group.
            let continuesRun = e.classifiedSignificance == .maintenance
                && run.last?.classifiedSignificance == .maintenance
                && run.last?.kind == e.kind
                && run.last.map { dayKey($0.ts) == dayKey(e.ts) } == true
            if continuesRun { run.append(e) } else { flush(); run = [e] }
        }
        flush()
        return out
    }

    var body: some View {
        let split = Self.visible(events, hidden: hiddenKinds,
                                 signalOnly: signalOnly, significant: isSignificant)
        let shown = split.shown
        let hiddenCount = split.curated
        let filtered = Self.applySignificanceFilter(shown, filter: significanceFilter,
                                                     showMaintenance: showMaintenance,
                                                     project: projectFilterRaw)
        return VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                SectionHeader("Feed")
                Spacer()
                Button { Task { await reload() } } label: {
                    Image(systemName: "arrow.clockwise").font(.caption)
                }
                .buttonStyle(.borderless)
                .help("Refresh the feed")
            }

            if !events.isEmpty { combinedFilterRow }

            if loading && events.isEmpty {
                ProgressView().controlSize(.small)
            } else if events.isEmpty {
                Text("No recent activity across your projects yet.")
                    .foregroundStyle(.secondary).font(.callout)
            } else if shown.isEmpty {
                if signalOnly {
                    // Events exist, but they're all routine -- a calm day.
                    Text("Nothing notable right now.")
                        .foregroundStyle(.secondary).font(.callout)
                    if hiddenCount > 0 { showAllButton(hiddenCount) }
                } else {
                    Text(hiddenKinds.isEmpty ? "No events in the feed."
                         : "No events to show. \(hiddenKinds.count) event type(s) are hidden.")
                        .foregroundStyle(.secondary).font(.callout)
                }
            } else if filtered.isEmpty {
                // The kind/signal curation above left events, but the
                // significance/project filter excludes all of them --
                // distinct from "Nothing notable" so a "0 of N" state is
                // never confused with a quiet day.
                Text("No events match this filter.")
                    .foregroundStyle(.secondary).font(.callout)
                resetSignificanceFilterButton
            } else {
                let rows = Self.groupedForDisplay(filtered)
                ForEach(Array(rows.enumerated()), id: \.element.id) { idx, row in
                    if idx == 0 || Self.dayKey(row.ts) != Self.dayKey(rows[idx - 1].ts) {
                        DaySeparator(label: Self.dayLabel(row.ts))
                            .padding(.top, idx == 0 ? 0 : Space.sm)
                    }
                    switch row {
                    case .single(let e):
                        ActivityEventRow(
                            event: e,
                            avatar: avatarFields(for: e.project),
                            isComposing: commentingOn == e.id,
                            onOpenDetail: { detailEvent = e },
                            onStartComment: { commentingOn = e.id },
                            onCancelComment: { if commentingOn == e.id { commentingOn = nil } },
                            onSubmitComment: { text in Task { await submit(eventID: e.id, text: text) } })
                            // .equatable() makes SwiftUI actually CALL the row's ==
                            // (which excludes the closures) -- without it the fresh
                            // per-parent-render closures defeat the default diff and
                            // every row re-renders on every parent pass. The live
                            // harness caught this as a 120x/s ActivityEventRow storm
                            // under real data (60 events); the fixture set was too
                            // small to trip it.
                            .equatable()
                    case .maintenanceGroup(let kind, let events):
                        MaintenanceGroupRow(kind: kind, events: events, onOpenDetail: { detailEvent = $0 })
                            .equatable()
                    }
                }
                // Fold routine updates away by default; let the user expand them.
                if signalOnly, hiddenCount > 0 {
                    showAllButton(hiddenCount)
                } else if !signalOnly {
                    Button { signalOnly = true } label: {
                        Label("Show less", systemImage: "chevron.up").font(.caption2)
                    }
                    .buttonStyle(.borderless).foregroundStyle(.secondary)
                }
            }
        }
        .task { await reload() }
        .sheet(item: $detailEvent) { ev in
            ActivityDetailView(event: ev,
                               workingDir: workingDir(for: ev.project),
                               onClose: { detailEvent = nil },
                               commandemPath: model.commandemPath,
                               onChanged: { Task { await reload() } })
        }
    }

    // ONE merged filter row (owner feedback 2026-10-20: two stacked rows --
    // kind chips and the significance pills -- read as clutter). LEFT: the
    // significance segments + the maintenance toggle, the controls reached
    // for most often. RIGHT: a single "Filter" menu pill holding everything
    // else (kind show/hide, curation mode, project scope), badged with a
    // count when kinds have been narrowed. Every control is a plain
    // Button/Menu, never a SwiftUI Picker -- the render doctrine: a Picker
    // is an AppKitPopUpAdaptor re-synced on every eager build, expensive in
    // a view that re-renders on every feed poll.
    private var combinedFilterRow: some View {
        HStack(spacing: 6) {
            ForEach(ActivitySignificanceFilter.allCases, id: \.self) { f in
                significancePill(f)
            }
            maintenanceToggle
            Spacer(minLength: 0)
            filterMenu
        }
    }

    private func significancePill(_ f: ActivitySignificanceFilter) -> some View {
        let on = significanceFilter == f
        return Button { significanceFilterRaw = f.rawValue } label: {
            Text(f.label).font(.caption2)
                .padding(.horizontal, 8).padding(.vertical, 3)
                .background(on ? Color.accentColor : Color.secondary.opacity(0.12), in: Capsule())
                .foregroundStyle(on ? Color.white : .secondary)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? [.isSelected] : [])
        .help("Show: \(f.label)")
    }

    private var maintenanceToggle: some View {
        Button { showMaintenance.toggle() } label: {
            Text("Show maintenance").font(.caption2)
                .padding(.horizontal, 8).padding(.vertical, 3)
                .background(showMaintenance ? Color.secondary.opacity(0.12) : Color.clear, in: Capsule())
                .foregroundStyle(showMaintenance ? Color.secondary : Color.secondary.opacity(0.5))
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(showMaintenance ? [.isSelected] : [])
        .help(showMaintenance ? "Routine maintenance commits are shown, collapsed, under All"
              : "Routine maintenance commits are hidden")
    }

    // A TEXT checkmark, not an SF Symbol: a Menu builds its content eagerly,
    // and a `systemImage:` label inside that content resolves an uncached
    // per-item accessibility description on every evaluation (storm class 9;
    // see RenderStormGuardTests.testMenuContentAvoidsSymbolLabelsEverywhere,
    // and ChatComposerClusters.menuItemLabel for the established pattern).
    private func filterMenuItemLabel(_ title: String, selected: Bool) -> Text {
        Text(selected ? "✓ \(title)" : "   \(title)")
    }

    /// Kind show/hide, curation mode, and the project scope, all under one
    /// menu pill. The pill's own label carries a count badge once a kind
    /// has been hidden, so the narrowing is visible without opening it.
    private var filterMenu: some View {
        Menu {
            ForEach(ActivityFeedView.kindOrder, id: \.self) { k in
                let count = events.filter { $0.kind == k }.count
                Button { toggleKind(k) } label: {
                    filterMenuItemLabel("\(ActivityKind.label(for: k)) (\(count))", selected: !hiddenKinds.contains(k))
                }
            }
            Divider()
            Button { signalOnly.toggle() } label: {
                filterMenuItemLabel("Signal only (hide routine checks)", selected: signalOnly)
            }
            if projectsInFeed.count > 1 {
                Divider()
                Button { projectFilterRaw = "" } label: {
                    filterMenuItemLabel("All projects", selected: projectFilterRaw.isEmpty)
                }
                ForEach(projectsInFeed, id: \.self) { p in
                    Button { projectFilterRaw = p } label: {
                        filterMenuItemLabel(p, selected: projectFilterRaw == p)
                    }
                }
            }
        } label: {
            HStack(spacing: 3) {
                Text("Filter").font(.caption2)
                if !hiddenKinds.isEmpty {
                    Text("\(hiddenKinds.count)").font(.caption2.monospacedDigit())
                        .padding(.horizontal, 4).padding(.vertical, 1)
                        .background(Color.white.opacity(0.3), in: Capsule())
                }
            }
            .padding(.horizontal, 8).padding(.vertical, 3)
            .background(isFilterNarrowed ? Color.accentColor : Color.secondary.opacity(0.12), in: Capsule())
            .foregroundStyle(isFilterNarrowed ? Color.white : .secondary)
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help("Filter by kind, curation mode, or project")
    }

    /// Whether the Filter pill itself (kinds/signal/project -- NOT the
    /// significance segments, which have their own always-visible pills)
    /// differs from its defaults, so the pill can show it's narrowed even
    /// before the menu is opened.
    private var isFilterNarrowed: Bool {
        !hiddenKinds.isEmpty || !projectFilterRaw.isEmpty || !signalOnly
    }

    private var resetSignificanceFilterButton: some View {
        Button {
            significanceFilterRaw = ActivitySignificanceFilter.all.rawValue
            showMaintenance = true
            projectFilterRaw = ""
        } label: {
            Label("Reset filter", systemImage: "xmark.circle").font(.caption2)
        }
        .buttonStyle(.borderless).foregroundStyle(.secondary)
    }

    // The reveal-the-routine-updates affordance, shown when curation hid some.
    private func showAllButton(_ hidden: Int) -> some View {
        Button { signalOnly = false } label: {
            Label("Show \(hidden) routine update\(hidden == 1 ? "" : "s")",
                  systemImage: "chevron.down").font(.caption2)
        }
        .buttonStyle(.borderless).foregroundStyle(.secondary)
        .help("Include routine check activity that's folded away by default")
    }

    private func workingDir(for project: String) -> String? {
        model.projects.first(where: { $0.name == project })?.workingDir
    }

    // Resolve a project's avatar identity for the feed row. Nil-safe: an event
    // for an untracked/older project degrades to a monogram of its name.
    private func avatarFields(for project: String) -> AvatarFields {
        if let p = model.projects.first(where: { $0.name == project }) {
            return AvatarFields(emoji: p.iconEmoji, colorHex: p.iconColor,
                                monogram: p.monogram ?? String(project.prefix(1)).uppercased())
        }
        return AvatarFields(emoji: nil, colorHex: nil,
                            monogram: String(project.prefix(1)).uppercased())
    }

    private func reload() async {
        if let fixture {
            events = fixture
            loading = false
            return
        }
        if events.isEmpty { loading = true }
        // Fetch a wider window than we paint: the default view curates down to
        // the signal, so a larger pull keeps enough notable events on screen.
        let fresh = await CommandemActivity.recent(commandemPath: model.commandemPath, limit: 60) ?? []
        loading = false
        if fresh != events { events = fresh } // assign only on change (poll doctrine)
    }

    private func submit(eventID: String, text: String) async {
        let ok = await CommandemActivity.comment(commandemPath: model.commandemPath,
                                               eventID: eventID, text: text)
        commentingOn = nil
        if ok { await reload() }
    }

    // Day-bucket helpers: group the newest-first stream under Today / Yesterday
    // / a short date. dayKey is a stable yyyy-ddd bucket; dayLabel is the shown
    // header. Both parse the ISO ts, falling back to its date prefix.
    static func dayKey(_ iso: String) -> String {
        guard let d = parseISO(iso) else { return String(iso.prefix(10)) }
        let c = Calendar.current.dateComponents([.year, .month, .day], from: d)
        return "\(c.year ?? 0)-\(c.month ?? 0)-\(c.day ?? 0)"
    }

    // Two STATIC formatters (constructing a DateFormatter per call is the
    // ~22ms/frame antipattern the render doctrine forbids -- and dayLabel runs
    // per day-boundary per feed render).
    private static let mmmd: DateFormatter = {
        let f = DateFormatter(); f.setLocalizedDateFormatFromTemplate("MMMd"); return f
    }()
    private static let mmmdyyyy: DateFormatter = {
        let f = DateFormatter(); f.setLocalizedDateFormatFromTemplate("MMMdyyyy"); return f
    }()

    static func dayLabel(_ iso: String) -> String {
        guard let d = parseISO(iso) else { return String(iso.prefix(10)) }
        let cal = Calendar.current
        if cal.isDateInToday(d) { return "Today" }
        if cal.isDateInYesterday(d) { return "Yesterday" }
        let f = cal.isDate(d, equalTo: Date(), toGranularity: .year) ? mmmd : mmmdyyyy
        return f.string(from: d)
    }

    // Delegates to the shared memoized cache. Constructing a formatter here
    // per call measured 22.31ms per 60-row feed render (a whole 60fps frame);
    // memoized it is 0.13ms. dayKey alone is called TWICE per row.
    static func parseISO(_ iso: String) -> Date? { ISODateCache.parse(iso) }
}

// Shared kind vocabulary: one place maps an event kind to its glyph + color, so
// the pip, the pill, and the filter chip never drift.
enum ActivityKind {
    static func glyph(for kind: String) -> String {
        switch kind {
        case "commit": return "arrow.triangle.branch"
        case "run": return "cpu"
        case "deploy": return "shippingbox.fill"
        case "instruction_change": return "doc.text.magnifyingglass"
        default: return "checkmark.seal.fill" // check
        }
    }
    static func color(for kind: String) -> Color {
        switch kind {
        case "commit": return Color(hex: "6E56CF")  // violet -- the git thread
        case "run": return Color(hex: "3B6EF5")      // brand blue -- agent work
        case "deploy": return Color(hex: "F5820B")   // amber -- shipping
        case "instruction_change": return Color.secondary // calm: an edit of yours is just noted
        default: return StatusPalette.good           // check (overridden by ok)
        }
    }
    static func label(for kind: String) -> String {
        if kind == "instruction_change" { return "Instructions" }
        return kind.isEmpty ? "" : kind.prefix(1).uppercased() + kind.dropFirst()
    }
}

// A subtle date break between day-buckets in the feed.
struct DaySeparator: View {
    let label: String
    var body: some View {
        HStack(spacing: Space.sm) {
            Text(label.uppercased())
                .font(.caption2.weight(.semibold))
                .foregroundStyle(.secondary)
                .tracking(0.5)
            Rectangle().fill(Color.secondary.opacity(0.15)).frame(height: 1)
        }
        .padding(.bottom, 2)
    }
}

/// One RENDERED row of the feed: either a single event, or a collapsed run
/// of consecutive maintenance-classified events (see
/// `ActivityFeedView.groupedForDisplay`). `ts` is the representative
/// timestamp used for day-bucketing -- the newest event in the row, which
/// for a group is always its first element (the source list is newest-first
/// and a group never spans a day boundary).
enum ActivityFeedRow: Equatable, Identifiable {
    case single(CommandemActivity.Event)
    case maintenanceGroup(kind: String, events: [CommandemActivity.Event])

    var id: String {
        switch self {
        case .single(let e): return e.id
        case .maintenanceGroup(let kind, let events): return "maint:\(kind):\(events.first?.id ?? "")"
        }
    }
    var ts: String {
        switch self {
        case .single(let e): return e.ts
        case .maintenanceGroup(_, let events): return events.first?.ts ?? ""
        }
    }
}

// The avatar identity fields a feed row needs, value-typed so the row stays
// Equatable (project identity is stable, so it participates in ==).
struct AvatarFields: Equatable {
    let emoji: String?
    let colorHex: String?
    let monogram: String
}

// One feed item + its comments + an inline composer. Equatable on the event
// value + avatar + isComposing; the action closures are excluded (they defeat
// SwiftUI's diffing and read live state at tap time).
struct ActivityEventRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let event: CommandemActivity.Event
    let avatar: AvatarFields
    let isComposing: Bool
    let onOpenDetail: () -> Void
    let onStartComment: () -> Void
    let onCancelComment: () -> Void
    let onSubmitComment: (String) -> Void

    static var bodyEvalProbe: ((CommandemActivity.Event) -> Void)?

    static func == (l: ActivityEventRow, r: ActivityEventRow) -> Bool {
        l.event == r.event && l.avatar == r.avatar && l.isComposing == r.isComposing
    }

    @State private var draft = ""

    // The kind's accent, with a pass/fail override when the event carries a
    // boolean outcome (a run/check/deploy). commits have no ok and keep violet.
    // An ATTENTION classification forces the warning color even when `ok` is
    // nil or true -- the Go lane can flag attention (e.g. a stalled session)
    // without a pass/fail outcome field, and that still needs to read as a
    // warning, not a routine commit.
    private var kindColor: Color {
        if event.classifiedSignificance == .attention { return StatusPalette.bad }
        // An instruction edit that needs a look is amber, never red: calm by
        // design (the owner's own edits and chat edits carry no emphasis).
        if event.kind == "instruction_change", event.needsReview == true { return Color(hex: "F5820B") }
        if let ok = event.ok { return ok ? StatusPalette.good : StatusPalette.bad }
        return ActivityKind.color(for: event.kind)
    }

    var body: some View {
        let _ = RenderWatch.tick("ActivityEventRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(event)
        let comments = event.comments ?? []
        let accent = kindColor
        return HStack(alignment: .top, spacing: 0) {
            // Leading status stripe: a thin colored bar keyed to kind/outcome.
            RoundedRectangle(cornerRadius: 2)
                .fill(accent)
                .frame(width: 3)
                .padding(.vertical, 2)

            VStack(alignment: .leading, spacing: 5) {
                HStack(alignment: .center, spacing: Space.sm) {
                    // Project avatar badged with the colored kind pip.
                    ProjectAvatar(emoji: avatar.emoji, colorHex: avatar.colorHex,
                                  monogram: avatar.monogram, size: 26)
                        .overlay(alignment: .bottomTrailing) {
                            Image(systemName: ActivityKind.glyph(for: event.kind))
                                .font(.system(size: 8, weight: .bold))
                                .foregroundStyle(.white)
                                .frame(width: 14, height: 14)
                                .background(accent, in: Circle())
                                .overlay(Circle().stroke(Color(NSColor.windowBackgroundColor), lineWidth: 1.5))
                                .offset(x: 3, y: 3)
                        }

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Text(event.project).font(.callout.weight(.semibold))
                                .lineLimit(1)
                            KindPill(kind: event.kind, color: accent, ok: event.ok,
                                     needsAttention: event.classifiedSignificance == .attention,
                                     reviewLabel: event.kind == "instruction_change" && event.needsReview == true ? "Review" : nil)
                            Spacer(minLength: 4)
                            Text(ActivityEventRow.relAge(event.ts)).font(.caption2)
                                .foregroundStyle(.secondary).monospacedDigit()
                            Image(systemName: "chevron.right").font(.caption2).foregroundStyle(.tertiary)
                        }
                        // Roadmap refs in the title ("Pathem#12") are live
                        // links to the mission (Mission 272; the commandem://
                        // roadmap deep link the app already routes).
                        Text(ActivityRefLink.attributed(event.title))
                            .font(.caption).foregroundStyle(.secondary)
                            .lineLimit(2).truncationMode(.tail)
                            .fixedSize(horizontal: false, vertical: true)
                        // A commit the Go lane deduplicated across repos --
                        // compact, so it reads as a footnote, not a second row.
                        if let also = event.alsoIn, !also.isEmpty {
                            Text(also.count == 1 ? "also in \(also[0])" : "also in \(also.count) projects")
                                .font(.caption2).foregroundStyle(.tertiary)
                        }
                        // "View on GitHub" for a commit whose repo has a GitHub
                        // remote (event.url set Go-side). A real Link so it
                        // opens the browser; kept small + secondary so the row
                        // still reads as a feed line, not a button.
                        if let s = event.url, let url = URL(string: s) {
                            LinkOpenWebLink(url: url) {
                                Label("View commit", systemImage: "arrow.up.forward.square")
                                    .font(.caption2)
                            }
                            .buttonStyle(.plain)
                            .foregroundStyle(accent)
                        }
                    }
                }
                // Tap the item to see its detail (a commit's changed files + diff).
                .contentShape(Rectangle())
                .onTapGesture { onOpenDetail() }

                ForEach(comments) { c in
                    HStack(alignment: .top, spacing: 6) {
                        Image(systemName: "text.bubble.fill").font(.caption2).foregroundStyle(accent.opacity(0.7))
                        Text(c.text).font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(.leading, 34)
                }

                if isComposing {
                    HStack(spacing: 6) {
                        TextField("Comment…", text: $draft)
                            .textFieldStyle(.roundedBorder).font(.caption)
                            .onSubmit { fire() }
                        Button("Post") { fire() }
                            .controlSize(.small)
                            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        Button("Cancel") { draft = ""; onCancelComment() }
                            .controlSize(.small)
                    }
                    .padding(.leading, 34)
                } else {
                    Button { onStartComment() } label: {
                        Label(comments.isEmpty ? "Comment" : "Comment (\(comments.count))",
                              systemImage: "bubble.left").font(.caption2)
                    }
                    .buttonStyle(.borderless)
                    .padding(.leading, 34)
                }
            }
            .padding(.leading, Space.sm)
        }
        .padding(Space.sm)
        .background(
            RoundedRectangle(cornerRadius: Radius.md)
                .fill(accent.opacity(0.07))
                .overlay(RoundedRectangle(cornerRadius: Radius.md).stroke(accent.opacity(0.14), lineWidth: 1))
        )
        // The leading stripe is `RoundedRectangle().frame(width: 3)` with NO
        // height given, so it fills whatever height is PROPOSED to it rather
        // than matching its sibling content -- harmless while the row
        // competes for scarce space, but with fewer rows on screen (e.g.
        // three slots after maintenance collapsing, vs five before) the
        // containing VStack hands each row a bigger proposed height, and the
        // greedy stripe (then the HStack's own max-of-children sizing) pulls
        // the WHOLE card up to match it -- a ~130pt card around two lines of
        // text (owner report 2026-10-20). Pinning the row to its own content
        // height, regardless of what the parent proposes, is the fix: this
        // is the same "fixedSize caps a flexible leaf" idiom already used on
        // the title/comment Text above, just applied to the whole row.
        .fixedSize(horizontal: false, vertical: true)
    }

    private func fire() {
        let t = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        onSubmitComment(t)
        draft = ""
    }

    // relAge renders an ISO8601 timestamp as "2m" / "3h" / "5d"; falls back to
    // the raw date prefix if it can't parse.
    static func relAge(_ iso: String) -> String {
        guard let d = ActivityFeedView.parseISO(iso) else { return String(iso.prefix(10)) }
        let s = Date().timeIntervalSince(d)
        if s < 60 { return "now" }
        if s < 3600 { return "\(Int(s / 60))m" }
        if s < 86400 { return "\(Int(s / 3600))h" }
        return "\(Int(s / 86400))d"
    }
}

/// A collapsed run of routine maintenance events (docs/test/chore/style/
/// refactor commits, or a routine check) -- "12 maintenance commits" that
/// expands IN PLACE to the individual rows on tap, rather than disappearing
/// behind the feed's separate "show N routine updates" curation fold.
/// Equatable on kind + the member ids only (closures excluded), matching
/// ActivityEventRow's pattern -- `expanded` is the row's OWN @State, which
/// SwiftUI preserves across a parent re-render by row identity regardless.
struct MaintenanceGroupRow: View, Equatable {
    let kind: String
    let events: [CommandemActivity.Event]
    let onOpenDetail: (CommandemActivity.Event) -> Void

    static func == (l: MaintenanceGroupRow, r: MaintenanceGroupRow) -> Bool {
        l.kind == r.kind && l.events.map(\.id) == r.events.map(\.id)
    }

    @State private var expanded = false

    private var noun: String {
        let base = ActivityKind.label(for: kind).lowercased()
        return events.count == 1 ? base : base + "s"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Button { expanded.toggle() } label: {
                HStack(spacing: 6) {
                    Image(systemName: ActivityKind.glyph(for: kind)).font(.caption2)
                        .foregroundStyle(.secondary)
                    Text("\(events.count) maintenance \(noun)")
                        .font(.caption).foregroundStyle(.secondary)
                    Spacer(minLength: 4)
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                        .font(.caption2).foregroundStyle(.tertiary)
                }
            }
            .buttonStyle(.plain)
            .padding(.vertical, 4).padding(.horizontal, Space.sm)
            if expanded {
                ForEach(events) { e in
                    Button { onOpenDetail(e) } label: {
                        Text(ActivityRefLink.attributed(e.title))
                            .font(.caption2).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.tail)
                    }
                    .buttonStyle(.plain)
                    .padding(.leading, Space.sm + 18)
                }
                .padding(.bottom, 4)
            }
        }
        .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

// A small colored capsule naming the event kind (Commit / Run / Check / Deploy),
// or the pass/fail outcome when the event carries one.
struct KindPill: View {
    let kind: String
    let color: Color
    let ok: Bool?
    // The event's own classification overrides a passing `ok`: a run can
    // exit 0 and still be the thing that needs you (a stalled session, a
    // flagged check title with no ok field at all). Owner report
    // 2026-10-20: a red "RUN OK" badge next to a red attention stripe read
    // as contradictory -- the badge must never say OK in an attention color.
    var needsAttention: Bool = false
    // A calm replacement label for an event that wants a look but is not an
    // alarm (an instruction-file change written by an agent run).
    var reviewLabel: String? = nil

    var body: some View {
        let text: String = {
            if let reviewLabel { return reviewLabel }
            if needsAttention { return "Needs you" }
            if let ok { return ok ? "\(ActivityKind.label(for: kind)) OK" : "\(ActivityKind.label(for: kind)) FAIL" }
            return ActivityKind.label(for: kind)
        }()
        return Text(text.uppercased())
            .font(.system(size: 8.5, weight: .bold))
            .tracking(0.4)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .foregroundStyle(color)
            .background(color.opacity(0.15), in: Capsule())
    }
}

/// Linkifies durable `<project>@m-id` Mission refs and legacy `<project>#<n>`
/// aliases in feed text. Both become the commandem://roadmap deep link that
/// CommandemApp routes to the same Mission.
enum ActivityRefLink {
    /// The project-context overload (272 leg 2): commit trailers name a bare
    /// mission ("Mission: 411" / legacy "Phase: 411" / "Ticket: 7") whose project is the EVENT's, so a
    /// caller that knows the project gets those linked too, on top of the
    /// explicit <project>#<n> refs.
    static func attributed(_ s: String, project: String) -> AttributedString {
        var out = attributed(s)
        guard !project.isEmpty,
              let re = try? NSRegularExpression(
                  pattern: #"(?:Mission|Phase|Ticket):\s*([0-9]+)"#, options: [.caseInsensitive])
        else { return out }
        let ns = s as NSString
        for m in re.matches(in: s, range: NSRange(location: 0, length: ns.length)) {
            guard let n = Int(ns.substring(with: m.range(at: 1))), n >= 1,
                  let url = URL(string: "commandem://roadmap/\(project)/\(n)"),
                  let swiftRange = Range(m.range, in: s),
                  let attrRange = out.range(of: String(s[swiftRange])) else { continue }
            out[attrRange].link = url
            out[attrRange].underlineStyle = .single
        }
        return out
    }

    /// Project-prefixed refs, then bare m-/t- ids named from the index.
    static func attributed(_ s: String) -> AttributedString {
        linkBareIDs(attributedProjectRefs(s), source: s)
    }

    /// Links bare Mission/task ids that exist in the index and appends the name
    /// (` (<title>)`); unknown ids and already-linked ranges stay as they are.
    static func linkBareIDs(_ input: AttributedString, source s: String,
                            index: [String: MissionNameIndex.Entry]? = nil) -> AttributedString {
        var out = input
        guard s.count >= 10, let re = MissionNameIndex.bareIDPattern else { return out }
        let known = index ?? MissionNameIndex.snapshot()
        guard !known.isEmpty else { return out }
        let ns = s as NSString
        let matches = re.matches(in: s, range: NSRange(location: 0, length: ns.length))
        for m in matches.reversed() {
            let id = ns.substring(with: m.range(at: 1))
            guard let entry = known[id], let url = MissionNameIndex.linkURL(entry),
                  let sr = Range(m.range(at: 1), in: s) else { continue }
            let lo = s.distance(from: s.startIndex, to: sr.lowerBound)
            let hi = s.distance(from: s.startIndex, to: sr.upperBound)
            let a = out.index(out.startIndex, offsetByCharacters: lo)
            let b = out.index(out.startIndex, offsetByCharacters: hi)
            if out[a..<b].link != nil { continue }
            out[a..<b].link = url
            out[a..<b].underlineStyle = .single
            let title = MissionNameIndex.displayTitle(entry.title)
            if !title.isEmpty {
                var tail = AttributedString(" (\(title))")
                tail.link = url
                tail.underlineStyle = .single
                out.insert(tail, at: b)
            }
        }
        return out
    }

    static func attributedProjectRefs(_ s: String) -> AttributedString {
        var out = AttributedString(s)
        guard s.contains("#") || s.contains("@m-"),
              let re = try? NSRegularExpression(pattern: #"([A-Za-z0-9][A-Za-z0-9_.-]*)(?:#([0-9]+)|@(m-[0-9a-f]{8}))"#)
        else { return out }
        let ns = s as NSString
        for m in re.matches(in: s, range: NSRange(location: 0, length: ns.length)) {
            let project = ns.substring(with: m.range(at: 1))
            let numberRange = m.range(at: 2)
            let idRange = m.range(at: 3)
            let token: String
            if numberRange.location != NSNotFound {
                let n = ns.substring(with: numberRange)
                guard let n1 = Int(n), n1 >= 1 else { continue }
                token = String(n1)
            } else if idRange.location != NSNotFound {
                token = ns.substring(with: idRange)
            } else { continue }
            guard let url = URL(string: "commandem://roadmap/\(project)/\(token)"),
                  let swiftRange = Range(m.range, in: s),
                  let attrRange = out.range(of: String(s[swiftRange])) else { continue }
            out[attrRange].link = url
            out[attrRange].underlineStyle = .single
        }
        return out
    }
}
