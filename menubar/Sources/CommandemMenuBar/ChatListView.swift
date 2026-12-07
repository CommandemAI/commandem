import AppKit
import SwiftUI

// ChatListView -- the VIRTUALIZED chat transcript. Behind COMMANDEM_CHAT_LIST
// (env) or the persisted `commandem.chatList` preference; default OFF.
//
// WHY IT EXISTS. Owner question, 2026-08-18: "can't we look at how VS Code
// handles chat sessions? it doesn't have these issues and it's open-source."
// It does not have them because its chat is a DOM list behind its own list
// widget: every row is measured ONCE into a HEIGHT CACHE, absolutely
// positioned, and only the rows intersecting the viewport are realized.
// Nothing re-measures while you scroll, and rows keep every per-message
// control.
//
// The two shapes this app already had are the ENDPOINTS of that idea:
//
//   SwiftUI ScrollView + LazyVStack -- rows negotiate with the stack, the
//     stack re-queries alignment guides, and the scroll view re-runs the whole
//     placement per tick. This is the shape every field wedge samples into
//     (942 explicitAlignment frames, ~150 StackLayout.placeChildren, ~0 app
//     frames) and the one the owner cannot scroll without freezing.
//   One TextKit document (AppKitTranscriptView) -- 229x cheaper, but a
//     document cannot hold an action bar, tool expanders or approval cards,
//     and the owner explicitly chose to keep those.
//
// REFUTED AFTER BUILDING -- READ THIS BEFORE REACHING FOR IT AGAIN.
// Against the REAL shipped transcript (ChatListProbeTests, matched scroll,
// match 1.00, 5 interleaved reps, 40 messages): ChatTranscriptView 8411us per
// scroll pass vs ChatListView 14084us. The list is 1.7x WORSE than what ships.
//
// Why the pre-build probe disagreed, stated plainly because it is the lesson:
// ChatRowHostProbeTests compared against a RAW 40-row LazyVStack, and this app
// never renders that. The shipped transcript already clamps the painted window
// (~19 messages at the 12k layout budget) and routes all but the last ~6
// through a TextKit document -- so the real baseline was already most of the
// way to a document, and virtualizing rows re-introduces N SwiftUI graphs to
// beat something that had already stopped paying for them. A probe against a
// shape you do not ship measures a strawman.
//
// IT IS DELIBERATELY NOT WIRED INTO THE PANE. Adding a third arm to the
// transcript branch broke ChatMessageRow's .equatable() skip boundary --
// ChatMessageRowBodyEvalTests caught it immediately (row body ran 2x instead
// of 1x on an unrelated parent change), the SAME failure the AppKit arm's
// comment warns about. A refuted path does not get to cost the shipped one a
// render boundary, so the call site stays two-armed and this file stands on
// its own as the record of the measurement.
//
// Delete it if it never finds another use.
//
// SUPERSEDED MEASUREMENT (ChatRowHostProbeTests, matched scroll, match 1.00,
// 5 interleaved reps, 40 real ChatMessageRows): LazyVStack 178689us per scroll
// pass vs 27004us virtualized -- 6.6x, 85% cheaper, with every affordance
// intact. Recorded honestly: the first version of that probe hosted all 40 rows
// with NO windowing and came back 17% WORSE. Per-row hosting is not the
// mechanism; virtualization is.
//
// THE ONE PROPERTY THAT MAKES IT WORK: an NSHostingView is a layout ROOT. A
// row's size is negotiated only within itself and never with its siblings, so
// the cross-row alignment recursion -- the thing the wedge is made of -- cannot
// form. Everything else here (height cache, realized window, follow-to-bottom)
// is bookkeeping in service of that.

/// One item in the list. Rows are the point; the rest are the chrome the
/// SwiftUI transcript renders as siblings of its ForEach, kept so the
/// virtualized path is not an affordance downgrade.
enum ChatListItem: Identifiable {
    case earlierBanner(Int)                 // "Show N earlier messages"
    case truncatedNote                      // bounded replay, fully expanded
    case newDivider                         // "New" -- first unseen message
    case resumedLabel(String)               // "resumed session - earlier above"
    case message(CommandemChat.ChatMessage)

    var id: String {
        switch self {
        case .earlierBanner(let n): return "banner:\(n)"
        case .truncatedNote: return "truncated"
        case .newDivider: return "newdivider"
        case .resumedLabel(let after): return "resumed:\(after)"
        case .message(let m): return "msg:\(m.id)"
        }
    }

    /// What the height cache keys on. A message's height changes when its TEXT
    /// or its tool-expansion changes, so both ride the key -- a stale height is
    /// the one bug a virtualized list cannot recover from visually.
    func cacheKey(toolExpanded: Bool) -> String {
        switch self {
        case .message(let m):
            return "\(m.id)|\(m.text.utf8.count)|\(toolExpanded ? 1 : 0)|\(m.queued ? 1 : 0)"
        default:
            return id
        }
    }
}

/// The inputs a row needs. Passed explicitly rather than via the SwiftUI
/// environment, because each row is hosted in its OWN NSHostingView and an
/// environment does not cross that boundary -- the constraint that decides this
/// design, so it is stated where it bites.
struct ChatListStyle: Equatable, Hashable {
    var bubbleColorName: String
    var fontDesignName: String
    var fontSizeName: String
    var densityName: String
    var busy: Bool
}

@MainActor
final class ChatListDocView: NSView {
    var renderContext = RenderWatch.Context.unknown

    // MARK: content
    var items: [ChatListItem] = []
    var style = ChatListStyle(bubbleColorName: "Blue", fontDesignName: "System",
                              fontSizeName: "100", densityName: "regular",
                              busy: false)
    var expandedTools: Set<UUID> = []
    var userIndex: [UUID: Int] = [:]
    var actions: ChatRowActions?
    var needsYouMessage: UUID?
    var onShowAllHistory: (() -> Void)?

    // MARK: geometry
    private var heights: [CGFloat] = []
    private var offsets: [CGFloat] = []
    private var cacheKeys: [String] = []
    /// Height cache keyed by (item cache key, width). Survives reloads, so an
    /// unchanged message is never re-measured -- the property the whole design
    /// rests on.
    private var heightCache: [String: CGFloat] = [:]
    private var measuredWidth: CGFloat = 0
    private var live: [Int: NSView] = [:]

    private let spacing: CGFloat = 10
    private let inset: CGFloat = 16
    /// Realize a screen's worth beyond the viewport so a fast flick does not
    /// show blank space before layout catches up.
    private let overscan: CGFloat = 600

    override var isFlipped: Bool { true }

    /// Used only if a host is realized before the pane wires its actions in --
    /// a row that silently does nothing is better than a crash, and the wiring
    /// is asserted by the pane's own tests.
    static let noopActions = ChatRowActions(
        copy: { _ in }, reply: { _ in }, editRewind: { _ in }, copyToComposer: { _ in },
        resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })

    // MARK: - measurement

    /// Rebuild offsets, measuring only items whose cache key changed. Returns
    /// the total content height.
    @discardableResult
    func reflow(width: CGFloat) -> CGFloat {
        let rowWidth = max(1, width - inset * 2)
        if rowWidth != measuredWidth {
            // A width change invalidates every measurement -- text rewraps.
            heightCache.removeAll(keepingCapacity: true)
            measuredWidth = rowWidth
        }
        heights.removeAll(keepingCapacity: true)
        offsets.removeAll(keepingCapacity: true)
        cacheKeys.removeAll(keepingCapacity: true)
        var y: CGFloat = spacing
        for item in items {
            let flagged = isNeedsYou(item) ? "1" : "0"
            let key = item.cacheKey(toolExpanded: isExpanded(item)) + "|ny\(flagged)@\(Int(rowWidth))"
            let h: CGFloat
            if let cached = heightCache[key] {
                h = cached
            } else {
                h = measure(item, width: rowWidth)
                heightCache[key] = h
            }
            cacheKeys.append(key)
            offsets.append(y)
            heights.append(h)
            y += h + spacing
        }
        return y
    }

    private func isExpanded(_ item: ChatListItem) -> Bool {
        if case .message(let m) = item { return expandedTools.contains(m.id) }
        return false
    }

    private func isNeedsYou(_ item: ChatListItem) -> Bool {
        if case .message(let m) = item, m.role == "assistant", m.id == needsYouMessage { return true }
        return false
    }

    private func measure(_ item: ChatListItem, width: CGFloat) -> CGFloat {
        let host = makeHost(item)
        host.frame.size.width = width
        return max(1, host.fittingSize.height)
    }

    // MARK: - realization

    @ViewBuilder
    private func content(_ item: ChatListItem) -> some View {
        switch item {
        case .message(let m):
            ChatMessageRow(message: m,
                           bubbleColorName: style.bubbleColorName,
                           fontDesignName: style.fontDesignName,
                           fontSizeName: style.fontSizeName,
                           densityName: style.densityName,
                           busy: style.busy,
                           toolExpanded: expandedTools.contains(m.id),
                           userIndex: userIndex[m.id],
                           needsYou: m.role == "assistant" && m.id == needsYouMessage,
                           actions: actions ?? Self.noopActions)
        case .earlierBanner(let n):
            Button { self.onShowAllHistory?() } label: {
                Label("Show \(n) earlier message\(n == 1 ? "" : "s")", systemImage: "arrow.up")
                    .font(.caption)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 6)
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.secondary)
        case .truncatedNote:
            Text("Earlier messages are not in this replay.")
                .font(.caption2).foregroundStyle(.tertiary)
                .frame(maxWidth: .infinity)
        case .newDivider:
            HStack(spacing: 8) {
                Rectangle().fill(Color.accentColor.opacity(0.5)).frame(height: 1)
                Text("New").font(.caption2.weight(.semibold)).foregroundStyle(Color.accentColor)
                Rectangle().fill(Color.accentColor.opacity(0.5)).frame(height: 1)
            }
            .padding(.vertical, 4)
            .accessibilityLabel("New messages below")
        case .resumedLabel:
            Label("resumed session - earlier messages above", systemImage: "arrow.uturn.backward")
                .font(.caption2).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 4)
                .accessibilityLabel("Resumed session. Earlier messages are above.")
        }
    }

    private func makeHost(_ item: ChatListItem) -> NSView {
        let host = NSHostingView(rootView: AnyView(content(item).environment(\.renderContext, renderContext)))
        // Never let a host stretch itself: the list owns vertical geometry.
        host.translatesAutoresizingMaskIntoConstraints = true
        return host
    }

    override func layout() {
        super.layout()
        realizeWindow()
    }

    /// Add hosts for the rows intersecting the viewport (plus overscan), drop
    /// the rest. This is the whole point: layout cost scales with the VIEWPORT,
    /// not with the transcript.
    func realizeWindow() {
        guard !items.isEmpty else { return }
        let visible: CGRect
        if let clip = enclosingScrollView?.contentView {
            visible = clip.documentVisibleRect.insetBy(dx: 0, dy: -overscan)
        } else {
            visible = bounds
        }
        var wanted = Set<Int>()
        for i in items.indices where i < offsets.count
            && offsets[i] + heights[i] >= visible.minY && offsets[i] <= visible.maxY {
            wanted.insert(i)
        }
        for (i, v) in live where !wanted.contains(i) {
            v.removeFromSuperview()
            live[i] = nil
        }
        for i in wanted where live[i] == nil {
            let host = makeHost(items[i])
            host.frame = NSRect(x: inset, y: offsets[i],
                                width: max(1, bounds.width - inset * 2), height: heights[i])
            addSubview(host)
            live[i] = host
        }
        RenderWatch.tick("ChatListRealize", context: renderContext)
    }

    /// Drop every realized host (used when content identity changes wholesale,
    /// e.g. a project switch) so stale rows can never be reused.
    func dropRealized() {
        for (_, v) in live { v.removeFromSuperview() }
        live.removeAll(keepingCapacity: true)
    }

    /// Y offset of a message, for find/jump targets.
    func offset(ofMessage id: UUID) -> CGFloat? {
        for (i, item) in items.enumerated() {
            if case .message(let m) = item, m.id == id, i < offsets.count { return offsets[i] }
        }
        return nil
    }
}

/// The SwiftUI seam. One representable, one AppKit scroll view, no SwiftUI
/// scroll container -- so the pane proposes ONE size to this view and never
/// sees the content, which is what keeps the cross-row negotiation from
/// forming at all.
struct ChatListView: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    let project: String
    // VALUES, not the chat object: a representable's updateNSView is not a
    // SwiftUI body, so a read of `chat.messages` in there would subscribe to
    // NOTHING and the list would silently stop updating. The parent pane's
    // body does the reading (the same contract AppKitTranscriptView uses), so
    // the dependency is where SwiftUI can see it.
    let messages: [CommandemChat.ChatMessage]
    let historyTruncated: Bool
    let userIndex: [UUID: Int]
    let style: ChatListStyle
    let expandedTools: Set<UUID>
    let showAllHistory: Bool
    let findScrollTarget: UUID?
    let onShowAllHistory: () -> Void
    let actions: ChatRowActions
    /// The message the Needs you pill sits on. nil hides it. Included in the
    /// content key because the pill changes that row height.
    var needsYouMessage: UUID? = nil

    /// Armed by env (either direction, the per-invocation hatch a probe needs)
    /// or the persisted preference. Default OFF: the SwiftUI transcript stays
    /// byte-identical while this is off, and a renderer swap is the kind of
    /// change that earns an opt-in.
    static let defaultsKey = "commandem.chatList"
    static var enabled: Bool {
        switch ProcessInfo.processInfo.commandemEnv("CHAT_LIST") {
        case "1": return true
        case "0": return false
        default: return UserDefaults.standard.bool(forKey: defaultsKey)
        }
    }

    /// The item list, built from the SAME displayed-window math the SwiftUI
    /// transcript uses -- the clamp, the budget and the banner are policy and
    /// must not fork between renderers.
    static func items(messages: [CommandemChat.ChatMessage],
                      showAll: Bool,
                      historyTruncated: Bool,
                      newMarker: Date?) -> [ChatListItem] {
        let displayed = ChatTranscriptView.displayedMessages(messages: messages, showAll: showAll)
        let hidden = ChatTranscriptView.hiddenHistoryCount(messages: messages, showAll: showAll)
        var out: [ChatListItem] = []
        if hidden > 0 {
            out.append(.earlierBanner(hidden))
        } else if showAll && historyTruncated {
            out.append(.truncatedNote)
        }
        let boundary = ChatTranscriptView.firstNewBoundary(displayed, marker: newMarker)
        for (i, m) in displayed.enumerated() {
            if i == boundary { out.append(.newDivider) }
            out.append(.message(m))
            if m.historical, i + 1 < displayed.count, !displayed[i + 1].historical {
                out.append(.resumedLabel(m.id.uuidString))
            }
        }
        return out
    }

    final class Coordinator {
        var contentKey: Int = 0
        var project: String = ""
        var lastTarget: UUID?
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true
        let doc = ChatListDocView()
        doc.renderContext = renderContext
        scroll.documentView = doc
        // Realize on every scroll tick: the clip view posts bounds changes, and
        // the realized window is what makes cost track the viewport.
        scroll.contentView.postsBoundsChangedNotifications = true
        NotificationCenter.default.addObserver(
            forName: NSView.boundsDidChangeNotification,
            object: scroll.contentView, queue: .main) { [weak doc] _ in
                MainActor.assumeIsolated { doc?.realizeWindow() }
            }
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let doc = scroll.documentView as? ChatListDocView else { return }
        let hostChanged = doc.renderContext != renderContext
        doc.renderContext = renderContext
        let _ = RenderWatch.tick("ChatList[\(project)]", context: renderContext)
        let items = Self.items(messages: messages, showAll: showAllHistory,
                               historyTruncated: historyTruncated, newMarker: nil)
        // Cheap identity of everything that changes geometry. Recomputing the
        // flow is O(items) over a HEIGHT CACHE, so an unchanged message costs a
        // dictionary hit, not a measurement.
        var hasher = Hasher()
        hasher.combine(items.count)
        for it in items { hasher.combine(it.cacheKey(toolExpanded: expandedTools.contains(messageID(it) ?? UUID()))) }
        hasher.combine(style)
        hasher.combine(needsYouMessage)
        hasher.combine(scroll.contentSize.width)
        let key = hasher.finalize()

        let switchedProject = context.coordinator.project != project
        if switchedProject { doc.dropRealized() }
        context.coordinator.project = project

        doc.items = items
        doc.style = style
        doc.expandedTools = expandedTools
        doc.userIndex = userIndex
        doc.actions = actions
        doc.needsYouMessage = needsYouMessage
        doc.onShowAllHistory = onShowAllHistory

        if key != context.coordinator.contentKey || switchedProject {
            let wasAtBottom = atBottom(scroll)
            let height = doc.reflow(width: scroll.contentSize.width)
            doc.frame = NSRect(x: 0, y: 0, width: scroll.contentSize.width, height: height)
            doc.dropRealized()          // offsets moved; stale frames are worse than a rebuild
            doc.realizeWindow()
            context.coordinator.contentKey = key
            if wasAtBottom || switchedProject { scrollToBottom(scroll, doc: doc) }
        } else if hostChanged {
            doc.dropRealized()
            doc.realizeWindow()
        }

        // Find/jump: scroll a specific message into view, once per target.
        if let target = findScrollTarget, target != context.coordinator.lastTarget,
           let y = doc.offset(ofMessage: target) {
            scroll.contentView.scroll(to: NSPoint(x: 0, y: max(0, y - 40)))
            scroll.reflectScrolledClipView(scroll.contentView)
            doc.realizeWindow()
        }
        context.coordinator.lastTarget = findScrollTarget
    }

    private func messageID(_ item: ChatListItem) -> UUID? {
        if case .message(let m) = item { return m.id }
        return nil
    }

    /// Follow mode from the scroll view's OWN geometry -- no sentinel view, no
    /// realization race, no 0.25s debounce. The sentinel existed because a
    /// LazyVStack gives no scroll geometry; an NSScrollView does.
    private func atBottom(_ scroll: NSScrollView) -> Bool {
        let vis = scroll.contentView.documentVisibleRect
        let h = scroll.documentView?.frame.height ?? 0
        return vis.maxY >= h - 24
    }

    private func scrollToBottom(_ scroll: NSScrollView, doc: ChatListDocView) {
        let y = max(0, doc.frame.height - scroll.contentView.bounds.height)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
        scroll.reflectScrolledClipView(scroll.contentView)
        doc.realizeWindow()
    }
}
