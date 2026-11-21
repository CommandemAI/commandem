import SwiftUI

// CommandemInbox reads `commandem inbox --json` -- the unified, urgency-
// ranked list of everything fleet-wide that needs review (tool approvals,
// agent plans awaiting approve, killed/failed/worktree-done runs, PRs
// awaiting review). Pure transport; the Go side owns the aggregation and
// the rules.Urgency ordering, so the app renders one keyboard-driven list
// rather than re-deriving the cross-view from separate surfaces.
enum CommandemInbox {
    struct Item: Decodable, Identifiable, Equatable {
        let kind: String     // approval | plan | killed | review | run
        let urgency: Int
        let project: String
        let title: String
        let detail: String?
        let ref: String
        let action: String
        let url: String?     // review items: the PR URL
        let age: String?
        let node: String?    // remote Outpost origin, if any
        // notify / episode (additive, the 2026-10-13 notification-center
        // redesign, docs/design-notification-center.md): the Go-side
        // classification (internal/notifications) of whether this item
        // defaults to a real NOTIFICATION (true) or stays ACTIVITY ONLY
        // (false) -- e.g. a killed run is always false (ClassifyKilledRun),
        // a failed cross-project fan-out subtask is false (ClassifyFailedRun).
        // episode is the matching dedup key: two items with the SAME episode
        // are the same observation even if their presentation (title/detail)
        // changes between polls. Defaulted true/"" so an OLDER
        // `commandem inbox --json` (pre-redesign, no such keys) decodes
        // EXACTLY as it always did -- only a binary that explicitly sends
        // notify=false newly excludes an item from the notification surface.
        var notify: Bool = true
        var episode: String = ""
        var recovery: PrivacyRecoveryEpisode? = nil

        // Stable identity for ForEach + focus tracking across refreshes.
        var id: String { recovery.map { "privacy_recovery:" + $0.descriptor.id } ?? (kind + ":" + project + ":" + ref) }

        enum CodingKeys: String, CodingKey {
            case kind, urgency, project, title, detail, ref, action, url, age, node,
                 notify, episode, recovery = "privacy_recovery"
        }

        init(kind: String, urgency: Int, project: String, title: String, detail: String?,
             ref: String, action: String, url: String?, age: String?, node: String?,
             notify: Bool = true, episode: String = "", recovery: PrivacyRecoveryEpisode? = nil) {
            self.kind = kind
            self.urgency = urgency
            self.project = project
            self.title = title
            self.detail = detail
            self.ref = ref
            self.action = action
            self.url = url
            self.age = age
            self.node = node
            self.notify = notify
            self.episode = episode
            self.recovery = recovery
        }

        init(from decoder: Decoder) throws {
            let v = try decoder.container(keyedBy: CodingKeys.self)
            kind = try v.decode(String.self, forKey: .kind)
            urgency = try v.decode(Int.self, forKey: .urgency)
            project = try v.decode(String.self, forKey: .project)
            title = try v.decode(String.self, forKey: .title)
            detail = try v.decodeIfPresent(String.self, forKey: .detail)
            ref = try v.decode(String.self, forKey: .ref)
            action = try v.decode(String.self, forKey: .action)
            url = try v.decodeIfPresent(String.self, forKey: .url)
            age = try v.decodeIfPresent(String.self, forKey: .age)
            node = try v.decodeIfPresent(String.self, forKey: .node)
            notify = try v.decodeIfPresent(Bool.self, forKey: .notify) ?? true
            episode = try v.decodeIfPresent(String.self, forKey: .episode) ?? ""
            recovery = try v.decodeIfPresent(PrivacyRecoveryEpisode.self, forKey: .recovery)
        }
    }

    struct Report: Decodable {
        let items: [Item]
        let total: Int
        let complete: Bool?
        let sourceHealth: [String: String]?
        enum CodingKeys: String, CodingKey { case items, total, complete, sourceHealth = "source_health" }
        var isComplete: Bool {
            total >= 0 && total == items.count && complete != false
                && !(sourceHealth?.values.contains(where: { $0 != "available" }) ?? false)
        }
        init(items: [Item], total: Int, complete: Bool? = nil, sourceHealth: [String: String]? = nil) {
            self.items = items; self.total = total; self.complete = complete; self.sourceHealth = sourceHealth
        }
    }

    enum FetchResult {
        case report(Report)
        case unavailable
        var isComplete: Bool { if case .report(let report) = self { return report.isComplete }; return false }
    }

    static func read(_ result: CommandemExec.Result) -> FetchResult {
        guard result.ok, let data = result.output.data(using: .utf8),
              let report = try? JSONDecoder().decode(Report.self, from: data), report.isComplete else { return .unavailable }
        return .report(report)
    }

    /// `inbox --json` fans out `gh` across every registered repo to find PRs
    /// awaiting review (measured 7.5 s on a 40-repo registry vs 0.04 s with
    /// `--no-prs`). A background badge poll must never pay that on a tick.
    static func arguments(includePRs: Bool) -> [String] {
        includePRs ? ["inbox", "--json"] : ["inbox", "--json", "--no-prs"]
    }

    static func fetch(commandemPath: String?, includePRs: Bool = true) async -> FetchResult {
        let r = await CommandemExec.capture(commandemPath: commandemPath, arguments(includePRs: includePRs))
        return read(r)
    }
}

// InboxView is the app half of the "cross-view completed": ONE keyboard-
// driven queue over everything that needs you. j/k (or arrows) navigate,
// Return runs the focused item's primary action, Delete denies a focused
// approval. It consumes `inbox --json` and dispatches per item kind.
struct InboxView: View {
    let model: CommandemModel
    // Navigation seam so a review/run item can jump to its project in the
    // main window (set by CommandemWindow); nil falls back to `open`.
    var onOpenProject: ((String) -> Void)? = nil
    // Fixture seam for the snapshot harness (renders without a live fetch).
    var preview: [CommandemInbox.Item]? = nil
    // embedded: true when hosted as NeedsYouView's Inbox tab (owner decision
    // 2026-10-28, Option C -- see this workbench's
    // docs/design-needs-you-view.md). Embedded mode drops this view's own
    // title header + "Done" button + fixed frame (NeedsYouView supplies
    // one shared header/close and sizes the pane) but keeps the refresh
    // control and the entire keyboard-driven, Equatable-row list
    // unchanged -- the render doctrine's "the inbox... remains row-based,
    // deliberately not converted" applies exactly as before.
    var embedded: Bool = false
    // Injected mounted controls can render the live projection without polling.
    var refreshOnMount: Bool = true
    /// Read-only raw items outside this window’s visible project scope.
    var inboxOnlyItems: [NeedsYouInboxOnlyItem] = []
    @Environment(\.dismiss) private var dismiss

    @State private var previewItems: [CommandemInbox.Item] = []
    @State private var locallyRemoved: Set<String> = []
    private var items: [CommandemInbox.Item] {
        (preview == nil ? model.effectiveReviewProjection.items : previewItems).filter { !locallyRemoved.contains($0.id) }
    }
    private var recoveryStatus: String? { preview == nil ? model.effectiveReviewProjection.statusText : nil }
    private var countLabel: String {
        preview == nil ? model.effectiveReviewProjection.countLabel : "\(items.count)"
    }
    @State private var loading = true
    @State private var highlight = 0

    static func recoveryFocusIndex(episodeID: String?, in items: [CommandemInbox.Item]) -> Int? {
        guard let episodeID else { return nil }
        return items.firstIndex { $0.recovery?.descriptor.id == episodeID }
    }

    private var recoveryFocus: Int? {
        Self.recoveryFocusIndex(episodeID: model.pendingInboxFocusID, in: items)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if embedded {
                embeddedActionBar
                Divider()
            } else {
                header
                Divider()
            }
            if let recoveryStatus {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text(recoveryStatus).font(.caption).foregroundStyle(StatusPalette.warn)
                    if model.privacyRecoveryInbox.mutationUnresolved {
                        Button("Check review status") {
                            Task { _ = await model.checkPrivacyRecoveryReviewStatus() }
                        }
                        .disabled(model.privacyRecoveryInbox.checkingReviewStatus)
                    }
                }
                .padding(.horizontal).padding(.vertical, Space.sm)
            }
            if !inboxOnlyItems.isEmpty {
                NeedsYouInboxOnlyDisclosure(items: inboxOnlyItems)
                Divider()
            }
            content
        }
        .frame(width: embedded ? nil : 580, height: embedded ? nil : 480)
        .frame(maxWidth: embedded ? .infinity : nil, maxHeight: embedded ? .infinity : nil)
        .task { if refreshOnMount { await refresh() } }
    }

    private var embeddedActionBar: some View {
        HStack(spacing: 8) {
            if !items.isEmpty {
                Text(countLabel)
                    .font(.caption.weight(.semibold))
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(Capsule().fill(Color.secondary.opacity(0.2)))
            }
            Spacer()
            Button {
                Task { await refresh() }
            } label: {
                Image(systemName: "arrow.clockwise")
            }
            .keyboardShortcut("r", modifiers: .command)
            .help("Refresh")
        }
        .padding(.horizontal).padding(.vertical, Space.sm)
    }

    private var header: some View {
        HStack(spacing: 8) {
            Label("Review inbox", systemImage: "tray.full")
                .font(.headline)
            if !items.isEmpty {
                Text(countLabel)
                    .font(.caption.weight(.semibold))
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(Capsule().fill(Color.secondary.opacity(0.2)))
            }
            Spacer()
            Button {
                Task { await refresh() }
            } label: {
                Image(systemName: "arrow.clockwise")
            }
            .keyboardShortcut("r", modifiers: .command)
            .help("Refresh")
            Button("Done") { dismiss() }
                .keyboardShortcut(.cancelAction)
        }
        .padding()
    }

    @ViewBuilder private var content: some View {
        if loading && items.isEmpty {
            ProgressView("Gathering what needs you...")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if items.isEmpty {
            clearState
        } else {
            list
        }
    }

    /// The read-only presentation consumed by the actual empty-state renderer.
    struct EmptyStatePresentation: Equatable {
        let symbol: String
        let title: String
        let detail: String
        let usesPositiveColor: Bool
    }

    var emptyStatePresentation: EmptyStatePresentation {
        if !inboxOnlyItems.isEmpty {
            return EmptyStatePresentation(symbol: "tray",
                                          title: "Items outside your project list are shown above",
                                          detail: "They remain in their original workflows.",
                                          usesPositiveColor: false)
        }
        return EmptyStatePresentation(symbol: "checkmark.circle",
                               title: recoveryStatus == nil ? "Review inbox is clear" : "Review inbox is unavailable",
                               detail: "Approvals, agent plans, finished runs, and PRs land here.",
                               usesPositiveColor: true)
    }

    private var clearState: some View {
        let presentation = emptyStatePresentation
        return VStack(spacing: Space.sm) {
            Image(systemName: presentation.symbol)
                .font(.largeTitle)
                .foregroundStyle(presentation.usesPositiveColor ? StatusPalette.good : Color.secondary)
            Text(presentation.title)
                .foregroundStyle(.secondary)
            Text(presentation.detail)
                .font(.caption)
                .foregroundStyle(.tertiary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding(40)
    }

    private var list: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: Space.sm) {
                    ForEach(Array(items.enumerated()), id: \.element.id) { idx, it in
                        VStack(spacing: 6) {
                            InboxRow(item: it, focused: idx == highlight)
                                .contentShape(Rectangle())
                                .onTapGesture { highlight = idx }
                                .contextMenu { rowMenu(it, at: idx) }
                            // Inline actions stay on the focused row for keyboard
                            // parity; each row's secondary menu builds only the same
                            // finite descriptors, with no query or focus mutation.
                            if idx == highlight {
                                actionBar(it)
                            }
                        }
                        .id(idx)
                    }
                }
                .padding()
            }
            .background(inboxKeys(proxy))
            .onChange(of: recoveryFocus, initial: true) { _, target in
                guard let target else { return }
                model.pendingInboxFocusID = nil
                if highlight == target {
                    proxy.scrollTo(target, anchor: .center)
                } else {
                    highlight = target
                }
            }
            .onChange(of: highlight) { _, h in
                withAnimation(Motion.animation(.easeOut(duration: 0.12))) {
                    proxy.scrollTo(h, anchor: .center)
                }
            }
        }
    }

    // One canonical dispatch source; each entry point supplies only its UI
    // currentness check. Focused controls retain their original focus policy.
    private func focusedActions(_ it: CommandemInbox.Item) -> [InboxFocusedAction] {
        itemActions(it, isCurrent: { focusedItem == it })
    }

    private func itemActions(_ it: CommandemInbox.Item,
                             isCurrent: @escaping () -> Bool) -> [InboxFocusedAction] {
        InboxFocusedActions.actions(kind: it.kind, recovery: it.recovery != nil, isCurrent: isCurrent) { id in
            switch id {
            case .deny: deny(it)
            case .allow: allow(it)
            case .approveRun: approvePlan(it)
            case .openProject: openProject(it.project)
            case .openPR: openReview(it)
            case .reviewChanges: openChangeSurface(it)
            case .reviewed: Task { _ = await model.reviewPrivacyRecovery(it.ref) }
            }
        }
    }

    private func focusedMenuItems(_ it: CommandemInbox.Item) -> [DeferredMenu.Item] {
        ContextMenuPresentation.deferredItems(focusedActions(it).map { .action($0.action) })
    }

    private func rowMenu(_ it: CommandemInbox.Item, at capturedIndex: Int) -> some View {
        // The index is an O(1) currentness receipt, NEVER the dispatch target.
        // Reorder/removal/changed Item refuses a retained menu; its callbacks
        // continue to carry only the original immutable Item through itemActions.
        ForEach(itemActions(it, isCurrent: {
            items.indices.contains(capturedIndex) && items[capturedIndex] == it
        }), id: \.action.id) { descriptor in
            Button(descriptor.action.title,
                   role: descriptor.destructive ? .destructive : nil,
                   action: descriptor.action.perform)
                .disabled(!descriptor.action.isEnabled)
                // Factory's focused-control wording is not a row-menu reason.
                .help(descriptor.action.disabledReason == nil ? "" :
                      "This inbox item is no longer current.")
        }
    }

    private func actionBar(_ it: CommandemInbox.Item) -> some View {
        HStack {
            Spacer()
            ForEach(focusedActions(it), id: \.action.id) { descriptor in
                if descriptor.destructive {
                    Button(descriptor.action.title, role: .destructive, action: descriptor.action.perform)
                        .tint(StatusPalette.bad)
                        .disabled(!descriptor.action.isEnabled)
                        .help(descriptor.action.disabledReason ?? "")
                } else if descriptor.prominent {
                    Button(descriptor.action.title, action: descriptor.action.perform)
                        .buttonStyle(.borderedProminent)
                        .disabled(!descriptor.action.isEnabled)
                        .help(descriptor.action.disabledReason ?? "")
                } else {
                    Button(descriptor.action.title, action: descriptor.action.perform)
                        .disabled(!descriptor.action.isEnabled)
                        .help(descriptor.action.disabledReason ?? "")
                }
            }
            if it.kind == "plan", let result = model.agentPlanApprovalResult(runID: it.ref, project: it.project) {
                Text(result.accepted ? "Approval accepted" : "Approval refused: " + String(CommandemModel.approveFailureReason(result.output).prefix(500)))
                    .font(.caption).foregroundStyle(result.accepted ? StatusPalette.good : StatusPalette.bad)
                    .lineLimit(3).textSelection(.enabled)
            }
            DeferredMenu(symbolName: "ellipsis", accessibilityLabel: "Focused inbox item actions",
                         contextItems: { focusedMenuItems(it) }, items: { focusedMenuItems(it) })
                .frame(width: 22, height: 22)
        }
        .controlSize(.small)
        .padding(.horizontal, 4)
    }

    // Hidden shortcut buttons: keyboard-first navigation + actions. The
    // sheet has no text field, so plain j/k/Return/Delete are unambiguous
    // (vim-style), and the NSView handler catches the arrow keys too.
    private func inboxKeys(_ proxy: ScrollViewProxy) -> some View {
        ZStack {
            InboxKeyHandler(
                onUp: { move(-1) },
                onDown: { move(1) },
                onPrimary: { if let it = focusedItem { primary(it) } },
                onDeny: { if let it = focusedItem { denyFocused(it) } }
            )
            // SwiftUI shortcut parity (⌘↩ run / ⌘⌫ deny), for muscle memory
            // matching the shipped keyboard-approvals convention.
            Button("") { if let it = focusedItem { primary(it) } }
                .keyboardShortcut(.return, modifiers: .command).opacity(0)
            Button("") { if let it = focusedItem { denyFocused(it) } }
                .keyboardShortcut(.delete, modifiers: .command).opacity(0)
        }
        .frame(width: 0, height: 0)
    }

    private var focusedItem: CommandemInbox.Item? {
        items.indices.contains(highlight) ? items[highlight] : nil
    }

    private func primary(_ it: CommandemInbox.Item) {
        focusedActions(it).first(where: \.prominent)?.action.perform()
    }

    private func denyFocused(_ it: CommandemInbox.Item) {
        focusedActions(it).first(where: { $0.action.id == .deny })?.action.perform()
    }

    private func move(_ delta: Int) {
        guard !items.isEmpty else { return }
        highlight = max(0, min(items.count - 1, highlight + delta))
    }

    private func allow(_ it: CommandemInbox.Item) {
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: it.ref, allow: true,
                                      source: "inbox")
        model.flash("Allowed \(it.title) in \(it.project)")
        removeAndReindex(it)
    }

    private func deny(_ it: CommandemInbox.Item) {
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: it.ref, allow: false,
                                      source: "inbox")
        model.flash("Denied \(it.title) in \(it.project)")
        removeAndReindex(it)
    }

    #if DEBUG
    func approvePlanForTesting(_ it: CommandemInbox.Item) -> Task<Void, Never> { approvePlan(it) }
    #endif

    @discardableResult
    private func approvePlan(_ it: CommandemInbox.Item) -> Task<Void, Never> {
        Task { _ = await model.approveAgentRun(runID: it.ref, project: it.project) }
        // Retain this card until the authoritative source changes its phase.
        // Model feedback preserves a named refusal instead of hiding the row.
    }

    private func openReview(_ it: CommandemInbox.Item) {
        if let s = it.url, let u = URL(string: s) {
            LinkOpen.open(u)
        } else {
            openProject(it.project)
        }
    }

    // openChangeSurface deep-links a review-shaped item to the CHANGE CARD --
    // the WHAT/WHY/RISK summary that leads with intent, not hunks. This is the
    // edge the CodeRabbit "agentic change management" reading (roadmap phase
    // 167) left open: triage (the inbox) and the intent-framed change surface
    // both existed but were not connected, so triage did not LAND you on the
    // review view. Setting the project's detail tab to .diff shows the card
    // (DiffPaneView is card-first; the raw hunks are one drill-down beneath it),
    // the same viewState().tab seam the sidebar's diff action and ChangeReview
    // Card's own "review in chat" already use.
    private func openChangeSurface(_ it: CommandemInbox.Item) {
        ChatRegistry.shared.viewState(for: it.project).tab = .diff
        openProject(it.project)
    }

    private func openProject(_ project: String) {
        if let onOpenProject {
            onOpenProject(project)
            dismiss()
        } else {
            CommandemDispatch.open(commandemPath: model.commandemPath, project: project)
        }
    }

    // Optimistic removal so an acted item vanishes immediately; the next
    // refresh reconciles the authoritative list from the CLI.
    private func removeAndReindex(_ it: CommandemInbox.Item) {
        if preview == nil { model.privacyRecoveryInbox.removeOrdinaryItem(id: it.id) }
        locallyRemoved.insert(it.id)
        if highlight >= items.count { highlight = max(0, items.count - 1) }
    }

    private func refresh() async {
        if let preview {
            previewItems = preview
            loading = false
            return
        }
        loading = true
        await model.refreshEffectiveInbox(includePRs: true)
        locallyRemoved = []
        if highlight >= items.count { highlight = max(0, items.count - 1) }
        loading = false
    }
}

// InboxRow is an Equatable child struct (== over value data) so a live
// refresh doesn't re-render every row -- the render doctrine for any pane
// holding polled state.
private struct InboxRow: View, Equatable {
    let item: CommandemInbox.Item
    let focused: Bool

    static func == (a: InboxRow, b: InboxRow) -> Bool {
        a.item == b.item && a.focused == b.focused
    }

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: glyph)
                .foregroundStyle(tint)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(kindLabel)
                        .font(.system(.caption2, design: .rounded).weight(.semibold))
                        .foregroundStyle(tint)
                    Text(item.node.map { "\($0):\(item.project)" } ?? item.project)
                        .font(.system(.caption, design: .rounded))
                        .foregroundStyle(.secondary)
                    if let age = item.age, !age.isEmpty {
                        Text(age).font(.caption2).foregroundStyle(.tertiary)
                    }
                    Spacer()
                }
                Text(item.title)
                    .font(.body.weight(.medium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                if let d = item.detail, !d.isEmpty {
                    Text(d)
                        .font(.system(.caption, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(item.recovery == nil ? 1 : nil)
                        .truncationMode(.middle)
                }
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: Radius.md)
                .fill(focused
                      ? tint.opacity(0.14)
                      : (Surface.elevated.color ?? Color.secondary.opacity(0.05)))
        )
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .stroke(focused ? tint.opacity(0.5) : Color.clear, lineWidth: 1.5)
        )
    }

    private var kindLabel: String {
        if item.recovery != nil { return "PRIVACY" }
        switch item.kind {
        case "approval": return "APPROVAL"
        case "plan": return "PLAN"
        case "killed": return "KILLED"
        case "review": return "REVIEW"
        default: return "RUN"
        }
    }

    private var glyph: String {
        if item.recovery != nil { return "hand.raised.slash.fill" }
        switch item.kind {
        case "approval": return "hand.raised.fill"
        case "plan": return "checklist"
        case "killed": return "xmark.octagon.fill"
        case "review": return "arrow.triangle.pull"
        default: return "bolt.horizontal.circle"
        }
    }

    // Tint follows the urgency tier -- red at the top (approvals), amber
    // in the middle, blue for review/finished, matching the status palette
    // semantics used elsewhere.
    private var tint: Color {
        if item.recovery != nil { return StatusPalette.warn }
        switch item.kind {
        case "approval": return StatusPalette.bad
        case "plan", "killed": return StatusPalette.warn
        case "review": return StatusPalette.info
        default: return .secondary
        }
    }
}

// InboxKeyHandler routes ↑/↓/j/k/Return/Delete for the keyboard-first list
// (macOS 13 has no .onKeyPress). Mirrors CommandPaletteDialog's handler.
private struct InboxKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void
    let onPrimary: () -> Void
    let onDeny: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let v = KeyView()
        v.wire(onUp, onDown, onPrimary, onDeny)
        return v
    }
    func updateNSView(_ v: KeyView, context: Context) {
        v.wire(onUp, onDown, onPrimary, onDeny)
    }

    final class KeyView: NSView {
        private var onUp: (() -> Void)?
        private var onDown: (() -> Void)?
        private var onPrimary: (() -> Void)?
        private var onDeny: (() -> Void)?

        func wire(_ up: @escaping () -> Void, _ down: @escaping () -> Void,
                  _ primary: @escaping () -> Void, _ deny: @escaping () -> Void) {
            onUp = up; onDown = down; onPrimary = primary; onDeny = deny
        }

        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()          // up arrow
            case 40: onUp?()           // k
            case 125: onDown?()        // down arrow
            case 38: onDown?()         // j
            case 36, 76: onPrimary?()  // return / keypad enter
            case 51, 117: onDeny?()    // delete / forward-delete
            default: super.keyDown(with: event)
            }
        }
    }
}
