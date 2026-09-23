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
    static let kindOrder = ["commit", "run", "check", "deploy"]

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

    var body: some View {
        let split = Self.visible(events, hidden: hiddenKinds,
                                 signalOnly: signalOnly, significant: isSignificant)
        let shown = split.shown
        let hiddenCount = split.curated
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

            if !events.isEmpty { filterChips }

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
                         : "No events — \(hiddenKinds.count) event type(s) are hidden.")
                        .foregroundStyle(.secondary).font(.callout)
                }
            } else {
                ForEach(Array(shown.enumerated()), id: \.element.id) { idx, e in
                    if idx == 0 || Self.dayKey(e.ts) != Self.dayKey(shown[idx - 1].ts) {
                        DaySeparator(label: Self.dayLabel(e.ts))
                            .padding(.top, idx == 0 ? 0 : Space.sm)
                    }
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
                               onClose: { detailEvent = nil })
        }
    }

    // Chips are SHOW/HIDE toggles now, not a single-select filter, and every
    // chip shows its COUNT. Two changes in one: you can build the feed you
    // actually want (hide check noise, keep deploys) instead of narrowing to
    // one kind at a time, and the counts make the chips informative on their
    // own -- "3 deploys today" is worth knowing before you click anything.
    // Every known kind is listed even at zero, so hiding a kind does not make
    // its chip vanish and strand the preference somewhere unreachable.
    private var filterChips: some View {
        HStack(spacing: 6) {
            ForEach(ActivityFeedView.kindOrder, id: \.self) { k in
                chip(k, events.filter { $0.kind == k }.count)
            }
            Spacer(minLength: 0)
            Button { signalOnly.toggle() } label: {
                Label(signalOnly ? "Signal" : "Everything",
                      systemImage: signalOnly ? "line.3.horizontal.decrease.circle.fill"
                                              : "line.3.horizontal.circle")
                    .font(.caption2)
            }
            .buttonStyle(.plain).foregroundStyle(.secondary)
            .help(signalOnly
                  ? "Showing failures, recoveries, deploys, runs and commits. Click for everything."
                  : "Showing every event. Click to curate down to the significant ones.")
        }
    }

    private func chip(_ kind: String, _ count: Int) -> some View {
        let on = !hiddenKinds.contains(kind)
        let tint = ActivityKind.color(for: kind)
        return Button { toggleKind(kind) } label: {
            HStack(spacing: 4) {
                Image(systemName: ActivityKind.glyph(for: kind)).font(.system(size: 8))
                Text(kind.capitalized).font(.caption2)
                if count > 0 {
                    Text("\(count)").font(.caption2.monospacedDigit())
                        .opacity(on ? 0.85 : 0.5)
                }
            }
            .padding(.horizontal, 8).padding(.vertical, 3)
            .background(on ? tint : Color.secondary.opacity(0.12), in: Capsule())
            .foregroundStyle(on ? Color.white : .secondary)
            .opacity(on ? 1 : 0.6)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? [.isSelected] : [])
        .help(on ? "Hide \(kind) events" : "Show \(kind) events")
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
        default: return "checkmark.seal.fill" // check
        }
    }
    static func color(for kind: String) -> Color {
        switch kind {
        case "commit": return Color(hex: "6E56CF")  // violet -- the git thread
        case "run": return Color(hex: "3B6EF5")      // brand blue -- agent work
        case "deploy": return Color(hex: "F5820B")   // amber -- shipping
        default: return StatusPalette.good           // check (overridden by ok)
        }
    }
    static func label(for kind: String) -> String {
        kind.isEmpty ? "" : kind.prefix(1).uppercased() + kind.dropFirst()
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
    private var kindColor: Color {
        if let ok = event.ok { return ok ? StatusPalette.good : StatusPalette.bad }
        return ActivityKind.color(for: event.kind)
    }

    var body: some View {
        let _ = RenderWatch.tick("ActivityEventRow")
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
                            KindPill(kind: event.kind, color: accent, ok: event.ok)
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
                        // "View on GitHub" for a commit whose repo has a GitHub
                        // remote (event.url set Go-side). A real Link so it
                        // opens the browser; kept small + secondary so the row
                        // still reads as a feed line, not a button.
                        if let s = event.url, let url = URL(string: s) {
                            Link(destination: url) {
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

// A small colored capsule naming the event kind (Commit / Run / Check / Deploy),
// or the pass/fail outcome when the event carries one.
struct KindPill: View {
    let kind: String
    let color: Color
    let ok: Bool?

    var body: some View {
        let text: String = {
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

    static func attributed(_ s: String) -> AttributedString {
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
