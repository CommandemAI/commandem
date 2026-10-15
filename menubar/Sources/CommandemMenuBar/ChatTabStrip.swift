import AppKit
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
/// TRANSPORT HISTORY (kept because the file has now tried three): the strip
/// shipped first on `.onDrag { NSItemProvider }` / `.onDrop(of:)` (never
/// moved a tab in the field); then on SwiftUI `.draggable`/`.dropDestination`
/// (Mission 714) carrying this struct via `Transferable`'s
/// `CodableRepresentation` -- which worked, but needed a load-bearing
/// modifier-order rule (`.draggable` last) that silently ate every live
/// pointer drag when gotten backwards, and whose auto/hand-tuned drag
/// PREVIEW still read as "an opaque accent-blue capsule, not the tab" per
/// the owner's 2026-10-15 screenshot. docs/design-tab-strip-appkit-drag.md
/// (Mission m-22f667f4) is the THIRD: an AppKit `NSDraggingSession` driven
/// directly, Pathem-style (`~/Code/Pathem/.../TabbedPaneController.swift`),
/// which removes the modifier-order failure class structurally (there is no
/// modifier order) and makes the drag image the dragged chip's own pixels
/// by construction. This struct's FIELDS are the one thing that has never
/// changed across all three transports -- every mutation path
/// (`CommandemWindow.handleTabMove`/`moveTabToOtherPane`,
/// `ChatTabStore.move`/`moveRoot`/`reorder`) validates against `pane`/`id`
/// alone, never the wire encoding. `Transferable` conformance is KEPT (even
/// though the new AppKit chips no longer write a `Transferable`-decodable
/// drag) only so `CommandemWindow.swift`'s existing window-level
/// `.dropDestination(for: ChatTabDragPayload.self)` -- left deliberately
/// untouched, see the design doc's "type-check ceiling" section -- still
/// compiles. See `ChatTabDragPasteboard` below for the transport the new
/// chips actually use.
struct ChatTabDragPayload: Codable, Equatable, Transferable {
    let pane: String
    let id: Int

    static var transferRepresentation: some TransferRepresentation {
        CodableRepresentation(contentType: .commandemChatTab)
    }
}

/// The wire transport the new AppKit chips actually write/read: a plain
/// `NSPasteboardItem` property list under the SAME exported UTType
/// `ChatTabDragPayload`/Info.plist already declare, mirroring Pathem's own
/// `TabDrag.item(side:index:)`. Deliberately NOT routed through
/// `Transferable`/`CodableRepresentation` -- see the design doc's "Affordance
/// deliberately narrowed" section for why betting on cross-transport decode
/// compatibility with the (now vestigial) SwiftUI-side `.dropDestination`
/// was rejected rather than silently relied on.
enum ChatTabDragPasteboard {
    static let type = NSPasteboard.PasteboardType(UTType.commandemChatTab.identifier)

    static func item(pane: String, id: Int) -> NSPasteboardItem {
        let item = NSPasteboardItem()
        item.setPropertyList(["pane": pane, "id": id], forType: type)
        return item
    }

    static func payload(_ pasteboard: NSPasteboard) -> ChatTabDragPayload? {
        guard let plist = pasteboard.propertyList(forType: type) as? [String: Any],
              let pane = plist["pane"] as? String, let id = plist["id"] as? Int else { return nil }
        return ChatTabDragPayload(pane: pane, id: id)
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

    /// Where a drop landing ON `item` should actually insert: itself, EXCEPT
    /// tab 0, which the design doc keeps permanently first -- "Dropping
    /// before the permanent first tab inserts after it" -- so that drop
    /// redirects to whatever currently sits second (append if tab 0 is the
    /// only tab). PURE and STATIC (docs/design-tab-strip-appkit-drag.md):
    /// the AppKit bar (`ChatTabBarView.beforeID(atSlot:)`) shares this exact
    /// decision rather than reimplementing it, so the drop-on-a-pill path
    /// and the drop-at-a-raw-slot path can never disagree.
    static func dropInsertionPoint(in items: [Item], for item: Item) -> Int? {
        guard item.id == 0 else { return item.id }
        return items.count > 1 ? items[1].id : nil
    }

    /// Slot-indexed sibling of `dropInsertionPoint(in:for:)`: `slot` is an
    /// ARRANGEMENT position (0 = before every chip, `items.count` = after
    /// the last one / append), the shape `ChatTabBarView.insertionIndexAt`
    /// computes from a drop point's x-coordinate. Append (`slot >=
    /// items.count`) is always `nil`; otherwise it defers to the pill-keyed
    /// decision above so dropping "onto slot N" and "onto items[N]" agree.
    static func beforeID(in items: [Item], forSlot slot: Int) -> Int? {
        guard slot < items.count else { return nil }
        return dropInsertionPoint(in: items, for: items[slot])
    }

    private func dropInsertionPoint(for item: Item) -> Int? {
        Self.dropInsertionPoint(in: items, for: item)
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
    /// move it can't actually make, matching every other boundary. UNCHANGED
    /// by the AppKit drag port (docs/design-tab-strip-appkit-drag.md): the
    /// context menu and VoiceOver actions still call this exact function.
    func moveAction(_ id: Int, offset: Int) -> (() -> Void)? {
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
    func closable(_ item: Item) -> Bool {
        item.id != 0 || items.count == 1
    }

    /// AppKit-hosted strip (docs/design-tab-strip-appkit-drag.md, Mission
    /// m-22f667f4): a real `NSDraggingSession` per chip (the chip's OWN
    /// pixels as the drag image, a 6pt threshold, Pathem's
    /// `TabbedPaneController`/`TabChipView`/`TabBarStack` pattern ported,
    /// not its types) replaces the `.draggable`/`.dropDestination` pair this
    /// view used to build per pill. Everything DATA-LAYER -- `onSelect`,
    /// `onClose`, `closable`, `moveAction`, `onMove`, `onMoveToOtherPane`,
    /// `ChatTabStore` itself -- is unchanged; only the transport moved to
    /// `ChatTabBarHost` (ChatTabBarAppKit.swift). The drag mechanism now
    /// lives entirely in plain AppKit view code, outside SwiftUI's render
    /// graph, so no `@State` here drives a per-frame re-render during a
    /// drag (a strict improvement over the old `dropTargetID` design).
    var body: some View {
        let _ = RenderWatch.tick("ChatTabStrip")
        ChatTabBarHost(items: items, selected: selected, paneKey: paneKey,
                       onSelect: onSelect, onClose: onClose, onAdd: onAdd,
                       closable: closable, onMove: onMove,
                       onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction)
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
