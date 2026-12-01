import AppKit
import SwiftUI

// SidebarHoverCard: a read-only hover card for a sidebar project row,
// shown after a dwell delay. See docs/design-sidebar-hover-card.md for the
// full trigger/evidence/mechanism/limits record (owner request, 2026-10-15:
// "we should have better sidebar hover info like a card for that too ...
// especially for the condensed view").
//
// Three pieces, in this one file:
//   - SidebarCardHoverIntent: the pure dwell/grace timing decision.
//   - SidebarHoverCardModel: the pure, testable data shape the card renders
//     (+ SidebarHoverCardView, its SwiftUI content).
//   - SidebarHoverCardController: the single AppKit panel that hosts it.

// MARK: - Timing

// SidebarCardHoverIntent mirrors HoverIntent's shape (ProjectRow's
// quick-action reveal delay) but with its OWN, slower constants: a full
// card is a bigger, more visually prominent commitment than three small
// icons, so it should read as even more deliberately dwelled-on, not
// pass-through -- re-triggering the owner's "fires too eagerly" complaint
// on a BIGGER element would be worse than on the original icon capsule.
// 0.6s sits in the middle of the owner's own "~0.5-0.7s" range and is
// close to AppKit's own default tooltip delay, so it doesn't feel foreign.
enum SidebarCardHoverIntent {
    static let delay: TimeInterval = 0.6
    // The card is click-through (SidebarHoverCardController.ignoresMouseEvents)
    // and carries no interactive content, so there is nothing to "move the
    // pointer into" -- the grace exists only to absorb a momentary gap
    // between adjacent rows while scanning down the list, not to protect a
    // mouse transit into the card itself.
    static let exitGrace: TimeInterval = 0.15

    static func isPastDelay(elapsed: TimeInterval) -> Bool { elapsed >= delay }
    static func isPastGrace(elapsed: TimeInterval) -> Bool { elapsed >= exitGrace }
}

// MARK: - Data

// Derived from already-decoded project fields plus one bounded, off-main
// ledger snapshot after hover dwell. Ledger records are observations, not
// proof of open tabs or currently live processes. See the design update.
struct SidebarHoverCardModel: Equatable {
    struct ChatLane: Equatable, Identifiable {
        // busy/idle/awaitingApproval mirror ChatLaneStateVocab exactly
        // (WireVocab.swift) -- the SAME three observed states the ledger
        // writer persists. `.unknown` is the nil-metadata case (no turn
        // observed yet, or an older ledger entry predating this field) --
        // not a fourth writer-observed state, per ChatLaneStateVocab's own
        // doc comment ("unknown is not a writer-observed state").
        enum Activity: Equatable { case busy, idle, awaitingApproval, unknown }
        var id: String { agentLabel + "\u{1}" + preferenceKey }
        let preferenceKey: String
        let agentLabel: String
        let activity: Activity
        /// RFC3339 observed turn-end instant (ChatProcessLedger.Entry.
        /// lastTurnEnd), formatted for display by the view. nil when no
        /// turn has completed yet (a fresh/still-busy lane). `var` (not
        /// `let`) + a default so the synthesized memberwise init actually
        /// OFFERS this as an optional parameter -- a `let` with a default
        /// value is excluded from the memberwise init entirely (a `let` +
        /// `= value` is "already initialized", not "defaulted"), which is
        /// why the equivalent `let` declaration failed to compile here with
        /// "extra argument 'lastTurnEnd' in call" at every existing
        /// 3-argument call site. Matches CommandemProject's own convention
        /// for optional/defaulted fields (`var urgency: Int? = nil`, etc).
        var lastTurnEnd: String? = nil
    }

    let projectName: String
    let avatar: ProjectAvatar
    let bucketLabel: String
    let bucketColor: Color
    /// The one-line actionable reason (rules.Suggest), present only when
    /// the Go core populated `suggest` (attention projects).
    let reason: String?
    let branch: String?
    let dirty: Bool?
    let ahead: Int
    let behind: Int
    let group: String?
    let tags: [String]
    let pendingApprovals: Int
    let boardUnread: Int
    /// Current agent/long-run activity, already prefix-clipped for display.
    /// nil = nothing running.
    let runningSummary: String?
    let chatLanes: [ChatLane]
    /// Compact "3h ago" (recencyText(p)); "" when unknown.
    let lastActivity: String
    var chatSnapshotAvailable: Bool = true
    /// The FULL, untruncated last-action text (fullActionText(p, active:)) --
    /// distinct from `reason` (rules.Suggest, attention-only) and from the
    /// row's own 44-char clipText'd status line. nil when there's nothing to
    /// show. See fullActionText's doc comment for why this field exists.
    /// `var` (not `let`), matching ChatLane.lastTurnEnd's own doc comment
    /// above: a `let` with a default value is excluded from the synthesized
    /// memberwise init entirely ("already initialized", not "defaulted"),
    /// which would make `build()`'s explicit `fullAction:` argument below
    /// fail to compile as an "extra argument" rather than simply override
    /// the default.
    var fullAction: String? = nil

    static let empty = SidebarHoverCardModel(
        projectName: "", avatar: ProjectAvatar(), bucketLabel: "", bucketColor: .secondary,
        reason: nil, branch: nil, dirty: nil, ahead: 0, behind: 0, group: nil, tags: [],
        pendingApprovals: 0, boardUnread: 0, runningSummary: nil, chatLanes: [], lastActivity: "")

    var hasGitState: Bool { branch != nil || dirty != nil || ahead > 0 || behind > 0 }

    // One string shared by the card's own accessibilityLabel AND the row's
    // accessibilityHint, so a VoiceOver user gets the identical summary a
    // sighted user gets from hovering -- see the design doc's
    // "Accessibility / Reduce Motion" section for why this must not drift
    // into two hand-written strings.
    var accessibilitySummary: String {
        var parts: [String] = []
        if let reason, !reason.isEmpty { parts.append(reason) }
        if let branch, !branch.isEmpty {
            var g = "branch \(branch)"
            if dirty == true { g += ", dirty" }
            if ahead > 0 { g += ", \(ahead) ahead" }
            if behind > 0 { g += ", \(behind) behind" }
            parts.append(g)
        }
        if let runningSummary { parts.append(runningSummary) }
        if !chatLanes.isEmpty {
            parts.append("\(chatLanes.count) recorded chat \(chatLanes.count == 1 ? "tab" : "tabs")")
            let awaiting = chatLanes.filter { $0.activity == .awaitingApproval }.count
            if awaiting > 0 {
                parts.append("\(awaiting) last observed awaiting approval")
            }
        }
        if !chatSnapshotAvailable { parts.append("Chat observations unavailable") }
        if pendingApprovals > 0 {
            parts.append("\(pendingApprovals) pending approval\(pendingApprovals == 1 ? "" : "s")")
        }
        if !tags.isEmpty { parts.append("tags: " + tags.joined(separator: ", ")) }
        if let fullAction, !fullAction.isEmpty { parts.append(fullAction) }
        if !lastActivity.isEmpty { parts.append("last activity \(lastActivity)") }
        return parts.joined(separator: ", ")
    }

    /// Pure derivation: given the project plus the SAME bucket label/color
    /// the row's own dot and accessibility text already use (statusColor/
    /// statusText in CommandemWindow), build the card's data. Deliberately
    /// takes bucketLabel/bucketColor as INPUT rather than re-deriving
    /// attention/active from the project -- a second derivation is exactly
    /// how a card and its row could silently disagree. `active` IS taken as
    /// input for the same reason sidebarRowDetail's caller passes it to
    /// lastActionLine -- it selects fullActionText's live-summary branch;
    /// default false keeps every existing (pre-fullAction) call site valid.
    static func build(project p: CommandemProject, bucketLabel: String, bucketColor: Color,
                      chatLanes: [ChatLane], chatSnapshotAvailable: Bool = true,
                      active: Bool = false) -> SidebarHoverCardModel {
        let g = p.git
        var runningSummary: String? = nil
        if let agent = p.agent, let phase = agent.phase, !phase.isEmpty {
            let task = (agent.task?.isEmpty == false) ? ": " + clipText(agent.task!, 56) : ""
            runningSummary = "Agent \(phase)\(task)"
        } else if p.runningPID != nil {
            runningSummary = "Long-run active"
        }
        return SidebarHoverCardModel(
            projectName: p.name,
            avatar: ProjectAvatar(p, size: 32),
            bucketLabel: bucketLabel,
            bucketColor: bucketColor,
            reason: (p.suggest?.isEmpty == false) ? p.suggest : nil,
            branch: g?.branch,
            dirty: g?.dirty,
            ahead: g?.ahead ?? 0,
            behind: g?.behind ?? 0,
            group: (p.group?.isEmpty == false) ? p.group : nil,
            tags: p.tags ?? [],
            pendingApprovals: p.pendingApprovals ?? 0,
            boardUnread: p.boardUnread ?? 0,
            runningSummary: runningSummary,
            chatLanes: chatLanes,
            lastActivity: recencyText(p), chatSnapshotAvailable: chatSnapshotAvailable,
            fullAction: fullActionText(p, active: active))
    }

    /// Cheap, SYNCHRONOUS accessibility text -- no ChatRegistry read, unlike
    /// the full card model above. Built from the same already-decoded
    /// CommandemProject fields `rowDetail`/`statusColor` already read every
    /// tick, so it is safe to compute EAGERLY (every row, every render) and
    /// fold into the row's own accessibilityLabel/hint -- unlike the rich
    /// card (including chat-lane busy/idle), which stays hover-only because
    /// building it reads recorded, non-trivial state. A disclosed limit, not
    /// an oversight: see the design doc's "Accessibility / Reduce Motion"
    /// section. Some overlap with `build(...)` above is deliberate (both
    /// read `p.tags`/`p.group`/etc.) -- they serve different cost budgets
    /// (lazy+rich vs. eager+cheap), not the same purpose.
    static func accessibilityExtra(for p: CommandemProject) -> String {
        var parts: [String] = []
        if let g = p.group, !g.isEmpty { parts.append("group \(g)") }
        if let tags = p.tags, !tags.isEmpty { parts.append("tags " + tags.joined(separator: ", ")) }
        if let approvals = p.pendingApprovals, approvals > 0 {
            parts.append("\(approvals) pending approval\(approvals == 1 ? "" : "s")")
        }
        if let agent = p.agent, let phase = agent.phase, !phase.isEmpty {
            parts.append("agent \(phase)")
        } else if p.runningPID != nil {
            parts.append("long-run active")
        }
        let ago = recencyText(p)
        if !ago.isEmpty { parts.append("last activity \(ago)") }
        return parts.joined(separator: ", ")
    }

    /// Recorded observations, not a liveness check. A stale or dead proxy's
    /// record deliberately retains the same last-observed label. Preview,
    /// prompt, address and session ID never enter this display model.
    static func recordedChatLanes(from entries: [ChatProcessLedger.Entry],
                                  for projectName: String) -> [ChatLane] {
        entries.filter { $0.project == projectName }.map { entry in
            ChatLane(preferenceKey: entry.preferenceKey ?? "\(entry.pid)",
                     agentLabel: ChatAgentPrefs.label(entry.agent),
                     activity: activity(fromState: entry.state), lastTurnEnd: entry.lastTurnEnd)
        }.sorted { $0.agentLabel < $1.agentLabel }
    }

    /// Pure mapping from the ledger's wire state string to our display
    /// enum -- the SAME triplet ChatLaneStateVocab declares, plus the
    /// nil/unrecognized case. Split out so it is unit-testable without a
    /// live ledger file (SidebarHoverCardTests).
    static func activity(fromState raw: String?) -> ChatLane.Activity {
        guard let raw, let v = ChatLaneStateVocab(rawValue: raw) else { return .unknown }
        switch v {
        case .busy: return .busy
        case .idle: return .idle
        case .awaitingApproval: return .awaitingApproval
        }
    }
}

// MARK: - View

enum SidebarHoverCardVariant { case rich, light }

// SidebarHoverCardView is the card's SwiftUI content, hosted inside the
// controller's NSHostingView. `.rich` (condensed rail) carries the header
// (avatar/name/bucket/reason) the rail hides entirely; `.light` (full list)
// omits it because the row already shows name/status/reason -- see the
// design doc's "Full list vs. condensed rail" section.
struct SidebarHoverCardView: View {
    let model: SidebarHoverCardModel
    var variant: SidebarHoverCardVariant = .rich
    static let width: CGFloat = 280

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            if variant == .rich {
                HStack(spacing: Space.sm) {
                    model.avatar
                    VStack(alignment: .leading, spacing: 1) {
                        Text(model.projectName).font(Typography.projectName)
                        bucketPill
                    }
                }
                if let reason = model.reason {
                    Text(reason).font(.caption).foregroundStyle(.secondary)
                }
            } else {
                bucketPill
            }

            if model.hasGitState { Divider(); gitRow }
            if !model.tags.isEmpty || model.group != nil { Divider(); tagsRow }
            if model.runningSummary != nil || model.pendingApprovals > 0 || model.boardUnread > 0 {
                Divider(); activityRow
            }
            if !model.chatLanes.isEmpty || !model.chatSnapshotAvailable { Divider(); chatLanesSection }

            // fullAction: the hover card's answer to "the row's status line
            // got truncated -- where's the rest of it?" (owner report,
            // 2026-10-28). No `.lineLimit` here, so it wraps within the
            // card's fixed `Self.width` rather than clipping again; the
            // string itself is already bounded (sidebarHoverCardActionCap)
            // so wrapping can never grow the card unbounded.
            if model.fullAction != nil || !model.lastActivity.isEmpty {
                Divider()
                if let fullAction = model.fullAction, !fullAction.isEmpty {
                    Text(fullAction)
                        .font(.caption)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if !model.lastActivity.isEmpty {
                    Text("Last activity \(model.lastActivity)")
                        .font(.caption2).foregroundStyle(.secondary)
                }
            }
        }
        .padding(Space.md)
        .frame(width: Self.width, alignment: .leading)
        .fixedSize(horizontal: false, vertical: true)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.lg))
        .overlay(RoundedRectangle(cornerRadius: Radius.lg)
            .strokeBorder(Color.secondary.opacity(0.22), lineWidth: 0.5))
        .shadow(color: .black.opacity(0.22), radius: 14, y: 6)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(model.projectName), \(model.accessibilitySummary)")
    }

    private var bucketPill: some View {
        Text(model.bucketLabel)
            .font(.caption2).fontWeight(.semibold)
            .foregroundStyle(model.bucketColor)
            .padding(.horizontal, Space.xs).padding(.vertical, 1)
            .background(model.bucketColor.opacity(0.15), in: Capsule())
    }

    private var gitRow: some View {
        HStack(spacing: Space.xs) {
            Image(systemName: "arrow.triangle.branch").font(.caption2).foregroundStyle(.secondary)
            Text(model.branch ?? "(no branch)").font(.caption)
            if model.dirty == true {
                Text("dirty").font(.caption2).foregroundStyle(StatusPalette.warn)
            } else if model.dirty == false {
                Text("clean").font(.caption2).foregroundStyle(.secondary)
            }
            if model.ahead > 0 { Text("\(model.ahead)↑").font(.caption2).foregroundStyle(.secondary) }
            if model.behind > 0 { Text("\(model.behind)↓").font(.caption2).foregroundStyle(.secondary) }
            Spacer(minLength: 0)
        }
    }

    private var tagsRow: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let group = model.group {
                Label(group, systemImage: "folder").font(.caption2).foregroundStyle(.secondary)
            }
            if !model.tags.isEmpty {
                // Wrapped chip row, capped so one project with many tags
                // can never make the card unbounded (matches the "bounded,
                // never unbounded" FilesPane/transcript precedent).
                let shown = model.tags.prefix(8)
                FlowChips(items: Array(shown) + (model.tags.count > 8 ? ["+\(model.tags.count - 8) more"] : []))
            }
        }
    }

    private var activityRow: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let runningSummary = model.runningSummary {
                Label(runningSummary, systemImage: "bolt.fill").font(.caption)
            }
            if model.pendingApprovals > 0 {
                Label("\(model.pendingApprovals) pending approval\(model.pendingApprovals == 1 ? "" : "s")",
                      systemImage: "hand.raised.fill")
                    .font(.caption).foregroundStyle(StatusPalette.warn)
            }
            if model.boardUnread > 0 {
                Label("\(model.boardUnread) unread board message\(model.boardUnread == 1 ? "" : "s")",
                      systemImage: "bubble.left.fill")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private var chatLanesSection: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text("Recorded chat tabs").font(.caption2).fontWeight(.semibold).foregroundStyle(.secondary)
            if !model.chatSnapshotAvailable {
                Text("Chat observations unavailable").font(.caption2).foregroundStyle(.secondary)
            }
            ForEach(model.chatLanes.prefix(5)) { lane in
                HStack(spacing: Space.xs) {
                    Circle().fill(Color.secondary).frame(width: 6, height: 6)
                    Text(lane.agentLabel).font(.caption)
                    Text(laneDetail(lane)).font(.caption2).foregroundStyle(.secondary)
                }
            }
            if model.chatLanes.count > 5 {
                Text("+\(model.chatLanes.count - 5) more").font(.caption2).foregroundStyle(.secondary)
            }
        }
    }

    private func laneLabel(_ a: SidebarHoverCardModel.ChatLane.Activity) -> String {
        switch a {
        case .busy: return "busy"
        case .awaitingApproval: return "awaiting approval"
        case .idle: return "idle"
        case .unknown: return "unknown"
        }
    }
    // "idle (2m ago)" when lastTurnEnd is known and the lane isn't currently
    // busy; all labels explicitly describe last-observed state, not liveness.
    private func laneDetail(_ lane: SidebarHoverCardModel.ChatLane) -> String {
        guard lane.activity == .idle, let end = lane.lastTurnEnd,
              let date = ISO8601DateFormatter().date(from: end) else {
            return "last observed " + laneLabel(lane.activity)
        }
        return "last observed idle (turn ended \(SidebarHoverCardView.compactAgo(Date().timeIntervalSince(date))) ago)"
    }

    // A tiny local relative-time formatter, deliberately not sharing
    // CommandemApp.swift's private `compactAgo` (no reason to widen that
    // symbol's access for one caller) -- same rounding behavior, smaller
    // surface.
    static func compactAgo(_ secs: TimeInterval) -> String {
        let s = max(0, secs)
        if s < 60 { return "\(Int(s))s" }
        if s < 3600 { return "\(Int(s / 60))m" }
        if s < 86400 { return "\(Int(s / 3600))h" }
        return "\(Int(s / 86400))d"
    }
}

// FlowChips: a small wrapping chip row (tags can exceed one line's width).
// Kept intentionally dumb -- no measurement cache, no animation -- because
// it renders at most 9 short strings once per card show, never in a hot
// per-tick path.
struct FlowChips: View {
    let items: [String]
    var body: some View {
        // A manual wrap (no `Layout` protocol dependency): three per row
        // reads comfortably inside the card's fixed 280pt width for typical
        // short tag text, and overflow still just continues to a new row.
        let rows = stride(from: 0, to: items.count, by: 3).map {
            Array(items[$0..<min($0 + 3, items.count)])
        }
        VStack(alignment: .leading, spacing: 3) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                HStack(spacing: 3) {
                    ForEach(row, id: \.self) { tag in
                        Text(tag)
                            .font(.caption2)
                            .padding(.horizontal, 5).padding(.vertical, 1)
                            .background(Color.secondary.opacity(0.15), in: Capsule())
                    }
                }
            }
        }
    }
}

// MARK: - Mounted request identity

struct SidebarCardRequestIdentity: Equatable {
    let project: String
    let hovering: Bool
}

/// One weak, row-local AppKit anchor. No shared hover state or IO. A reply
/// is shown only while the same mounted view/window generation still owns
/// the pointer; cancellation alone does not prove the window stayed mounted.
@MainActor
final class SidebarHoverAnchorBox {
    let ownerID = UUID()
    weak var view: NSView?
    var generation: UInt64 = 0
    struct Receipt { let window: NSWindow; let generation: UInt64 }
    func receipt() -> Receipt? {
        guard let view, let window = view.window, window.isVisible,
              NSMouseInRect(NSEvent.mouseLocation, window.convertToScreen(view.convert(view.bounds, to: nil)), false)
        else { return nil }
        return Receipt(window: window, generation: generation)
    }
    func isCurrent(_ receipt: Receipt) -> Bool {
        guard let current = self.receipt() else { return false }
        return current.window === receipt.window && current.generation == receipt.generation
    }
}

struct SidebarHoverAnchor: NSViewRepresentable {
    let box: SidebarHoverAnchorBox
    final class AnchorView: NSView {
        weak var box: SidebarHoverAnchorBox?
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            box?.generation &+= 1
        }
    }
    func makeNSView(context: Context) -> AnchorView {
        let view = AnchorView(); view.box = box; box.view = view; return view
    }
    func updateNSView(_ view: AnchorView, context: Context) { view.box = box; box.view = view }
    static func dismantleNSView(_ view: AnchorView, coordinator: ()) {
        view.box?.generation &+= 1
        view.box?.view = nil
    }
}

// MARK: - Controller

// SidebarHoverCardController owns the ONE floating panel every sidebar row
// shares. It is deliberately NOT part of the SwiftUI view tree (see the
// design doc's "Why an AppKit panel" section): CommandemWindow.body has a
// documented type-check ceiling that forbids a new top-level modifier, and
// attaching a `.popover` per row inside the sidebar List/NavigationSplitView
// is a known-fragile combination this avoids entirely.
@MainActor
final class SidebarHoverCardController {
    static let shared = SidebarHoverCardController()
    private init() {}

    private var panel: NSPanel?
    private var currentKey: String?
    private var currentOwner: UUID?
    private struct Presentation: Equatable {
        let key: String
        let owner: UUID
        let generation: UInt64
    }
    private var presentationGeneration: UInt64 = 0
    private var fadingPresentation: Presentation?
    private var hideWorkItem: DispatchWorkItem?

    /// Read-only access to the live panel window, for the live-snapshot
    /// harness (LiveSnapshot.capturePanel) -- `mainWindow()`'s own filter
    /// explicitly excludes NSPanel, so the harness needs an explicit way to
    /// find this one. Diagnostic-only; nothing else should depend on it.
    var debugPanel: NSPanel? { panel }
    var debugProjectKey: String? { currentKey }
    var debugOwnerID: UUID? { currentOwner }
    /// Nil during ordinary use. Reports the actual scheduled completion's
    /// identity decision; it never replaces animation or controls its result.
    var debugFadeObserver: ((String, UUID, UInt64, Bool) -> Void)?

    /// Shows (or repositions/swaps-in-place) the card for `key` (the
    /// project name). A no-op if `key` already matches the showing card --
    /// re-hovering the SAME row never flickers.
    func show(key: String, owner: UUID, model: SidebarHoverCardModel, variant: SidebarHoverCardVariant,
              near screenPoint: NSPoint) {
        hideWorkItem?.cancel(); hideWorkItem = nil
        if HoverCardPolicy.suppressed { return }
        if currentKey == key, currentOwner == owner, panel?.isVisible == true {
            return
        }
        presentationGeneration &+= 1
        fadingPresentation = nil
        currentKey = key
        currentOwner = owner
        let panel = self.panel ?? makePanel()
        self.panel = panel
        let hosting = NSHostingView(rootView: AnyView(
            SidebarHoverCardView(model: model, variant: variant)))
        panel.contentView = hosting
        let size = hosting.fittingSize
        // Offset right/down of the dwell point so the card reads as
        // "beside" the pointer, not under it -- see the design doc's
        // "Positioning" section for why exact row-edge geometry is not
        // required for correctness (ignoresMouseEvents already makes click
        // interception impossible regardless of placement).
        let gap: CGFloat = 14
        var origin = NSPoint(x: screenPoint.x + gap, y: screenPoint.y - size.height - gap)
        if let screen = NSScreen.screens.first(where: { NSPointInRect(screenPoint, $0.frame) }) ?? NSScreen.main {
            origin.x = min(origin.x, screen.visibleFrame.maxX - size.width - 4)
            origin.y = max(origin.y, screen.visibleFrame.minY + 4)
        }
        panel.setFrame(NSRect(origin: origin, size: size), display: true)
        if !panel.isVisible {
            panel.alphaValue = 0
            panel.requestFocus(.orderFrontRegardless, because: "show-sidebar-hover-card")
        }
        NSAnimationContext.runAnimationGroup { ctx in
            ctx.duration = Motion.reduced ? 0 : 0.12
            panel.animator().alphaValue = 1
        }
    }

    /// Schedules a hide after SidebarCardHoverIntent.exitGrace. Cancelled by
    /// a subsequent show() for the SAME or a DIFFERENT key, so a quick
    /// re-entry (crossing a 1px row gap) never flickers.
    func scheduleHide(for key: String, owner: UUID) {
        guard currentKey == key, currentOwner == owner else { return }
        let work = DispatchWorkItem { [weak self] in self?.hideNow(for: key, owner: owner) }
        hideWorkItem = work
        DispatchQueue.main.asyncAfter(deadline: .now() + SidebarCardHoverIntent.exitGrace, execute: work)
    }

    /// Immediate, unconditional dismissal (mouse down, menu tracking begins).
    func hideAllNow() {
        hideWorkItem?.cancel(); hideWorkItem = nil
        presentationGeneration &+= 1
        fadingPresentation = nil
        currentKey = nil
        currentOwner = nil
        panel?.alphaValue = 0
        panel?.orderOut(nil)
    }

    func hideNow(for key: String, owner: UUID) {
        guard currentKey == key, currentOwner == owner, let panel else { return }
        hideWorkItem?.cancel(); hideWorkItem = nil
        presentationGeneration &+= 1
        let fade = Presentation(key: key, owner: owner, generation: presentationGeneration)
        fadingPresentation = fade
        currentKey = nil
        currentOwner = nil
        NSAnimationContext.runAnimationGroup({ ctx in
            ctx.duration = Motion.reduced ? 0 : 0.1
            panel.animator().alphaValue = 0
        }, completionHandler: { [weak self] in
            Task { @MainActor in
                guard let self else { return }
                let applies = self.fadingPresentation == fade
                    && self.currentKey == nil && self.currentOwner == nil
                self.debugFadeObserver?(fade.key, fade.owner, fade.generation, applies)
                guard applies else { return }
                self.fadingPresentation = nil
                panel.orderOut(nil)
            }
        })
    }

    private func makePanel() -> NSPanel {
        let p = NSPanel(contentRect: .zero, styleMask: [.nonactivatingPanel, .borderless],
                        backing: .buffered, defer: true)
        p.isOpaque = false
        p.backgroundColor = .clear
        p.hasShadow = false // SidebarHoverCardView draws its own shadow
        p.level = HoverCardPolicy.level
        p.hidesOnDeactivate = false
        p.isReleasedWhenClosed = false
        p.collectionBehavior = [.transient, .ignoresCycle, .fullScreenAuxiliary]
        // THE click-safety property (design doc "Mechanism"): a click-
        // through panel cannot intercept a click on the row/controls
        // beneath it, regardless of where it ends up on screen. The card
        // carries no interactive content, so this costs nothing.
        p.ignoresMouseEvents = true
        return p
    }
}
