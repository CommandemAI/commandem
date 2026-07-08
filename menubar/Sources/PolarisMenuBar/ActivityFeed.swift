import SwiftUI

// The home news-feed: a cross-project activity stream (commits, agent runs,
// check transitions, deploys) with LOCAL comments, like a project-history
// timeline. Fetches `polaris activity --json`; a comment shells `polaris
// comment`. Rows are Equatable child structs (the render-perf doctrine,
// ChatMessageRow pattern) so a reload or a keystroke in one composer
// re-renders only what changed, not the whole feed.
struct ActivityFeedView: View {
    @ObservedObject var model: PolarisModel
    @State private var events: [PolarisActivity.Event] = []
    @State private var loading = true
    // Exactly one event's inline composer is open at a time (feed-level state),
    // so we never mount N live text fields.
    @State private var commentingOn: String?
    @State private var kindFilter: String?               // nil = all kinds
    @State private var detailEvent: PolarisActivity.Event? // tapped item -> detail sheet

    private static let kindOrder = ["commit", "run", "check", "deploy"]

    var body: some View {
        let shown = kindFilter == nil ? events : events.filter { $0.kind == kindFilter }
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
                Text("No \(kindFilter ?? "") events in the feed.")
                    .foregroundStyle(.secondary).font(.callout)
            } else {
                ForEach(shown) { e in
                    ActivityEventRow(
                        event: e,
                        isComposing: commentingOn == e.id,
                        onOpenDetail: { detailEvent = e },
                        onStartComment: { commentingOn = e.id },
                        onCancelComment: { if commentingOn == e.id { commentingOn = nil } },
                        onSubmitComment: { text in Task { await submit(eventID: e.id, text: text) } })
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

    // Filter chips for the kinds actually present, "All" first.
    private var filterChips: some View {
        let present = ActivityFeedView.kindOrder.filter { k in events.contains { $0.kind == k } }
        return HStack(spacing: 6) {
            chip("All", nil)
            ForEach(present, id: \.self) { chip($0.capitalized, $0) }
        }
    }

    private func chip(_ label: String, _ kind: String?) -> some View {
        let on = kindFilter == kind
        return Button { kindFilter = kind } label: {
            Text(label).font(.caption2)
                .padding(.horizontal, 8).padding(.vertical, 3)
                .background(on ? Color.accentColor : Color.secondary.opacity(0.15),
                            in: Capsule())
                .foregroundStyle(on ? Color.white : .secondary)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? [.isSelected] : [])
    }

    private func workingDir(for project: String) -> String? {
        model.projects.first(where: { $0.name == project })?.workingDir
    }

    private func reload() async {
        if events.isEmpty { loading = true }
        let fresh = await PolarisActivity.recent(polarisPath: model.polarisPath, limit: 30) ?? []
        loading = false
        if fresh != events { events = fresh } // assign only on change (poll doctrine)
    }

    private func submit(eventID: String, text: String) async {
        let ok = await PolarisActivity.comment(polarisPath: model.polarisPath,
                                               eventID: eventID, text: text)
        commentingOn = nil
        if ok { await reload() }
    }
}

// One feed item + its comments + an inline composer. Equatable on the event
// value + isComposing; the action closures are excluded (they defeat SwiftUI's
// diffing and read live state at tap time).
struct ActivityEventRow: View, Equatable {
    let event: PolarisActivity.Event
    let isComposing: Bool
    let onOpenDetail: () -> Void
    let onStartComment: () -> Void
    let onCancelComment: () -> Void
    let onSubmitComment: (String) -> Void

    static var bodyEvalProbe: ((PolarisActivity.Event) -> Void)?

    static func == (l: ActivityEventRow, r: ActivityEventRow) -> Bool {
        l.event == r.event && l.isComposing == r.isComposing
    }

    @State private var draft = ""

    var body: some View {
        let _ = RenderWatch.tick("ActivityEventRow")
        let _ = Self.bodyEvalProbe?(event)
        let comments = event.comments ?? []
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: Space.sm) {
                Image(systemName: kindGlyph).font(.caption)
                    .foregroundStyle(kindColor).frame(width: 16)
                    .accessibilityLabel(event.kind)
                Text(event.project).font(.callout.weight(.semibold))
                Text(event.title).font(.caption).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
                Spacer()
                Image(systemName: "chevron.right").font(.caption2).foregroundStyle(.tertiary)
                Text(ActivityEventRow.relAge(event.ts)).font(.caption2)
                    .foregroundStyle(.secondary).monospacedDigit()
            }
            // Tap the item to see its detail (a commit's changed files + diff).
            .contentShape(Rectangle())
            .onTapGesture { onOpenDetail() }

            ForEach(comments) { c in
                HStack(alignment: .top, spacing: 5) {
                    Image(systemName: "text.bubble").font(.caption2).foregroundStyle(.tertiary)
                    Text(c.text).font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(.leading, 22)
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
                .padding(.leading, 22)
            } else {
                Button { onStartComment() } label: {
                    Label(comments.isEmpty ? "Comment" : "Comment (\(comments.count))",
                          systemImage: "bubble.left").font(.caption2)
                }
                .buttonStyle(.borderless)
                .padding(.leading, 22)
            }
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    private func fire() {
        let t = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        onSubmitComment(t)
        draft = ""
    }

    private var kindGlyph: String {
        switch event.kind {
        case "commit": return "arrow.triangle.branch"
        case "run": return "cpu"
        case "deploy": return "shippingbox"
        default: return "checkmark.seal" // check
        }
    }

    private var kindColor: Color {
        if let ok = event.ok { return ok ? StatusPalette.good : StatusPalette.bad }
        return event.kind == "commit" ? Color.accentColor : .secondary
    }

    // relAge renders an ISO8601 timestamp as "2m" / "3h" / "5d"; falls back to
    // the raw date prefix if it can't parse.
    static func relAge(_ iso: String) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        var date = f.date(from: iso)
        if date == nil {
            f.formatOptions = [.withInternetDateTime]
            date = f.date(from: iso)
        }
        guard let d = date else { return String(iso.prefix(10)) }
        let s = Date().timeIntervalSince(d)
        if s < 60 { return "now" }
        if s < 3600 { return "\(Int(s / 60))m" }
        if s < 86400 { return "\(Int(s / 3600))h" }
        return "\(Int(s / 86400))d"
    }
}
