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
/// tab, and a trailing "+". A direct retarget of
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
    @Environment(\.renderContext) private var renderContext
    struct Item: Equatable, Identifiable {
        let id: Int
        let title: String
        let agent: String
        let busy: Bool
        /// The project-relative path for a file tab; nil for a chat tab.
        var filePath: String? = nil
        /// Full model display name, retained in hover/accessibility detail.
        var modelLabel: String? = nil
        /// Requested configuration, never a provider-reported effective effort.
        var effort: String = "default"
        /// Derived presentation only; original metadata remains in detail.
        var shortTitle: String? = nil
        /// Persona tooltip lines (ChatTabPersonaMenu.chipDetail), nil = no persona.
        var personaDetail: String? = nil
        var customCaption = false
        var roleID: String? = nil
        var localModelDetail: String? = nil
        /// Real approval/plan gate input; not inferred from colour or messages.
        var needsYou = false
        /// The chat's last error is set (tab search status only).
        var failed = false
        /// The chat's last stream event, nil before it started; tab search
        /// shows it as "5m ago". Read once per items build, never observed.
        var lastActive: Date? = nil
        /// The family alone ("Sonnet", "Flash", "Coder"): what a chip too narrow
        /// for brand plus family shows (owner decision 2026-11-27). Nil for a
        /// custom caption, a file tab and a caption of one word.
        var familyTitle: String? = nil
        /// The lane's permanent @name (without "@"), read from the in-memory
        /// name cache; nil until the registry has answered. Never fetched here.
        var handle: String? = nil
        /// The tab's project and preference key, so the strip can fill `handle`
        /// from the cache when the registry answers after the items were built.
        var nameKey: ChatTabHandleCache.Key? = nil

        /// The lane's working role (Admiral, Coordinator, ...), distinct from
        /// the persona `roleID`. Nil when the app does not know one.
        var laneRole: OperationalLaneRole? = nil

        /// The Admiral's Guard seat label ("Coordinator", "Builder: claude-18"),
        /// resolved from squadron data already in memory; nil outside the Guard.
        var guardLabel: String? = nil

        /// Working role and @name for the caption, persona for the tooltip.
        /// Nil for a file tab or a lane with none of the three.
        var identity: ChatTabShortLabel.Identity? {
            guard filePath == nil else { return nil }
            return ChatTabShortLabel.identity(workingRole: laneRole,
                                              personaTitle: OperatorNoteRoles.role(roleID)?.title, handle: handle,
                                              guardLabel: guardLabel)
        }

        /// What an owner-named or identity-less chip shows. An owner's own
        /// caption outranks the working role and @name; those stay in the tooltip.
        private var showsIdentity: Bool { identity?.caption != nil && !customCaption }

        /// Captions and detail have different budgets. Keep the full title for
        /// hover/accessibility, but never let one prompt or filename own the strip.
        var displayTitle: String {
            if filePath != nil { return ChatTabShortLabel.legacyCaption(title, isFile: true) }
            if showsIdentity, let caption = identity?.caption { return caption }
            return shortTitle ?? ChatTabShortLabel.legacyCaption(title)
        }

        /// The narrower caption a cramped chip falls back to: the @name or the
        /// role alone for an identified lane, else the family alone.
        var narrowTitle: String? { showsIdentity ? identity?.compact : familyTitle }

        /// The last resort before the icon alone: the brand caption, for a chip
        /// whose full text is the role and @name.
        var brandTitle: String? { showsIdentity ? (shortTitle ?? ChatTabShortLabel.legacyCaption(title)) : nil }

        /// The hover text. When the chip may show a shorter caption, the full
        /// caption leads it, so nothing is lost by the shortening; the full
        /// role and @name always lead when the lane has them.
        var helpText: String {
            guard filePath == nil else { return baseHelpText }
            if let identity { return identity.detail + "\n" + baseHelpText }
            guard familyTitle != nil else { return baseHelpText }
            return displayTitle + "\n" + baseHelpText
        }

        private var baseHelpText: String {
            guard let filePath else {
                if let localModelDetail {
                    return (customCaption ? title + "\n" : "") + localModelDetail + (needsYou ? "\nAwaiting approval" : busy ? "\nWorking" : "")
                }
                let agentLabel = ChatAgentPrefs.label(agent)
                var detail = title == agentLabel ? title : title + " (" + agentLabel + ")"
                let hasModel = modelLabel.map { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty } ?? false
                if hasModel, let modelLabel { detail += "\nModel: " + modelLabel }
                if hasModel || (!effort.isEmpty && effort != "default") {
                    let requested = effort == "default" || effort.isEmpty ? "Provider default" : effort
                    detail += "\nRequested effort: " + requested + ". Effective effort is not reported."
                }
                if let personaDetail { detail += "\n" + personaDetail }
                if needsYou { detail += "\nAwaiting approval" }
                else if busy { detail += "\nWorking" }
                return detail
            }
            return filePath
        }

        var accessibilityText: String {
            filePath.map { title + "\n" + $0 } ?? helpText
        }
    }

    let items: [Item]
    /// Fills a handle that arrived after the items were built; a dictionary read.
    @ObservedObject private var handles = ChatTabHandleCache.shared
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
    /// Called only after native hover dwell, never while building this view.
    var hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil
    /// Project/namespace ownership for panes reused without changing tab ids.
    var hoverScope: String = ""
    var tabNameLookup: ((Int) async -> ChatTabNameLookup?)? = nil
    var tabNameIdentity: ((Int) -> [Data]?)? = nil
    var nameCopyFeedback: ((String) -> Void)? = nil
    var openTabNames: [OpenChatTabName] = []
    var registerTabName: ((OpenChatTabName) async -> ChatTabNameLookup)? = nil


    /// Every chip identifies its literal insertion position, regardless of
    /// the conversation's original namespace or current display position.
    static func dropInsertionPoint(in items: [Item], for item: Item) -> Int? {
        item.id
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

    /// Menu/accessibility reorders use the same callback as a drop. Only
    /// the current positional boundary or an actual self-drop is refused;
    /// the original conversation has no privileged display position.
    func moveAction(_ id: Int, offset: Int) -> (() -> Void)? {
        guard let onMove, let idx = items.firstIndex(where: { $0.id == id }) else { return nil }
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

    /// Every tab has the same close affordance. The window applies the
    /// last-tab fallback and busy confirmation, independent of identity.
    func closable(_ item: Item) -> Bool { true }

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
        let _ = RenderWatch.tick("ChatTabStrip", context: renderContext)
        ChatTabBarHost(items: resolvedItems, selected: selected, paneKey: paneKey,
                       onSelect: onSelect, onClose: onClose, onAdd: onAdd,
                       closable: closable, onMove: onMove,
                       onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction,
                       hoverSnapshot: hoverSnapshot, hoverScope: hoverScope,
                       tabNameLookup: tabNameLookup, tabNameIdentity: tabNameIdentity,
                                 nameCopyFeedback: nameCopyFeedback)
            .background { OpenChatTabNameRegistration(targets: openTabNames, register: registerTabName) }
    }

    /// Items with any missing @name taken from the in-memory cache.
    private var resolvedItems: [Item] {
        items.map { item in
            guard item.handle == nil, let key = item.nameKey, let name = handles.handle(for: key) else { return item }
            var copy = item
            copy.handle = name
            if copy.guardLabel == nil {
                copy.guardLabel = ChatTabShortLabel.guardLabel(handle: name, squadrons: SquadronStore.shared.openSquadrons)
            }
            return copy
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
                      modelLabel: (Int) -> String? = { _ in nil },
                      localIdentity: (Int) -> LocalModelTabIdentity? = { _ in nil },
                      effort: (Int) -> String = { _ in "default" },
                      personaDetail: (Int) -> String? = { _ in nil },
                      label: (Int, String) -> String = { _, fallback in fallback },
                      name: ((Int) -> ChatTabShortLabel.Name)? = nil,
                      roleID: (Int) -> String? = { _ in nil },
                      laneRole: (Int) -> OperationalLaneRole? = { _ in nil },
                      handle: (Int) -> String? = { _ in nil },
                      nameKey: (Int) -> ChatTabHandleCache.Key? = { _ in nil },
                      needsYou: (Int) -> Bool = { _ in false },
                      failed: (Int) -> Bool = { _ in false },
                      lastActive: (Int) -> Date? = { _ in nil },
                      guardLabel: (Int) -> String? = { _ in nil }) -> [Item] {
        var chatNumber = 0
        var names: [ChatTabShortLabel.Name?] = []
        var items = ids.map { id in
            if let f = file(id) {
                names.append(nil)
                return Item(id: id, title: (f.path as NSString).lastPathComponent,
                            agent: "", busy: false, filePath: f.path)
            }
            chatNumber += 1
            let fallback = "Chat \(chatNumber)"
            var explicitName = name?(id)
            if case let .custom(raw)? = explicitName,
               raw.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { explicitName = .automatic }
            names.append(explicitName)
            let provider = agent(id)
            let model = modelLabel(id)
            // Keep actual-turn provenance through this projection. A plain
            // modelLabel from other callers remains configured-only evidence.
            let local = provider == "local" ? localIdentity(id)
                ?? LocalModelTabCache.shared.identity(configured: model ?? "default") : nil
            let title: String
            if case let .custom(raw)? = explicitName { title = raw }
            else { title = local?.title ?? label(id, fallback) }
            return Item(id: id, title: title, agent: provider, busy: busy(id),
                        modelLabel: local == nil ? model : local?.model, effort: effort(id), personaDetail: personaDetail(id),
                        customCaption: { if case .custom? = explicitName { return true }; return false }(), roleID: roleID(id),
                        localModelDetail: local?.tooltip, needsYou: needsYou(id),
                        failed: failed(id), lastActive: lastActive(id),
                        handle: handle(id), nameKey: nameKey(id), laneRole: laneRole(id),
                        guardLabel: guardLabel(id))
        }
        let chatIndices = items.indices.filter { items[$0].filePath == nil }
        let labels = ChatTabShortLabel.labels(for: chatIndices.map { index in
            let item = items[index]
            return .init(id: item.id, agent: item.agent,
                         agentLabel: ChatAgentPrefs.label(item.agent),
                         name: names[index] ?? .custom(item.title),
                         modelLabel: item.agent == "local" ? item.modelLabel
                             : item.modelLabel.map { modelCaption(agent: item.agent, configured: $0) })
        })
        for (index, label) in zip(chatIndices, labels) {
            items[index].shortTitle = label.caption
            items[index].familyTitle = familyCaption(label.caption, custom: items[index].customCaption)
        }
        return items
    }

    /// "Claude Sonnet" -> "Sonnet", "Qwen Coder" -> "Coder", "Claude Opus 2" ->
    /// "Opus 2". Nil for a custom name, a one-word caption, or one that is not
    /// a brand plus family ("Local (no model)", an ellipsized caption).
    static func familyCaption(_ caption: String, custom: Bool) -> String? {
        guard !custom, !caption.contains("("), !caption.contains("\u{2026}") else { return nil }
        let words = caption.split(separator: " ")
        guard words.count >= 2 else { return nil }
        return words.dropFirst().joined(separator: " ")
    }

    /// A reported id outranks configuration and user aliases. Only numeric
    /// version components actually present in the id may appear in the short
    /// caption; the alias-version table is not a session-resolution source.
    static func modelCaption(agent: String, configured: String, reported: String = "") -> String {
        if agent == "local" {
            return LocalModelTabCache.shared.identity(configured: configured, reported: reported).model ?? ""
        }
        let reported = reported.trimmingCharacters(in: .whitespacesAndNewlines)
        let model = reported.isEmpty ? configured.trimmingCharacters(in: .whitespacesAndNewlines) : reported
        if let caption = versionedModelCaption(agent: agent, model: model) { return caption }
        if agent == "claude", ChatModelPrefs.aliasVersion[model] != nil {
            return ChatTierRouting.modelLabel(agent: agent, model: model)
        }
        // An unfamiliar reported id is still evidence. Preserve it verbatim;
        // a user display alias could otherwise erase its version entirely.
        if !reported.isEmpty { return reported }
        return ChatProviderModels.label(model.isEmpty ? "default" : model, agent: agent, preferencesRaw: "")
    }

    private static func versionedModelCaption(agent: String, model: String) -> String? {
        func digits(_ part: Substring, maximum: Int) -> Bool {
            !part.isEmpty && part.count <= maximum && part.utf8.allSatisfy { (48...57).contains($0) }
        }
        if agent == "claude", model.hasPrefix(agent + "-") {
            var parts = model.dropFirst(agent.count + 1).split(separator: "-", omittingEmptySubsequences: false)
            // A trailing eight-digit stamp is not a minor version. Other
            // suffixes stay raw rather than guessing how to interpret them.
            if parts.count >= 3, let last = parts.last, last.count == 8, digits(last, maximum: 8) {
                parts.removeLast()
            }
            guard (2...3).contains(parts.count), !parts[0].isEmpty,
                  parts[0].utf8.allSatisfy({ (97...122).contains($0) }),
                  parts.dropFirst().allSatisfy({ digits($0, maximum: 3) }) else { return nil }
            let family = ChatTierRouting.modelLabel(agent: agent, model: String(parts[0]))
            return family + " " + parts.dropFirst().joined(separator: ".")
        }
        if agent == "codex" {
            let parts = model.split(separator: "-", omittingEmptySubsequences: false)
            if parts.count == 3, parts[0] == "gpt", parts[2] == agent {
                let version = parts[1].split(separator: ".", omittingEmptySubsequences: false)
                guard (1...2).contains(version.count), version.allSatisfy({ digits($0, maximum: 3) }) else { return nil }
                return parts[0].uppercased() + "-" + String(parts[1]) + " " + ChatAgentPrefs.label(agent)
            }
        }
        return nil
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
            if let refusal = chatState.resumeRefusal {
                ChatResumeRefusalBanner(
                    refusal: refusal,
                    onGo: {
                        SessionPickerOwnership.go(to: refusal, model: model)
                        chatState.resumeRefusal = nil
                    },
                    onDismiss: { chatState.resumeRefusal = nil })
                    .equatable()
            }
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
        .onChange(of: chatState.modelNotice) { text in
            guard let text else { return }
            visibleChat?.notice = text
            chatState.modelNotice = nil
        }
    }
}
