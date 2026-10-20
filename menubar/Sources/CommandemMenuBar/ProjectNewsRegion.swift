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
    private var document: NSAttributedString?

    func text(for value: ProjectNewsSnapshot) -> NSAttributedString {
        let palette = ThemeStore.current?.foreground
        if snapshot == value.response.snapshotId, foreground == palette, let document { return document }
        let primary = palette.flatMap { NSColor(hex: $0) } ?? NSColor.labelColor
        let output = NSMutableAttributedString(string: "")
        let titleStyle = NSMutableParagraphStyle()
        titleStyle.lineBreakMode = .byTruncatingTail
        titleStyle.paragraphSpacing = 1
        let metaStyle = titleStyle.mutableCopy() as! NSMutableParagraphStyle
        metaStyle.paragraphSpacing = 6
        for (index, row) in value.rows.prefix(5).enumerated() {
            let title = ProjectNewsText.slice(row.event.title, bytes: 1024).value
            let kind = ProjectNewsText.slice(row.event.kind, bytes: 64).value
            let time = ProjectNewsText.slice(row.event.ts, bytes: 96).value
            // Opaque local row links never attach an unbounded raw URL or
            // interpret a timestamp-based legacy ID as a Replay run identity.
            let link = URL(string: "news-row://record/\(index)")!
            output.append(NSAttributedString(string: (title.isEmpty ? "Recorded update" : title) + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 11, weight: .medium),
                .foregroundColor: primary, .paragraphStyle: titleStyle, .link: link,
            ]))
            let result = row.event.ok.map { $0 ? " · Successful" : " · Needs attention" } ?? ""
            output.append(NSAttributedString(string: time + " · " + kind + result + "\n", attributes: [
                .font: NSFont.systemFont(ofSize: 9), .foregroundColor: primary.withAlphaComponent(0.65),
                .paragraphStyle: metaStyle, .link: link,
            ]))
        }
        precondition(output.string.utf8.count <= 8192)
        let frozen = NSAttributedString(attributedString: output)
        snapshot = value.response.snapshotId; foreground = palette; document = frozen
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
            if let url = link as? URL, url.scheme == "news-row", url.host == "record",
               let index = Int(url.lastPathComponent), (0..<5).contains(index) { onRow?(index) }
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
    let height: CGFloat
    var configuration: ProjectNewsViewConfiguration? = nil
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
                ProjectNewsCard(reader: reader, compact: height < 100, onRefresh: { mount.retry() })
                    .id(scope)
            } else {
                HStack {
                    Label("Project news", systemImage: "newspaper").font(.caption.weight(.semibold))
                    Spacer()
                    Text(mount.state?.scope == scope && mount.state?.unavailable == .busy
                         ? "Busy — try again" : "Not available yet").font(.caption2).foregroundStyle(.secondary)
                    Button("Retry") { mount.retry() }.buttonStyle(.borderless)
                }.padding(Space.sm)
            }
        }
        .frame(maxWidth: .infinity).frame(height: height)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("project.news.region")
        .background(ProjectNewsVisibilityProbe(policy: configuration?.visibility ?? .orderedWindow,
            onVisibility: { mount.setVisible($0) }, onDismantle: { mount.stop(reason: "probeDismantle") }))
        .task(id: scope) { mount.configure(project: project, executable: executable, sessions: sessions) }
        .onDisappear { mount.stop(reason: "onDisappear") }
    }
}

@MainActor
private struct ProjectNewsCard: View {
    @ObservedObject var reader: ProjectNewsReader
    var compact: Bool
    let onRefresh: () -> Void
    @State private var memo = ProjectNewsDocumentMemo()
    @State private var selected: ProjectNewsRow?
    @State private var showingCompactNews = false

    var body: some View {
        let _ = RenderWatch.tick("ProjectNewsCard")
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
            document.frame(maxWidth: .infinity, maxHeight: .infinity)
            Text("Recent retained activity · Older paging unavailable")
                .font(.system(size: 9)).foregroundStyle(.secondary).lineLimit(1).frame(height: 12)
        }.padding(Space.sm)
    }
    @ViewBuilder private var document: some View {
        if let snapshot = reader.displayed, !snapshot.rows.isEmpty {
            ProjectNewsDocumentView(text: memo.text(for: snapshot), onRow: { index in
                if snapshot.rows.indices.contains(index) { selected = snapshot.rows[index] }
            })
        } else {
            Text(reader.displayed != nil ? "No retained updates for this project." : "Waiting for project news…")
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
    @Environment(\.openURL) private var openURL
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
                Button("Open recorded source") { openURL(url) }
            } else {
                Text("No precise source link was recorded for this update.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
        }.padding(Space.lg).frame(width: 440)
    }
}
