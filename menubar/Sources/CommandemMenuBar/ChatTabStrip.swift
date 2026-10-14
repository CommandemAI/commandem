import SwiftUI
import UniformTypeIdentifiers

/// Mission 667: identifies a chat/file tab being dragged, so a drop (in
/// another pane's strip, or back in this one for a reorder) knows exactly
/// which tab moved. Deliberately carries ONLY placement identity -- no
/// transcript, draft, or credential ever rides in a drag payload (the
/// design doc). A custom UTType (not .text/.plainText) so an accidental
/// drag from outside the app, or a stray text drop, can never be
/// misinterpreted as a tab move.
///
/// Transferable (Mission 714, 2026-10-08): the strip shipped on the legacy
/// `.onDrag { NSItemProvider }` / `.onDrop(of:)` bridge, and a real mouse
/// drag never moved a tab in the field (owner: same project in both panes,
/// a non-first tab -- "nothing happens"). The design doc had disclosed that
/// a real OS-level drag was never verified; its live check called the store
/// directly. The one drag in this app that DOES work in the field (the
/// roadmap kanban, RoadmapBoardView) uses `.draggable` /
/// `.dropDestination` -- the modern path whose whole purpose is carrying a
/// custom Codable type through the drag pasteboard correctly. Same payload,
/// same identity rules, same drop validation (CommandemWindow.handleTabMove)
/// -- only the transport changed to the API with a working precedent here.
struct ChatTabDragPayload: Codable, Equatable, Transferable {
    let pane: String
    let id: Int

    static var transferRepresentation: some TransferRepresentation {
        CodableRepresentation(contentType: .commandemChatTab)
    }
}

extension UTType {
    /// Declared in Info.plist (UTExportedTypeDeclarations, conforms to
    /// public.data) as well as here, so the pasteboard treats it as a real
    /// exported data type rather than an app-private dynamic one.
    static let commandemChatTab = UTType(exportedAs: "com.scarcrux.commandem.chat-tab",
                                         conformingTo: .data)
}

/// Mission 662's tab strip: one capsule per chat tab, an inline close on every
/// tab but the pane's own (tab 1), and a trailing "+". A direct retarget of
/// TerminalTabView.sessionBar, so the Chat and Shell tabs share one visual
/// grammar for "several sessions in this pane". Short and shallow by
/// construction (a handful of tabs), so it stays a plain HStack per the
/// short-list exception to the document-rendering rule.
/// Re-evaluates `content` whenever `state` publishes. Lets a parent that
/// observes a DIFFERENT ProjectViewState still redraw one leaf when a
/// per-tab state changes, without subscribing the whole parent body.
struct ObservingViewState<Content: View>: View {
    @ObservedObject var state: ProjectViewState
    @ViewBuilder let content: () -> Content
    var body: some View { content() }
}

struct ChatTabStrip: View {
    struct Item: Equatable, Identifiable {
        let id: Int
        let title: String
        let agent: String
        let busy: Bool
        /// The project-relative path for a file tab; nil for a chat tab.
        var filePath: String? = nil

        /// Captions and detail have different budgets. Keep the full title for
        /// hover/accessibility, but never let one prompt or filename own the strip.
        var displayTitle: String {
            let caption = title.split(whereSeparator: \.isWhitespace).joined(separator: " ")
            guard caption.count > 20 else { return caption }
            if filePath != nil {
                return String(caption.prefix(12)) + "…" + String(caption.suffix(7))
            }
            return String(caption.prefix(19)) + "…"
        }

        var helpText: String {
            guard let filePath else {
                // The title IS the agent label for a chat tab now, so don't repeat it
                // ("Claude · Claude") -- only append it when the two actually differ.
                let agentLabel = ChatAgentPrefs.label(agent)
                let base = title == agentLabel ? title : title + " · " + agentLabel
                return base + (busy ? " · working" : "")
            }
            return filePath
        }

        var accessibilityText: String {
            filePath.map { title + " · " + $0 } ?? helpText
        }
    }

    let items: [Item]
    let selected: Int
    let onSelect: (Int) -> Void
    let onClose: (Int) -> Void
    let onAdd: () -> Void
    /// This strip's own pane key, so its pills can serve as drag sources
    /// (Mission 667) -- "" disables dragging out (every other existing call
    /// site: off-screen snapshots, tests).
    var paneKey: String = ""
    /// A tab was dropped here: the dragged tab's origin pane/id, and which
    /// local id in THIS strip it landed before (nil = append at the end).
    /// nil disables accepting drops. The caller (CommandemWindow) owns all
    /// validation -- project match, dirty-file/busy refusal, same-pane vs
    /// cross-pane -- so a drop and the move-left/right menu actions below
    /// share exactly one path into ChatTabStore.
    var onMove: ((_ sourcePane: String, _ sourceID: Int, _ beforeID: Int?) -> Void)? = nil
    /// "Move to Other Pane" (the row action/VoiceOver action, Mission 667):
    /// a SEPARATE callback from `onMove`, deliberately. `onMove` is only
    /// ever bound to THIS strip's own pane-as-destination (a drop target
    /// pulling a tab IN), so routing this button through it made every
    /// call a same-pane no-op reorder -- the strip has no reference to the
    /// sibling pane's own handler to push INTO instead. The caller supplies
    /// a direct push (source = this pane, known) with its own destination
    /// resolution. nil hides the action (no companion to move to / the
    /// caller doesn't support it, e.g. a snapshot or test call site).
    var onMoveToOtherPane: ((_ sourceID: Int) -> Void)? = nil

    /// Which drop target (a pill's id, or `Self.appendTarget` for the
    /// trailing/strip-wide append catcher) a drag is CURRENTLY hovering,
    /// nil when none. One shared flag for the whole strip -- the same
    /// container-level `isTargeted` pattern RoadmapLanes already uses for
    /// its lane highlight -- not a per-pill state object (render-perf
    /// doctrine: a strip is "a handful of tabs," the short-list exception,
    /// and only the one pill under the cursor ever actually re-renders its
    /// overlay since every other pill's `dropTargetID == item.id` check
    /// stays false). Drives the insertion-caret overlay below: before this,
    /// a drag over the strip gave NO visual feedback at all -- the
    /// mechanism fired (Mission 714 confirmed a real OS drag completes) but
    /// looked inert, which is exactly what "dragging to reorder doesn't
    /// work" looks like even when the data layer is correct.
    @State private var dropTargetID: Int? = nil
    /// Sentinel for "drop here appends at the end" -- no real tab id is
    /// ever negative (`ChatTabState.normalized` filters `id >= 0`).
    private static let appendTarget = -1

    /// Observe list/selection together, and consume the delivered value rather
    /// than a selection captured by the previous render's onChange closure.
    struct ScrollTarget: Equatable {
        let ids: [Int]
        let selected: Int
    }

    /// A decoded Transferable drop (Mission 714): items arrive already
    /// decoded on the main actor -- no NSItemProvider load, no async hop.
    private func accept(_ items: [ChatTabDragPayload], before beforeID: Int?) -> Bool {
        guard let onMove, let payload = items.first else { return false }
        onMove(payload.pane, payload.id, beforeID)
        return true
    }

    /// Where a drop landing ON `item` should actually insert: itself, EXCEPT
    /// tab 0, which the design doc keeps permanently first -- "Dropping
    /// before the permanent first tab inserts after it" -- so that drop
    /// redirects to whatever currently sits second (append if tab 0 is the
    /// only tab).
    private func dropInsertionPoint(for item: Item) -> Int? {
        guard item.id == 0 else { return item.id }
        return items.count > 1 ? items[1].id : nil
    }

    /// Move-left/move-right (design doc: "through the same validation as
    /// drops") resolve to the neighbor currently before/after this tab, and
    /// route through the SAME onMove callback a drop uses -- one path, not
    /// two. nil at either end of the strip (nothing to move past), and for
    /// tab 0 (permanently first, never draggable). ALSO nil when the move
    /// would resolve to "insert before itself" -- the tab immediately after
    /// the pinned tab 0 moving left has nothing to move past (tab 0 can't
    /// reorder), and `dropInsertionPoint`'s tab-0 redirect used to resolve
    /// that straight back to `id`. Before `reordering`'s matching guard, that
    /// one case silently flung the tab to the END of the strip; hiding the
    /// action here too means "Move Left" never shows as available for a
    /// move it can't actually make, matching every other boundary.
    private func moveAction(_ id: Int, offset: Int) -> (() -> Void)? {
        guard let onMove, id != 0, let idx = items.firstIndex(where: { $0.id == id }) else { return nil }
        let targetIdx = idx + offset
        guard items.indices.contains(targetIdx) else { return nil }
        let beforeID: Int?
        if offset < 0 {
            beforeID = dropInsertionPoint(for: items[targetIdx])
        } else {
            let afterNext = targetIdx + 1
            beforeID = items.indices.contains(afterNext) ? items[afterNext].id : nil
        }
        guard beforeID != id else { return nil }
        return { onMove(paneKey, id, beforeID) }
    }

#if DEBUG
    /// Test-only admission of the real `moveAction` availability decision,
    /// without mounting a window/AX tree -- mirrors
    /// ProjectDetailView.chatTabSelectionFixtureActions. Exercises the
    /// ACTUAL production method on a real `ChatTabStrip` value; the test
    /// never reimplements the boundary logic.
    func moveAvailableForTesting(_ id: Int, offset: Int) -> Bool {
        moveAction(id, offset: offset) != nil
    }
#endif

    /// Tab 0 is permanently first and never REORDERED (moveAction keeps
    /// refusing it -- there is nothing to reorder it against while it must
    /// stay first). It CAN be dragged to the companion pane and "Move to
    /// Other Pane"d in EVERY shape as of Mission 714 (owner, 2026-10-08: the
    /// sole-tab-only gate from Mission 710 "is wrong for the first tab on
    /// the secondary pane -- I would just change that behavior").
    /// ChatTabStore.moveRoot handles siblings by promoting the next tab into
    /// the first display slot (never into the root namespace; Task 4 of the
    /// design doc), so nothing in the store needed to change. CLOSE stays
    /// sole-tab-only: ChatTabState.closing refuses id 0 with siblings
    /// present (a pane must always keep a conversation), and for the sole
    /// tab it follows the fallback preference (Roadmap by default), not a
    /// store close.
    private func closable(_ item: Item) -> Bool {
        item.id != 0 || items.count == 1
    }

    /// One pill, with drag-out (a pane key is set) and drop-onto (onMove is
    /// set) wired in. Transferable transport (`.draggable` /
    /// `.dropDestination`), the API the roadmap board's working drag uses --
    /// see ChatTabDragPayload. A plain conditional, not a separate
    /// ViewModifier type -- SwiftUI's ViewBuilder already swaps branches
    /// cleanly, and the two paths differ only in which modifiers apply.
    ///
    /// MODIFIER ORDER IS LOAD-BEARING (owner bug report 2026-10-12, after
    /// Mission 760 shipped "done"): `.draggable` MUST be the outermost/last
    /// modifier, applied ON TOP of `.dropDestination`, never the other way
    /// around. Mission 760's data-layer fix (the `reordering`/`dropInsertionPoint`
    /// self-reference guard) was real and correct, but it shipped with
    /// `.draggable(...).dropDestination(...)` -- draggable FIRST, dropDestination
    /// SECOND -- and in that order a real pointer drag in the assembled,
    /// running app never starts at all: not a misplaced drop, not a fallback
    /// tap, NOTHING. `onSelect` never fires either, so the gesture is
    /// swallowed entirely, which is exactly "dragging to reorder doesn't
    /// work" as a generic, whole-feature complaint rather than a specific
    /// placement bug. Flipping the order -- `.dropDestination` first,
    /// `.draggable` last, as below -- makes the SAME pointer drag land at
    /// the exact dropped position. Verified LIVE against the real, running,
    /// code-signed app (not a mounted/off-screen harness): a synthetic
    /// `CGEventPost(tap: .cghidEventTap)` mouseDown/mouseDragged/mouseUp
    /// sequence -- genuine HID-layer events, unlike `NSApp.sendEvent`, which
    /// is why this drives a REAL `NSDraggingSession` where prior Missions'
    /// `sendEvent`-based probes could not -- reordered a live three-tab strip
    /// exactly as the pure `reordering` function predicts, confirmed via the
    /// persisted `ChatTabStore` state (ground truth, not a screenshot
    /// reading), with a RoadmapBoardView card drag as the discriminating
    /// control (same CGEventPost technique, independently known-working,
    /// also verified live) proving the null result on the ORIGINAL order was
    /// the real bug and not a limit of the test method. `.onTapGesture` vs
    /// `.draggable` conflict was the first hypothesis and was REFUTED the
    /// same way (swapping `onTapGesture` for `.simultaneousGesture` changed
    /// nothing); the modifier-ORDER swap is the one change that flipped the
    /// live result from null to exact. docs/design-pane-tab-transfer.md
    /// records the full trace.
    @ViewBuilder
    private func pillView(_ item: Item) -> some View {
        let base = ChatTabPill(item: item, selected: item.id == selected, paneKey: paneKey,
                               onSelect: onSelect, onClose: closable(item) ? onClose : nil,
                               onMoveLeft: moveAction(item.id, offset: -1),
                               onMoveRight: moveAction(item.id, offset: 1),
                               onMoveToOtherPane: onMoveToOtherPane != nil
                                   ? { onMoveToOtherPane?(item.id) } : nil)
            .id(item.id)
        if onMove != nil {
            if !paneKey.isEmpty {
                base
                    .dropDestination(for: ChatTabDragPayload.self) { items, _ in
                        accept(items, before: dropInsertionPoint(for: item))
                    } isTargeted: { targetedPill(item.id, $0) }
                    .draggable(ChatTabDragPayload(pane: paneKey, id: item.id)) {
                        ChatTabDragPreview(item: item)
                    }
                    .overlay(alignment: .leading) { insertionCaret(for: item.id) }
            } else {
                base
                    .dropDestination(for: ChatTabDragPayload.self) { items, _ in
                        accept(items, before: dropInsertionPoint(for: item))
                    } isTargeted: { targetedPill(item.id, $0) }
                    .overlay(alignment: .leading) { insertionCaret(for: item.id) }
            }
        } else {
            base
        }
    }

    /// Records which pill (or the append target) is currently under a drag,
    /// clearing only this id's own claim on exit -- a stale drop-and-leave on
    /// pill A must never erase pill B's fresher `true` from a drag that has
    /// already moved on.
    private func targetedPill(_ id: Int, _ hit: Bool) {
        if hit { dropTargetID = id } else if dropTargetID == id { dropTargetID = nil }
    }

    /// The "drop here inserts before this tab" affordance (tab reorder
    /// Mission, 2026-10-12): a thin accent bar on the pill's leading edge,
    /// shown only while `dropTargetID` names it. Before this, a same-strip
    /// drag gave no visual feedback at all between pickup and release --
    /// indistinguishable from the gesture not firing, which is exactly how
    /// a working-but-silent feature reads as broken.
    @ViewBuilder
    private func insertionCaret(for id: Int) -> some View {
        if dropTargetID == id {
            Capsule().fill(Color.accentColor)
                .frame(width: 2.5)
                .padding(.vertical, 3)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
                .transition(.opacity)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatTabStrip")
        HStack(spacing: 6) {
            ScrollViewReader { scroll in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(items) { item in
                            pillView(item)
                        }
                    }
                }
                .fixedSize(horizontal: false, vertical: true)
                .onAppear { scroll.scrollTo(selected) }
                .onChange(of: ScrollTarget(ids: items.map(\.id), selected: selected)) { target in
                    scroll.scrollTo(target.selected)
                }
            }
            insertionCaret(for: Self.appendTarget)
            Button(action: onAdd) { Image(systemName: "plus") }
                .buttonStyle(.borderless)
                .fixedSize()
                .help("New chat tab")
                .accessibilityLabel("New chat tab")
        }
        .padding(.horizontal).padding(.top, Space.sm).padding(.bottom, Space.xs)
        // The WHOLE strip accepts an append-at-end drop (Mission 715) --
        // every pixel of it, not a 16pt catcher after the last pill (the
        // Mission 667 shape, which in practice meant "land exactly on a
        // pill or nothing happens"). Pills are nested destinations and win
        // where they are, so insert-before precision is unchanged.
        .contentShape(Rectangle())
        .modifier(StripDrop(enabled: onMove != nil, accept: { items in accept(items, before: nil) },
                            isTargeted: { targetedPill(Self.appendTarget, $0) }))
    }

    /// `.dropDestination` cannot be applied conditionally inline; a modifier
    /// keeps the body one expression for both the drop-enabled strip and the
    /// snapshot/test call sites that pass no `onMove`.
    private struct StripDrop: ViewModifier {
        let enabled: Bool
        let accept: ([ChatTabDragPayload]) -> Bool
        let isTargeted: (Bool) -> Void
        func body(content: Content) -> some View {
            if enabled {
                content.dropDestination(for: ChatTabDragPayload.self) { items, _ in accept(items) }
                    isTargeted: { isTargeted($0) }
            } else {
                content
            }
        }
    }

    /// A chat tab titles itself by its OWN agent (owner, 2026-10-06: "change
    /// the tabs to just show the name of the current agent" -- a tab's
    /// content-derived title said what was once typed into it, not which
    /// engine is behind it, and the two drift the moment a tab switches
    /// provider). A file tab shows its file name; `label`'s `fallback`
    /// ("Chat N") only surfaces for a caller that passes no label closure at
    /// all. Ids stay stable underneath regardless of what the label says.
    static func items(ids: [Int], file: (Int) -> ChatFileTab? = { _ in nil },
                      agent: (Int) -> String, busy: (Int) -> Bool,
                      label: (Int, String) -> String = { _, fallback in fallback }) -> [Item] {
        var chatNumber = 0
        return ids.map { id in
            if let f = file(id) {
                return Item(id: id, title: (f.path as NSString).lastPathComponent,
                            agent: "", busy: false, filePath: f.path)
            }
            chatNumber += 1
            let fallback = "Chat \(chatNumber)"
            return Item(id: id, title: label(id, fallback), agent: agent(id), busy: busy(id))
        }
    }
}

/// The explicit `.draggable(_:preview:)` image (owner screenshot, 2026-10-12
/// 19:37: "a tiny, almost invisible washed-out Claude pill" mid-drag,
/// expected "like normal tab reordering in any app"). Without a `preview:`
/// closure, `.draggable` auto-generates one from a snapshot of the SOURCE
/// view -- here `ChatTabPill`, a small capsule -- and macOS applies its own
/// system drag-image translucency/scaling on top of that snapshot. The two
/// compound: a tab pill is already compact, so the system's dimming leaves
/// almost nothing legible, unlike `RoadmapBoardView`'s full-size `BoardCard`
/// (which also relies on the system default and reads fine precisely because
/// it's large). Rather than fight the system's own alpha, this hands the
/// drag image deliberately MORE opaque and higher-contrast than the resting
/// pill -- a solid accent-tinted capsule, full title (no 20-char truncation;
/// a drag preview is a one-off label, not a strip that has to fit several),
/// and a visible border -- so it stays readable through whatever dimming the
/// OS still applies. Purely cosmetic: the SAME `ChatTabDragPayload` still
/// carries placement identity, nothing else changes.
private struct ChatTabDragPreview: View {
    let item: ChatTabStrip.Item
    var body: some View {
        HStack(spacing: Space.xs) {
            Image(systemName: item.filePath != nil ? "doc.text"
                  : item.busy ? "circle.fill" : "bubble.left")
                .font(.caption)
            Text(item.title).font(.callout).fontWeight(.medium).lineLimit(1)
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
        .background(Color.accentColor.opacity(0.92), in: Capsule())
        .overlay(Capsule().strokeBorder(Color.white.opacity(0.4), lineWidth: 1))
        .foregroundStyle(.white)
        .shadow(color: .black.opacity(0.35), radius: 4, y: 2)
        .fixedSize()
    }
}

private struct ChatTabPill: View, Equatable {
    let item: ChatTabStrip.Item
    let selected: Bool
    /// A visually identical pill in another pane has different callbacks.
    /// Keep that scope in equality so a project/pane switch refreshes them.
    let paneKey: String
    let onSelect: (Int) -> Void
    let onClose: ((Int) -> Void)?
    /// Mission 667: move-left/move-right/move-to-other-pane, each nil when
    /// not applicable (tab 0, the strip end, or moves disabled entirely) --
    /// the context menu below shows only what's actually possible.
    var onMoveLeft: (() -> Void)? = nil
    var onMoveRight: (() -> Void)? = nil
    var onMoveToOtherPane: (() -> Void)? = nil

    static func == (a: ChatTabPill, b: ChatTabPill) -> Bool {
        a.item == b.item && a.selected == b.selected && a.paneKey == b.paneKey
            && (a.onClose == nil) == (b.onClose == nil)
            && (a.onMoveLeft == nil) == (b.onMoveLeft == nil)
            && (a.onMoveRight == nil) == (b.onMoveRight == nil)
            && (a.onMoveToOtherPane == nil) == (b.onMoveToOtherPane == nil)
    }

    var body: some View {
        HStack(spacing: Space.xs) {
            Image(systemName: item.filePath != nil ? "doc.text"
                  : item.busy ? "circle.fill" : "bubble.left")
                .font(.caption2)
                .foregroundStyle(item.busy ? Color.accentColor : .secondary)
                .accessibilityHidden(true)
            Text(item.displayTitle).font(.caption)
                .lineLimit(1)
                .truncationMode(item.filePath == nil ? .tail : .middle)
                .frame(maxWidth: 120, alignment: .leading)
            if let onClose {
                Button { onClose(item.id) } label: {
                    Image(systemName: "xmark").font(.caption2)
                }
                .buttonStyle(.plain).foregroundStyle(.secondary)
                .help("Close \(item.title)")
                .accessibilityLabel("Close \(item.title)")
            }
        }
        .padding(.horizontal, Space.sm).padding(.vertical, 3)
        .background(selected ? Color.accentColor.opacity(0.20) : Color.secondary.opacity(0.10),
                    in: Capsule())
        // Mission 662 task 9: a content-free geometry witness for the
        // isolated live-click verification harness only (never intercepts
        // input; see ChatTabClickLiveProbe.swift). A plain gate, not a
        // ViewBuilder branch, so the normal render path carries zero cost.
        .background((ChatTabClickLiveProbe.enabled || ChatTabDragLiveProbe.enabled)
            ? ChatTabPillFrameProbe(paneKey: paneKey, id: item.id) : nil)
        .contentShape(Capsule())
        .onTapGesture { onSelect(item.id) }
        .help(item.helpText)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(item.accessibilityText)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityActions {
            if let onMoveLeft {
                Button("Move Left") { onMoveLeft() }
            }
            if let onMoveRight {
                Button("Move Right") { onMoveRight() }
            }
            if let onMoveToOtherPane {
                Button("Move to Other Pane") { onMoveToOtherPane() }
            }
        }
        .contextMenu {
            if onMoveLeft != nil || onMoveRight != nil || onMoveToOtherPane != nil {
                if let onMoveLeft { Button("Move Left") { onMoveLeft() } }
                if let onMoveRight { Button("Move Right") { onMoveRight() } }
                if let onMoveToOtherPane { Button("Move to Other Pane") { onMoveToOtherPane() } }
            }
        }
    }
}

/// Hosts the chat pane for ONE chat namespace (a pane key or a chat tab) and
/// owns that namespace's provider switching -- the logic ProjectDetailView
/// held when a pane had exactly one chat. It observes the namespace's own
/// ProjectViewState so the composer's agent/mode/model bindings re-render.
struct ChatTabHost: View {
    let project: String
    let model: CommandemModel
    /// The window's chat for the pane's own namespace; nil for a chat tab.
    let paneChat: CommandemChat?
    @ObservedObject var chatState: ProjectViewState
    let chatRegistry: ChatRegistry?
    let namespace: String
    let openRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)?
    let onOpenCrossSearchResult: ((String, String, String) -> Void)?
    @State private var providerChat: CommandemChat?

    /// The chat for this namespace and its current agent. The lookup is the
    /// registry's PURE read (existingChat): lookups that create or reap must
    /// never run in a body. Tab switches create the target chat in the click
    /// handler first, so switching between tabs keeps ChatPaneView mounted;
    /// only a tab whose chat was evicted shows the spinner for one frame
    /// before syncProviderChat recreates and resumes it.
    private var visibleChat: CommandemChat? {
        if let providerChat,
           providerChat.registryProject == project,
           providerChat.registryPreferenceKey == namespace,
           providerChat.registryAgent == chatState.chatAgent { return providerChat }
        if let existing = chatRegistry?.existingChat(project: project, key: namespace,
                                                     agent: chatState.chatAgent) {
            return existing
        }
        return paneChat
    }

    private var providerBinding: Binding<String> {
        Binding(get: { chatState.chatAgent }, set: { selected in
            guard selected != chatState.chatAgent else { return }
            if let chatRegistry {
                let previous = providerChat ?? paneChat
                let current = chatRegistry.chat(project: project, key: namespace, agent: selected)
                providerChat = current
                chatRegistry.setDisplayedChat(project: project, key: namespace, agent: selected)
                if let previous {
                    chatRegistry.releaseUnusedProviderChat(previous, replacingWith: current)
                }
            }
            chatState.chatAgent = selected
        })
    }

    /// What the host's chat depends on. Watched as ONE value so a tab switch
    /// that also changes the agent never pairs the new agent with the old
    /// namespace.
    private struct SyncKey: Equatable {
        let project: String
        let namespace: String
        let agent: String
    }

    /// Takes its inputs explicitly: an onChange action closure is the one
    /// built on the PREVIOUS render, so reading `namespace` there synced the
    /// tab being LEFT. The live harness caught it (2026-10-05): the sync after
    /// opening tab 2 logged the old namespace, and the new tab's chat never
    /// claimed the pane's displayed slot.
    private func syncProviderChat(_ key: SyncKey) {
        guard let chatRegistry else { return }
        let project = key.project, namespace = key.namespace, agent = key.agent
        let previous = providerChat
        let current = chatRegistry.chat(project: project, key: namespace, agent: agent)
        providerChat = current
        chatRegistry.setDisplayedChat(project: project, key: namespace, agent: agent)
        ChatTrace.note("CHAT-TAB-SYNC \(project) ns=\(namespace.debugDescription) "
            + "agent=\(agent) "
            + "paneDisplayed=\(chatRegistry.isDisplayedPane(ChatRegistry.basePaneKey(namespace))) "
            + "storeSelected=\(ChatTabStore.state(for: ChatRegistry.basePaneKey(namespace)).selected) "
            + "displayed=\((chatRegistry.displayedChatKey(pane: ChatRegistry.basePaneKey(namespace)) ?? "nil").debugDescription)")
        if let previous, previous.registryPreferenceKey == namespace {
            chatRegistry.releaseUnusedProviderChat(previous, replacingWith: current)
        }
    }

    private var syncKey: SyncKey {
        SyncKey(project: project, namespace: namespace, agent: chatState.chatAgent)
    }

    var body: some View {
        // A stable container, not a Group: modifiers on a Group attach to
        // each child, so the spinner and the chat pane would each get their
        // own onAppear/onChange. One container keeps one of each.
        VStack(spacing: 0) {
            if let chat = visibleChat {
                ChatPaneView(project: project, model: model,
                             chat: chat, mode: $chatState.chatMode,
                             chatModel: $chatState.chatModel,
                             chatEffort: $chatState.chatEffort,
                             chatAgent: providerBinding,
                             chatWorkbench: $chatState.chatWorkbench,
                             pick: $chatState.chatPick,
                             reloadNonce: $chatState.chatReloadNonce,
                             findRequest: $chatState.findRequest,
                             openRoadmapRef: openRoadmapRef,
                             onOpenCrossSearchResult: onOpenCrossSearchResult)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .onAppear { syncProviderChat(syncKey) }
        .onChange(of: syncKey) { next in syncProviderChat(next) }
    }
}
