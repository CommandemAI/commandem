import AppKit
import Combine
import ProjectNewsContract
import SwiftUI

/// Explicit fixture dependency; production uses the shared bounded session owner.
/// Preview roadmaps omit news unless this dependency is supplied deliberately.
@MainActor
struct ProjectNewsViewConfiguration {
    let sessions: ProjectNewsSessions
    var visibility: ProjectNewsVisibilityPolicy = .orderedWindow
}

@MainActor
final class ProjectNewsDocumentMemo {
    private var snapshot: String?
    private var foreground: String?
    private var filterKey: String?
    private var document: NSAttributedString?

    /// `rows` is the CALLER's already-filtered row list (the significance
    /// filter lives in the view -- see `ProjectNewsCard.filteredRows` --
    /// not here), and `filterKey` identifies that filter state so a filter
    /// change invalidates the memo exactly like a theme change already
    /// does. `onRow`'s index therefore indexes `rows`, not the unfiltered
    /// snapshot -- callers must resolve a tap against the SAME `rows` they
    /// passed in, never `snapshot.rows` directly. `maxRows` bounds how many
    /// of `rows` are actually rendered (ProjectNewsCard.maxRows, sized from
    /// the region's own allocated height, coordinator review 2026-10-22) --
    /// the caller is responsible for folding it into `filterKey` so a
    /// resize invalidates the memo. `since` (Mission: m-6719091c, "since you
    /// last looked") splices a divider at the first row at/older than it --
    /// the caller folds its value into `filterKey` too, the same way it
    /// already must for `maxRows`.
    func text(for value: ProjectNewsSnapshot, rows: [ProjectNewsRow], maxRows: Int,
              filterKey: String, since: Date? = nil) -> NSAttributedString {
        let palette = ThemeStore.current?.foreground
        if snapshot == value.response.snapshotId, foreground == palette,
           self.filterKey == filterKey, let document { return document }
        let primary = palette.flatMap { NSColor(hex: $0) } ?? NSColor.labelColor
        // `NSColor.labelColor.withAlphaComponent(_:)` does NOT reliably
        // re-resolve its dynamic (light/dark) provider when the result is
        // later drawn under a DIFFERENT effective appearance than the one
        // active at construction time -- it can freeze to whatever shade
        // was current when the alpha copy was made. Observed concretely:
        // this memo's own TITLE text (plain `primary`, no alpha) correctly
        // reads black-on-light / white-on-dark, but the meta line and the
        // dimmed maintenance title (`primary.withAlphaComponent(...)`) went
        // NEAR-INVISIBLE in light mode (owner screenshot, 2026-10-20) --
        // the exact pattern of a frozen dynamic color. A hex-derived THEME
        // color is already a concrete RGB value, so alpha-blending it is
        // safe; only the no-theme fallback needs AppKit's own semantic
        // grays instead, which adapt correctly because they're never run
        // through withAlphaComponent at all.
        let secondary = palette.flatMap { NSColor(hex: $0)?.withAlphaComponent(0.65) } ?? NSColor.secondaryLabelColor
        let dimmedTitle = palette.flatMap { NSColor(hex: $0)?.withAlphaComponent(0.55) } ?? NSColor.tertiaryLabelColor
        let output = NSMutableAttributedString(string: "")
        let titleStyle = NSMutableParagraphStyle()
        titleStyle.lineBreakMode = .byTruncatingTail
        titleStyle.paragraphSpacing = 1
        let metaStyle = titleStyle.mutableCopy() as! NSMutableParagraphStyle
        metaStyle.paragraphSpacing = 6
        let dividerStyle = titleStyle.mutableCopy() as! NSMutableParagraphStyle
        dividerStyle.paragraphSpacing = 4
        let visibleRows = Array(rows.prefix(maxRows))
        // "Since you last looked" divider (Mission: m-6719091c): splices in
        // at the boundary between rows newer than `since` and rows at/older
        // than it. nil (never visited, or no real boundary within the
        // visible window) means no divider -- see ProjectNewsBadge.
        // dividerIndex's own doc comment for why a boundary at either edge
        // is deliberately treated as "nothing to separate."
        let dividerAt = since.flatMap { ProjectNewsBadge.dividerIndex(visibleRows, since: $0) }
        for (index, row) in visibleRows.enumerated() {
            if index == dividerAt {
                output.append(NSAttributedString(string: "SINCE YOU LAST LOOKED\n", attributes: [
                    .font: NSFont.systemFont(ofSize: 9, weight: .semibold),
                    .foregroundColor: secondary, .paragraphStyle: dividerStyle,
                ]))
            }
            let title = ProjectNewsText.slice(row.event.title, bytes: 1024).value
            let kind = ProjectNewsText.slice(row.event.kind, bytes: 64).value
            let rawTime = ProjectNewsText.slice(row.event.ts, bytes: 96).value
            let parsedTime = ActivityFeedView.parseISO(rawTime)
            // Plain-language relative time ("10h ago"), the same rendering
            // the Home feed uses -- a raw ISO timestamp ("2026-10-20T16:00:
            // 00Z") is dev-speak the owner should never have to read (report
            // 2026-10-20). The absolute time survives as a hover tooltip
            // (NSAttributedString.Key.toolTip, a real NSTextView attribute)
            // rather than disappearing, and an unparseable ts degrades to
            // the raw bounded string rather than showing nothing.
            let time: String = {
                guard parsedTime != nil else { return rawTime }
                let rel = ActivityEventRow.relAge(rawTime)
                return rel == "now" ? rel : rel + " ago"
            }()
            let absoluteTime = parsedTime?.formatted(date: .abbreviated, time: .shortened) ?? rawTime
            // The generated ProjectNewsEvent carries Go's own `significance`
            // field (Mission: m-6719091c) -- classify from it directly
            // rather than re-deriving a second title/kind/ok heuristic that
            // could silently drift from internal/activity.ClassifySignificance.
            // The heuristic fallback inside `classify` still applies when the
            // field is empty/unrecognized (an older CLI, or a kind Go left
            // unclassified on purpose).
            let classification = ActivitySignificance.classify(kind: row.event.kind, title: row.event.title,
                                                                ok: row.event.ok, significance: row.event.significance)
            // Routine maintenance reads at reduced weight. The Home feed
            // collapses a run of these into one group row; here the
            // existing 5-row cap already bounds the noise, so dimming is
            // the proportionate fix rather than adding a second collapse.
            let titleColor = classification == .maintenance ? dimmedTitle : primary
            // Opaque local row links never attach an unbounded raw URL or
            // interpret a timestamp-based legacy ID as a Replay run identity.
            let link = URL(string: "news-row://record/\(index)")!
            output.append(NSAttributedString(string: (title.isEmpty ? "Recorded update" : title) + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 11, weight: .medium),
                .foregroundColor: titleColor, .paragraphStyle: titleStyle, .link: link,
            ]))
            let result: String
            if let ok = row.event.ok {
                result = ok ? " · Successful" : " · Needs attention"
            } else if classification == .attention {
                // No ok field at all, but the heuristic itself flagged it
                // (e.g. a check title naming a failure/error/recovery).
                result = " · Needs attention"
            } else {
                result = ""
            }
            output.append(NSAttributedString(string: time + " · " + kind + result + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 9), .foregroundColor: secondary,
                .paragraphStyle: metaStyle, .link: link, .toolTip: absoluteTime,
            ]))
        }
        // Scaled from the original 5-row/8192-byte budget (1638 bytes/row,
        // ~1024 sliced title + ~100 meta with margin) to the new maximum
        // row count (ProjectNewsSessions.newsRowLimit) -- a real cap, not
        // dropped, just sized to what can now actually be asked for.
        precondition(output.string.utf8.count <= 1638 * ProjectNewsSessions.newsRowLimit)
        let frozen = NSAttributedString(attributedString: output)
        snapshot = value.response.snapshotId; foreground = palette
        self.filterKey = filterKey; document = frozen
        return frozen
    }
}

struct ProjectNewsDocumentView: NSViewRepresentable {
    let text: NSAttributedString
    let onRow: (Int) -> Void

    final class Coordinator: NSObject, NSTextViewDelegate {
        var document: NSAttributedString?
        var onRow: ((Int) -> Void)?
        func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
            // The real bound (how many rows actually rendered, which varies
            // with the region's height -- ProjectNewsCard.maxRows) is
            // enforced by the caller's own `onRow` closure via
            // `rows.indices.contains(index)`; this only rejects a
            // structurally negative/malformed index before forwarding.
            if let url = link as? URL, url.scheme == "news-row", url.host == "record",
               let index = Int(url.lastPathComponent), index >= 0 { onRow?(index) }
            return true // No unknown/default URL opening, including custom or file schemes.
        }
    }
    func makeCoordinator() -> Coordinator { Coordinator() }
    func makeNSView(context: Context) -> NSScrollView {
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        storage.addLayoutManager(layout); layout.addTextContainer(container)
        let textView = NSTextView(frame: .zero, textContainer: container)
        textView.isEditable = false; textView.isSelectable = true; textView.drawsBackground = false
        textView.isVerticallyResizable = true; textView.isHorizontallyResizable = false
        textView.minSize = NSSize.zero
        textView.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        textView.autoresizingMask = NSView.AutoresizingMask.width
        textView.textContainer?.widthTracksTextView = true
        textView.textContainer?.lineFragmentPadding = 0
        textView.textContainerInset = NSSize(width: 0, height: 2)
        textView.delegate = context.coordinator
        textView.linkTextAttributes = [NSAttributedString.Key.cursor: NSCursor.pointingHand]
        textView.setAccessibilityIdentifier("project.news.document")
        let scroll = NSScrollView()
        scroll.documentView = textView; scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true; scroll.drawsBackground = false
        scroll.setAccessibilityIdentifier("project.news.scroll")
        return scroll
    }
    func updateNSView(_ scroll: NSScrollView, context: Context) {
        context.coordinator.onRow = onRow
        guard context.coordinator.document !== text,
              let textView = scroll.documentView as? NSTextView else { return }
        context.coordinator.document = text
        textView.textStorage?.setAttributedString(text)
        textView.setSelectedRange(NSRange(location: 0, length: 0))
        scroll.contentView.scroll(to: .zero)
        scroll.reflectScrolledClipView(scroll.contentView)
    }
}

@MainActor
private final class ProjectNewsMount: ObservableObject {
    struct Scope: Hashable {
        let project: Data
        let executable: Data?
        let owner: ObjectIdentifier
    }
    struct State {
        let scope: Scope
        let reader: ProjectNewsReader?
        let unavailable: ProjectNewsSessions.Unavailable?
    }
    @Published private(set) var state: State?
    private var scope: Scope?
    private var project = ""
    private var executable: String?
    private var sessions: ProjectNewsSessions?
    private var token: ProjectNewsSessions.Subscription?
    private var visible = false
    private var pendingPublication: State?
    private var publicationScheduled = false
    private var scopeGeneration = 0

    private func trace(_ event: String, detail: String = "") {
        guard ProjectNewsLifecycleTrace.isEnabled else { return }
        ProjectNewsLifecycleTrace.record(event, owner: self,
            detail: "visible=\(visible) scopeGeneration=\(scopeGeneration) token=\(token?.id.uuidString ?? "none") reader=\(token.map { String(ObjectIdentifier($0.reader).hashValue) } ?? "none") readerPhase=\(token.map { String(describing: $0.reader.phase) } ?? "none") task=\(token?.reader.currentTask != nil) \(detail)")
    }

    func configure(project: String, executable: String?, sessions: ProjectNewsSessions) {
        trace("mount.configure")
        let next = Scope(project: Data(project.utf8), executable: executable.map { Data($0.utf8) },
                         owner: ObjectIdentifier(sessions))
        guard next != scope else { return }
        retire()
        scopeGeneration += 1
        scope = next; self.project = project; self.executable = executable; self.sessions = sessions
        reconcile()
    }
    func setVisible(_ value: Bool) {
        trace(value ? "mount.visible.true" : "mount.visible.false")
        guard value != visible else { return }
        visible = value
        if value { reconcile() } else { retire() }
    }
    func stop(reason: String) { trace("mount.stop." + reason); visible = false; retire() }
    func retry() { if let token { token.reader.refresh() } else { reconcile() } }
    private func reconcile() {
        trace("mount.reconcile")
        guard visible, token == nil, let scope, let sessions else { return }
        switch sessions.acquire(project: project, executable: executable) {
        case .subscribed(let value):
            token = value; publish(State(scope: scope, reader: value.reader, unavailable: nil))
        case .unavailable(let reason):
            publish(State(scope: scope, reader: nil, unavailable: reason))
        }
    }
    private func retire() {
        trace("mount.retire")
        if let token { sessions?.release(token); self.token = nil }
        if let scope { publish(State(scope: scope, reader: nil, unavailable: nil)) }
    }
    private func publish(_ value: State) {
        trace(value.reader == nil ? "mount.publish.schedule.empty" : "mount.publish.schedule.reader")
        pendingPublication = value
        guard !publicationScheduled else { return }
        publicationScheduled = true
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            self.publicationScheduled = false
            guard let latest = self.pendingPublication else { return }
            self.pendingPublication = nil
            self.trace("mount.publish.deliver.begin",
                detail: "oldHasReader=\(self.state?.reader != nil) newHasReader=\(latest.reader != nil)")
            self.state = latest
            self.trace("mount.publish.deliver.end")
        }
    }
}

@MainActor
struct ProjectNewsRegion: View {
    let project: String
    let executable: String?
    /// Committed document budget, not the native viewport's live drag size.
    let height: CGFloat
    var configuration: ProjectNewsViewConfiguration? = nil
    /// The native splitter owns the viewport. Keep its content flexible while
    /// changing the row-budget height only at completed gestures/tier changes.
    var fillsViewport: Bool = false
    @StateObject private var mount = ProjectNewsMount()

    var body: some View {
        let sessions = configuration?.sessions ?? .shared
        let scope = ProjectNewsMount.Scope(project: Data(project.utf8),
            executable: executable.map { Data($0.utf8) }, owner: ObjectIdentifier(sessions))
        // A transparent Group distributes the background probe into its
        // conditional branches. First reader publication then dismantles the
        // placeholder's probe and cancels that same reader. Keep one concrete
        // modifier owner while the inner content changes.
        ZStack(alignment: .leading) {
            if let state = mount.state, state.scope == scope, let reader = state.reader {
                ProjectNewsCard(reader: reader, compact: height < 100, height: height, project: project,
                                 onRefresh: { mount.retry() })
                    .id(scope)
            } else {
                HStack {
                    Label("Project news", systemImage: "newspaper").font(.caption.weight(.semibold))
                    Spacer()
                    Text(fallbackCopy(scope: scope)).font(.caption2).foregroundStyle(.secondary)
                    Button("Retry") { mount.retry() }.buttonStyle(.borderless)
                }.padding(Space.sm)
            }
        }
        .frame(maxWidth: .infinity)
        .frame(height: fillsViewport ? nil : height)
        .frame(maxHeight: fillsViewport ? .infinity : nil, alignment: .top)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("project.news.region")
        .background(ProjectNewsVisibilityProbe(policy: configuration?.visibility ?? .orderedWindow,
            onVisibility: { mount.setVisible($0) }, onDismantle: { mount.stop(reason: "probeDismantle") }))
        .task(id: scope) { mount.configure(project: project, executable: executable, sessions: sessions) }
        .onDisappear { mount.stop(reason: "onDisappear") }
    }

    /// The typed reason, when one is known for THIS scope; otherwise a
    /// neutral "not ready yet" (covers a stale/mismatched scope and the
    /// not-yet-acquired state, neither of which is a real failure to name).
    private func fallbackCopy(scope: ProjectNewsMount.Scope) -> String {
        guard mount.state?.scope == scope, let unavailable = mount.state?.unavailable else {
            return "Not available yet"
        }
        return unavailable.copy
    }
}

@MainActor
private struct ProjectNewsCard: View {
    @Environment(\.renderContext) private var renderContext
    @ObservedObject var reader: ProjectNewsReader
    var compact: Bool
    /// The region's own allocated height (ProjectNewsRegion.height), used
    /// to size `maxRows` below -- a half-pane box should show more rows
    /// than the old fixed-size box did, not the same 5 rows plus empty
    /// space (coordinator review, 2026-10-22).
    var height: CGFloat
    /// Reads the "since you last looked" marker (Mission: m-6719091c) for
    /// the document divider. Not written here -- RoadmapView owns the
    /// write, firing only on an explicit tab selection, never on render.
    var project: String
    let onRefresh: () -> Void
    @State private var memo = ProjectNewsDocumentMemo()
    @State private var selected: ProjectNewsRow?
    @State private var showingCompactNews = false

    /// One row's natural rendered height: the title line (11pt, ~1pt
    /// paragraph spacing) plus the meta line (9pt, ~6pt paragraph spacing).
    /// A fixed estimate, not a live measurement -- the document still lays
    /// out on its own and can scroll if this under- or over-estimates for a
    /// particular font/theme; this only sizes how many rows we ASK for.
    private static let rowHeight: CGFloat = 32
    /// Reserve the card's own chrome (title/refresh row, status/apply row,
    /// filter row, "Recent activity" footer) before dividing the remainder
    /// into rows, so `maxRows` targets what actually fits rather than
    /// systematically overshooting by one chrome's worth of rows.
    private static let chromeHeight: CGFloat = 66
    /// `rows = available height / row height, at least 5` (coordinator
    /// review): a half-pane box should actually show more news than the
    /// old fixed-size box, not the same capped rows with empty space below
    /// them. Capped by `ProjectNewsSessions.newsRowLimit`, the most the
    /// reader was ever asked to fetch -- requesting more than that would
    /// just hand `.prefix` a count it can never fill.
    private var maxRows: Int {
        let forRows = max(0, height - Self.chromeHeight)
        return min(ProjectNewsSessions.newsRowLimit, max(5, Int(forRows / Self.rowHeight)))
    }

    // The same compact significance filter as the Home feed (owner request
    // 2026-10-20), scoped to the news region globally rather than per
    // project -- there is no per-project knob here since the region is
    // already one project. Persisted once per change via @AppStorage, never
    // on a hot path (the filter only changes on a tap).
    // Defaults to Features (coordinator follow-up, Mission: m-6719091c): the
    // committee audit's own finding was that MOST of the noise in a news
    // feed is maintenance/attention clutter around the feature work someone
    // actually wants to glance at first. "All" remains one tap away; this
    // only changes the FIRST thing a never-configured news region shows.
    @AppStorage("commandem.news.significanceFilter") private var significanceFilterRaw = ActivitySignificanceFilter.features.rawValue
    @AppStorage("commandem.news.showMaintenance") private var showMaintenance = true
    private var significanceFilter: ActivitySignificanceFilter {
        ActivitySignificanceFilter(rawValue: significanceFilterRaw) ?? .all
    }
    private var filteredRows: [ProjectNewsRow] {
        guard let snapshot = reader.displayed else { return [] }
        return significanceFilter.filterProjectNewsRows(snapshot.rows, showMaintenance: showMaintenance)
    }

    var body: some View {
        let _ = RenderWatch.tick("ProjectNewsCard", context: renderContext)
        Group {
            if compact {
                HStack {
                    Label("Project news", systemImage: "newspaper").font(.caption.weight(.semibold))
                    Spacer()
                    if reader.unavailable != nil { Text("Stale").font(.caption2).foregroundStyle(.secondary) }
                    Button("View updates") { showingCompactNews = true }.buttonStyle(.borderless)
                }
                .padding(Space.sm)
                .popover(isPresented: $showingCompactNews) {
                    expanded
                        .frame(width: 380, height: 220)
                        .themedSurface(.elevated, fallback: Color(nsColor: .windowBackgroundColor))
                }
            } else { expanded }
        }
        .sheet(item: $selected) { ProjectNewsRecordedDetail(row: $0) }
    }

    private var expanded: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Label("Project news", systemImage: "newspaper").font(.caption.weight(.semibold))
                Spacer()
                Button("Refresh", action: onRefresh).buttonStyle(.borderless).font(.caption2)
            }.frame(height: 18)
            HStack {
                Text(status).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                Spacer(minLength: 4)
                if reader.staged != nil {
                    Button("Show latest updates") { reader.applyStaged() }
                        .font(.caption2).buttonStyle(.borderless)
                        .accessibilityIdentifier("project.news.apply")
                }
            }.frame(height: 18)
            significanceFilterRow
            document.frame(maxWidth: .infinity, maxHeight: .infinity)
            Text("Recent activity")
                .font(.system(size: 9)).foregroundStyle(.secondary).lineLimit(1).frame(height: 12)
        }.padding(Space.sm)
    }

    // Plain Buttons, never a Picker (render doctrine -- an AppKitPopUpAdaptor
    // re-synced on every eager build; see RenderStormGuardTests). No
    // `systemImage:` here either since this sits in an ordinary view body,
    // not eager Menu content, but staying consistent with the Home feed's
    // text-only pills keeps the two surfaces visually matched.
    private var significanceFilterRow: some View {
        HStack(spacing: 4) {
            ForEach(ActivitySignificanceFilter.allCases, id: \.self) { f in
                let on = significanceFilter == f
                Button { significanceFilterRaw = f.rawValue } label: {
                    Text(f.label).font(.caption2)
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .background(on ? Color.accentColor : Color.secondary.opacity(0.1), in: Capsule())
                        .foregroundStyle(on ? Color.white : .secondary)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? [.isSelected] : [])
            }
            Spacer(minLength: 4)
            Button { showMaintenance.toggle() } label: {
                Text("Show maintenance").font(.caption2)
                    .foregroundStyle(showMaintenance ? .secondary : Color.secondary.opacity(0.5))
            }
            .buttonStyle(.plain)
            .accessibilityAddTraits(showMaintenance ? [.isSelected] : [])
            .help(showMaintenance ? "Routine maintenance commits are shown, dimmed"
                  : "Routine maintenance commits are hidden")
        }
        .frame(height: 18)
    }

    @ViewBuilder private var document: some View {
        if let snapshot = reader.displayed {
            let rows = filteredRows
            if !rows.isEmpty {
                let since = ProjectNewsLastRead.get(project)
                ProjectNewsDocumentView(
                    // maxRows and the marker both ride in the cache key too:
                    // a window resize changes maxRows without changing the
                    // snapshot/filter, and a later "mark viewed" write must
                    // invalidate the memo so the divider actually moves/
                    // disappears rather than staying stale.
                    text: memo.text(for: snapshot, rows: rows, maxRows: maxRows,
                                   filterKey: "\(significanceFilter.rawValue)|\(showMaintenance)|\(maxRows)|\(since?.timeIntervalSince1970 ?? 0)",
                                   since: since),
                    onRow: { index in if rows.indices.contains(index) { selected = rows[index] } })
            } else if snapshot.rows.isEmpty {
                Text("No retained updates for this project.")
                    .font(.caption).foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Text("No events match this filter.")
                    .font(.caption).foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        } else {
            Text("Waiting for project news…")
                .font(.caption).foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
    private var status: String {
        if let unavailable = reader.unavailable {
            let retained = reader.displayed != nil ? "Showing last good updates. " : ""
            switch unavailable {
            case .busy: return retained + "News reader busy."
            case .deadline: return retained + "Refresh timed out."
            case .incompatibleResponse: return retained + "Unsupported news response."
            case .cancelled: return retained + "Refresh cancelled."
            case .unavailable: return retained + "Refresh unavailable."
            }
        }
        if reader.staged != nil { return "New updates are ready; your reading position is unchanged." }
        if reader.phase == .loading { return reader.displayed == nil ? "Loading…" : "Checking for updates…" }
        if let checkedAt = reader.checkedAt { return "Checked " + checkedAt.formatted(date: .omitted, time: .shortened) }
        return "Read-only recorded activity"
    }
}

@MainActor
private struct ProjectNewsRecordedDetail: View {
    let row: ProjectNewsRow
    @Environment(\.dismiss) private var dismiss
    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Recorded update").font(.headline)
            Text(ProjectNewsText.slice(row.event.title, bytes: 2048).value)
                .textSelection(.enabled).font(.body)
            Text(ProjectNewsText.slice(row.event.project, bytes: 128).value + " · "
                 + ProjectNewsText.slice(row.event.kind, bytes: 64).value + " · "
                 + ProjectNewsText.slice(row.event.ts, bytes: 96).value)
                .font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            Text("Display text is bounded. Event labels are not run or receipt identifiers.")
                .font(.caption2).foregroundStyle(.secondary)
            if let url = ProjectNewsText.sourceURL(row.event.url) {
                Button("Open recorded source") { LinkOpen.open(url) }
            } else {
                Text("No precise source link was recorded for this update.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
        }.padding(Space.lg).frame(width: 440)
    }
}
