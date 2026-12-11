import AppKit
import SwiftUI

// ComposerField is the chat input. It wraps an NSTextView so we can give
// it the chat convention plain SwiftUI TextField can't on macOS 13:
//   Return        -> send
//   Shift/Opt+Ret -> insert a newline
// It grows with content (the parent frames its height) and draws a
// placeholder when empty.
//
// It also drives inline completion (Claude-Code style): typing `@` pops a
// fuzzy list of the project's git-tracked files (inserts the path); a `/` at
// the start of a line pops the slash commands claude advertises. Both reuse
// NSTextView's native completion UI (list + arrow/tab/enter + insertion); the
// only custom parts are recognizing the @/​/ tokens and supplying candidates.
struct ComposerField: NSViewRepresentable {
    @Environment(\.renderContext) private var renderContext
    @Binding var text: String
    var placeholder: String
    var isEnabled: Bool
    var slashCommands: [String] = []
    var workingDir: String = ""
    // The summonable super-agent's display name ("Commander"). Non-empty arms
    // an "@<name>" candidate at the TOP of the @-completion list, but only for
    // a token at position 0 -- CommanderSummon.parse is leading-only, so a
    // mid-text "@Com" keeps completing files. The call site passes "" for
    // providers whose submit path doesn't route summons (non-claude).
    var agentMention: String = ""
    var agentMentions: [String] = []
    // @-suggestion list sources (see MentionSuggestions.swift). The project
    // names the tab directory to read; "" disables the custom list entirely
    // (snapshot fixtures, callers with no project) and leaves native completion.
    var mentionProject: String = ""
    var mentionDirectory: MentionDirectory = .shared
    /// True in the Admiral's own chat: no @admiral self-entry, and the host
    /// project's own lanes are offered (the Admiral has no pane of its own).
    var mentionInsideAdmiral = false
    var mentionFrequency: MentionFrequency = .shared
    var onSend: () -> Void
    // A native edit to empty is distinct from a programmatic send/restore/flush
    // clear. Deliver it before the debounced binding can hide the transition.
    var onManualClear: (() -> Void)? = nil
    var onFocusChange: ((Bool) -> Void)? = nil
    // History ring (shell/Cursor idiom). onRecall fires on Up when the caret is
    // on the FIRST line (walk BACK through prior user messages); onRecallForward
    // on Down while cycling (walk FORWARD); onRecallCancel on Escape (restore the
    // in-progress draft). The hooks mutate SwiftUI state, so they are fired
    // deferred (like onSend); consumption is decided SYNCHRONOUSLY from caret
    // position + isRecalling, so multi-line caret navigation is never stolen.
    var onRecall: (() -> Void)? = nil
    var onRecallForward: (() -> Void)? = nil
    var onRecallCancel: (() -> Void)? = nil
    // True while the history ring is active (an entry is recalled). Down and
    // Escape only consume the key when this is set; Up enters the ring from the
    // first line regardless. A plain sync read -- no mutation, no re-entrancy.
    var isRecalling: Bool = false
    // Auto-focus key: whenever this CHANGES (e.g. the selected project), the
    // field takes keyboard focus -- so clicking a project drops you straight
    // into the composer, the VS Code behaviour. "" disables auto-focus.
    var focusKey: String = ""
    // The chat namespace this composer belongs to, for ComposerFlushRegistry.
    // "" skips registration (callers that don't need external flush, e.g.
    // off-screen snapshot fixtures).
    var flushKey: String = ""
    // Mirrored transfer needs an ordinary retained draft. Ephemeral drafts
    // require a separate memory handoff, so callers opt in only when their
    // persistence hook can retain the flushed text for an arriving composer.
    var allowsMirroredTransfer: Bool = false
    // Called immediately after the native-editor flush pushes the live text
    // into the `text` binding: the SECOND debounce layer (binding ->
    // ChatDraftPrefs, 400ms in ChatPaneView) lives above this view, so the
    // caller supplies its own cancel-and-persist step. Mission 667's design
    // doc: "cancel BOTH debounce layers" -- flushing only the first would
    // still leave a cross-pane move reading the destination's STALE
    // persisted draft (set up to 400ms stale) rather than what was just typed.
    var onFlushPersist: (() -> Void)? = nil
    // Existing owner routes only. Scope is the memory-only recall owner binding;
    // it retires an already-open menu when provider/account/session changes.
    var contextMenuScopeKey: String = ""
    var onAttachImage: (() -> Void)? = nil
    /// Cmd-V hook: returns true when the pasteboard was an image paste and was
    /// handled (attached, or refused with a notice); false leaves it to text paste.
    var onPasteAttachments: ((NSPasteboard) -> Bool)? = nil
    var onOpenQuickActions: (() -> Void)? = nil
    var onDiscoverRecipes: (() -> Void)? = nil

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.borderType = .noBorder

        let tv = ComposerTextView()
        tv.onFocusChange = onFocusChange
        tv.setAccessibilityLabel("Message")
        tv.setAccessibilityHelp("Return sends. Shift-Return or Option-Return inserts a new line.")
        tv.delegate = context.coordinator
        tv.onSend = onSend
        tv.onPasteAttachments = onPasteAttachments
        tv.traceNamespace = flushKey
        tv.onResignMentions = { [weak coordinator = context.coordinator] in coordinator?.hideMentionList() }
        tv.onRecall = onRecall
        tv.onRecallForward = onRecallForward
        tv.onRecallCancel = onRecallCancel
        tv.isRecalling = isRecalling
        tv.string = text
        tv.placeholderString = placeholder
        tv.font = .systemFont(ofSize: NSFont.systemFontSize)
        tv.isRichText = false
        tv.registerForDraggedTypes(tv.registeredDraggedTypes + [.png, .tiff, .fileURL])
        tv.isEditable = isEnabled
        tv.drawsBackground = false
        tv.allowsUndo = true
        tv.textContainerInset = NSSize(width: 4, height: 5)
        tv.isAutomaticQuoteSubstitutionEnabled = false
        tv.isAutomaticDashSubstitutionEnabled = false
        // macOS auto-completion defaults ON and pops the panel on ANY word
        // boundary -- including a bare '@' -- BYPASSING the r.length >= 2 guard
        // in textDidChange (that guard only governs our own complete(nil)). Left
        // on, typing '@' auto-shows the file list ('.claude/settings.json' first,
        // the empty-query rank) and Return/Space accepts it instead of inserting
        // a literal '@'. Disable it so ONLY our gated path opens the picker: a
        // bare '@' stays literal, the completer appears only once you name a file
        // ('@sr'). Completes the b9ced36b fix, which missed this second path.
        tv.isAutomaticTextCompletionEnabled = false

        // Required NSTextView-in-NSScrollView geometry: without these the
        // view can fail to lay out / crash. Mirrors what
        // NSTextView.scrollableTextView() configures.
        let big = CGFloat.greatestFiniteMagnitude
        tv.minSize = NSSize(width: 0, height: 0)
        tv.maxSize = NSSize(width: big, height: big)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = [.width]
        tv.textContainer?.containerSize = NSSize(width: 0, height: big)
        tv.textContainer?.widthTracksTextView = true

        context.coordinator.slashCommands = slashCommands
        context.coordinator.agentMention = agentMention
        context.coordinator.agentMentions = agentMentions
        context.coordinator.mentionProject = mentionProject
        context.coordinator.mentionDirectory = mentionDirectory
        context.coordinator.mentionInsideAdmiral = mentionInsideAdmiral
        context.coordinator.mentionFrequency = mentionFrequency
        context.coordinator.reloadFiles(workingDir)

        scroll.documentView = tv
        context.coordinator.onFlushPersist = onFlushPersist
        context.coordinator.onManualClear = onManualClear
        context.coordinator.allowsMirroredTransfer = allowsMirroredTransfer
        if !flushKey.isEmpty {
            context.coordinator.registeredKey = flushKey
            context.coordinator.registrationToken = ComposerFlushRegistry.register(
                namespace: flushKey,
                snapshot: { [weak tv, weak coordinator = context.coordinator] in
                    guard let tv, let coordinator, coordinator.allowsMirroredTransfer,
                          coordinator.onFlushPersist != nil,
                          !tv.hasMarkedText() else { return nil }
                    return tv.string
                }, canFlush: { [weak coordinator = context.coordinator] in
                    coordinator?.mirrorScopeIsCoherent == true
                }) { [weak tv, weak coordinator = context.coordinator] in
                guard let tv, let coordinator else { return }
                coordinator.flush(tv)
                coordinator.onFlushPersist?()
            }
        }
        context.coordinator.refreshContextMenu(tv, scopeKey: contextMenuScopeKey,
            attachImage: onAttachImage, quickActions: onOpenQuickActions, discoverRecipes: onDiscoverRecipes)
        return scroll
    }

    static func dismantleNSView(_ nsView: NSScrollView, coordinator: Coordinator) {
        if let editor = nsView.documentView as? ComposerTextView {
            coordinator.retireContextMenu(editor)
            editor.invalidateFocusPublication()
        }
        if let key = coordinator.registeredKey, let token = coordinator.registrationToken {
            ComposerFlushRegistry.unregister(namespace: key, token: token)
        }
    }

    func updateNSView(_ nsView: NSScrollView, context: Context) {
        guard let tv = nsView.documentView as? ComposerTextView else { return }
        tv.onFocusChange = onFocusChange
        // A legal transfer flushes BEFORE this host can change scope. If a
        // reused host instead changes namespace with unresolved native typing,
        // keep its old binding/work untouched and refuse all transfer flushes
        // until a fresh host mounts. Never feed that queued work a new binding
        // or reset its only unsaved native buffer. Undo-to-base can have equal
        // text with pending work, so bytes alone are not a safe boundary.
        let nextKey = flushKey.isEmpty ? nil : flushKey
        if context.coordinator.registeredKey != nextKey {
            if context.coordinator.hasPendingNativeSync
                    || !tv.string.utf8.elementsEqual(context.coordinator.lastPushed.utf8) {
                context.coordinator.mirrorScopeIsCoherent = false
            } else {
                // A CLEAN handoff (nothing unflushed -- either there never was,
                // or a caller already flushed it via ComposerFlushRegistry
                // before changing the namespace; see selectChatTab/addChatTab/
                // addNewChatTab/the project-switch onChange) restores
                // coherence for the new namespace. Without this,
                // mirrorScopeIsCoherent was write-once-false for this host's
                // entire lifetime: ONE dirty handoff anywhere permanently
                // disabled draft delivery and flushing for every namespace
                // this reused host would EVER show again (2026-10-09 audit
                // finding 1 -- wrong-tab draft delivery, clear-on-send no
                // longer clearing, every later tab move silently refused).
                context.coordinator.mirrorScopeIsCoherent = true
            }
        }
        if context.coordinator.mirrorScopeIsCoherent {
            context.coordinator.text = $text
            context.coordinator.onManualClear = onManualClear
        }
        // Apply an EXTERNAL binding change (draft restore on project switch,
        // clear-on-send, the roadmap "work on this in chat" tee-up), but NEVER
        // clobber what the user is actively typing. Our own debounced pushes
        // (see textDidChange) echo back as text == coordinator.lastPushed, which
        // we ignore so a mid-debounce parent re-render can't reset the field to a
        // stale value and drop keystrokes.
        if context.coordinator.mirrorScopeIsCoherent,
           tv.string != text && text != context.coordinator.lastPushed {
            tv.string = text
            context.coordinator.lastPushed = text
        }
        tv.onSend = onSend
        tv.onPasteAttachments = onPasteAttachments
        tv.traceNamespace = flushKey
        tv.onResignMentions = { [weak coordinator = context.coordinator] in coordinator?.hideMentionList() }
        tv.onRecall = onRecall
        tv.onRecallForward = onRecallForward
        tv.onRecallCancel = onRecallCancel
        tv.isRecalling = isRecalling
        // Only assign when actually changed: placeholderString's didSet
        // marks the view needsDisplay, and updateNSView runs on EVERY
        // parent re-render -- which is once per streamed delta while a
        // reply flows. Reassigning the (unchanged) placeholder each time
        // forced a composer redraw per delta, which is the typing lag.
        if tv.placeholderString != placeholder { tv.placeholderString = placeholder }
        if tv.isEditable != isEnabled { tv.isEditable = isEnabled }
        context.coordinator.slashCommands = slashCommands
        context.coordinator.agentMention = agentMention
        context.coordinator.agentMentions = agentMentions
        context.coordinator.mentionProject = mentionProject
        context.coordinator.mentionDirectory = mentionDirectory
        context.coordinator.mentionInsideAdmiral = mentionInsideAdmiral
        context.coordinator.mentionFrequency = mentionFrequency
        context.coordinator.reloadFiles(workingDir)
        // Kept fresh every render, the same way tv.onSend is above -- the
        // registered closure (below) reads it off the coordinator at flush
        // time, never a value captured once at registration.
        context.coordinator.onFlushPersist = onFlushPersist
        context.coordinator.allowsMirroredTransfer = allowsMirroredTransfer
        // Re-register if the namespace changed under a REUSED view (defensive;
        // ChatPaneView typically gets fresh identity per namespace, but this
        // keeps the registry correct even if that ever stops holding).
        if context.coordinator.registeredKey != (flushKey.isEmpty ? nil : flushKey) {
            if let oldKey = context.coordinator.registeredKey, let oldToken = context.coordinator.registrationToken {
                ComposerFlushRegistry.unregister(namespace: oldKey, token: oldToken)
            }
            context.coordinator.registeredKey = flushKey.isEmpty ? nil : flushKey
            context.coordinator.registrationToken = flushKey.isEmpty ? nil : ComposerFlushRegistry.register(
                namespace: flushKey,
                snapshot: { [weak tv, weak coordinator = context.coordinator] in
                    guard let tv, let coordinator, coordinator.allowsMirroredTransfer,
                          coordinator.onFlushPersist != nil,
                          !tv.hasMarkedText() else { return nil }
                    return tv.string
                }, canFlush: { [weak coordinator = context.coordinator] in
                    coordinator?.mirrorScopeIsCoherent == true
                }) { [weak tv, weak coordinator = context.coordinator] in
                guard let tv, let coordinator else { return }
                coordinator.flush(tv)
                coordinator.onFlushPersist?()
            }
        }
        // Refresh callbacks even when draft bytes/geometry are unchanged.
        context.coordinator.refreshContextMenu(tv, scopeKey: contextMenuScopeKey,
            attachImage: onAttachImage, quickActions: onOpenQuickActions, discoverRecipes: onDiscoverRecipes)
        // Auto-focus on a focusKey change (project switch / first appearance):
        // clicking a project lands the caret in the composer, VS Code-style.
        // Deferred so the window/first-responder chain settles. The key is
        // latched ONLY once the field is attached to a window: the old code
        // latched up front, so when the view hadn't attached yet (a fresh pane
        // on a project switch -- the common case) the one attempt hit
        // `tv.window == nil`, bailed, and never retried -- "focus sometimes
        // doesn't happen". Now a nil-window attempt leaves the key unlatched
        // and a short retry ladder covers the attach race; any later
        // updateNSView retries too.
        if isEnabled, !focusKey.isEmpty, context.coordinator.lastFocusKey != focusKey {
            let key = focusKey
            let coord = context.coordinator
            func attempt(_ remaining: Int) {
                DispatchQueue.main.async { [weak tv] in
                    guard let tv, coord.lastFocusKey != key else { return }
                    guard let win = tv.window else {
                        if remaining > 0 {
                            DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { attempt(remaining - 1) }
                        }
                        return // not attached yet; stay unlatched so updates retry
                    }
                    coord.lastFocusKey = key
                    if win.firstResponder !== tv { win.makeFirstResponder(tv) }
                }
            }
            // ~1.5s of 50ms hops: a COLD LAUNCH attaches the window well after
            // the first updateNSView (the 4-hop ladder lost that race in the
            // field); a switch between live panes latches on hop one.
            attempt(30)
        }
    }

    // Deterministic size answer for SwiftUI layout. Without this override,
    // SwiftUI interrogates the NSScrollView's AppKit fitting size, which
    // depends on the view's CURRENT transient bounds -- so under a flex frame
    // inside the composer bar's width-negotiating HStack, the answer at width
    // W changed the width, which changed the answer, and layout never
    // converged: a main-thread storm at ~100% CPU (sampled live:
    // _FlexFrameLayout -> PlatformViewLayoutEngine.sizeThatFits recursion).
    // SwiftUI layout REQUIRES idempotent answers; AppKit's fittingSize isn't.
    // This computes height as a pure function of (text, width) -- measured
    // text height plus the insets set in makeNSView, clamped to the same
    // 24...120 band the call site used to impose via .frame -- and memoizes
    // the last answer so repeated same-width probes cost nothing.
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSScrollView,
                      context: Context) -> CGSize? {
        let layout = RenderWatch.beginLayout(renderContext)
        defer { RenderWatch.endLayout(layout) }
        RenderWatch.LayoutPassBeacon.tick()
        RenderWatch.SubBeacons.tick(.composer) // wedge-41 sub-region attribution
        defer { RenderWatch.SubBeacons.done(.composer) } // entries>exits = inside a pass
        // Live text (the binding lags the debounce; the field re-measures on
        // the debounced push). Fall back to the binding pre-makeNSView.
        let tv = nsView.documentView as? ComposerTextView
        let string = tv?.string ?? text
        let font = tv?.font ?? .systemFont(ofSize: NSFont.systemFontSize)
        // Width: accept the proposal; for the nil "ideal" probe reuse the last
        // real width so the answer stays stable across probe rounds.
        let width = proposal.width ?? context.coordinator.lastMeasure?.width ?? 320
        guard width.isFinite, width > 0 else {
            return CGSize(width: max(width, 0), height: ComposerField.minHeight)
        }
        if let m = context.coordinator.lastMeasure, m.width == width, m.text == string {
            return CGSize(width: width, height: m.height)
        }
        // Fast path for the "lag toward the end of a long message" case: once the
        // draft is tall enough to hit maxHeight it scrolls internally, so the
        // height is CLAMPED to maxHeight regardless of how much more is typed.
        // Re-running the O(text) boundingRect on every keystroke of a long
        // message just to re-derive that same cap is the lag. When we were
        // already at the cap and the text only GREW, it's still capped -- skip
        // the measure. (NSString.length is O(1) on the text-storage-backed
        // string; deletion shrinks it and falls through to a real re-measure,
        // so a message can still shrink back below the cap correctly.)
        if let m = context.coordinator.lastMeasure, m.width == width,
           m.height >= ComposerField.maxHeight,
           (string as NSString).length >= (m.text as NSString).length {
            context.coordinator.lastMeasure = (string, width, m.height)
            return CGSize(width: width, height: m.height)
        }
        // Horizontal: containerInset (4) + lineFragmentPadding (5) per side.
        let textWidth = max(1, width - 2 * (4 + 5))
        let measT0 = CommandemExec.perfEnabled ? Date() : nil
        let rect = ((string.isEmpty ? " " : string) as NSString).boundingRect(
            with: NSSize(width: textWidth, height: .greatestFiniteMagnitude),
            options: [.usesLineFragmentOrigin, .usesFontLeading],
            attributes: [.font: font])
        if let measT0 {
            // Every SLOW-PATH (boundingRect over the whole draft) measure. Count
            // per keystroke = how many times SwiftUI re-lays-out the composer; a
            // burst here is the typing-layout cost.
            let us = Int(Date().timeIntervalSince(measT0) * 1_000_000)
            ComposerField.perfMeasures += 1
            CommandemExec.perfWrite("composer.sizeThatFits boundingRect #\(ComposerField.perfMeasures) \(us)us len=\((string as NSString).length)")
        }
        // Vertical: containerInset (5) per side; clamp to the legacy band.
        let height = min(max(ceil(rect.height) + 10, ComposerField.minHeight),
                         ComposerField.maxHeight)
        context.coordinator.lastMeasure = (string, width, height)
        return CGSize(width: width, height: height)
    }

    static let minHeight: CGFloat = 24
    static let maxHeight: CGFloat = 120
    // POLARIS_PERF slow-path measure counter (see sizeThatFits).
    nonisolated(unsafe) static var perfMeasures = 0

    func makeCoordinator() -> Coordinator { Coordinator(text: $text) }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var text: Binding<String>
        var slashCommands: [String] = []
        var agentMention: String = ""
        var agentMentions: [String] = []
        var mentionProject = ""
        var mentionDirectory: MentionDirectory = .shared
        var mentionInsideAdmiral = false
        var mentionFrequency: MentionFrequency = .shared
        // The open @ suggestion list. Selection + entries are plain memory;
        // the panel is only (re)shown when they change.
        private(set) var mentionState = MentionListState()
        private var mentionTokenRange = NSRange(location: NSNotFound, length: 0)
        private var dismissedTokenStart: Int?
        private let mentionPopup = MentionPopup()
        var mentionListIsOpen: Bool { mentionState.isOpen }
        private(set) var files: [String] = []
        private var loadedDir: String?
        private var wasInToken = false
        // The last value WE pushed into the binding. updateNSView compares
        // against it so our own debounced push doesn't echo back and clobber the
        // live field. See textDidChange for why the push is debounced.
        var lastPushed: String
        // The focusKey last acted on, so auto-focus fires once per change
        // (project switch), not on every updateNSView (which runs per render).
        var lastFocusKey: String?
        // Memoized (text, width) -> height for sizeThatFits (see above): the
        // layout engine probes the same width many times per pass.
        var lastMeasure: (text: String, width: CGFloat, height: CGFloat)?
        // ComposerFlushRegistry bookkeeping; see makeNSView/dismantleNSView.
        var registeredKey: String?
        var registrationToken: UUID?
        var onFlushPersist: (() -> Void)?
        var onManualClear: (() -> Void)?
        var allowsMirroredTransfer = false
        var mirrorScopeIsCoherent = true
        private var contextMenuRetired = false
        private var contextMenuOwner = ""
        private var syncItem: DispatchWorkItem?
        var hasPendingNativeSync: Bool { syncItem != nil }
        init(text: Binding<String>) {
            self.text = text
            self.lastPushed = text.wrappedValue
        }

        // flush pushes the field's current text into the binding SYNCHRONOUSLY,
        // cancelling any pending debounce. Called before send so a turn never
        // fires with a stale draft.
        func flush(_ tv: NSTextView) {
            syncItem?.cancel(); syncItem = nil
            lastPushed = tv.string
            // String equality treats canonically equivalent Unicode as equal;
            // transfer must retain the actual native draft bytes as inspected.
            if !text.wrappedValue.utf8.elementsEqual(tv.string.utf8) { text.wrappedValue = tv.string }
        }

        // No menu-time IO: these closures read only the current native host
        // and coordinator. The existing registry performs mirror preflight only
        // after selection; standalone editors use the same local flush routine.
        func refreshContextMenu(_ tv: ComposerTextView, scopeKey: String,
                                attachImage: (() -> Void)?, quickActions: (() -> Void)?,
                                discoverRecipes: (() -> Void)?) {
            guard !contextMenuRetired else { return }
            contextMenuOwner = scopeKey
            let scope = ComposerContextMenu.Scope(namespace: registeredKey,
                registration: registrationToken, owner: scopeKey)
            tv.configureContextMenu(scope: scope, attachImage: attachImage,
                quickActions: quickActions, discoverRecipes: discoverRecipes,
                admission: { [weak self, weak tv] in
                    guard let self, let tv, self.contextMenuScopeMatches(scope) else {
                        return "This composer is no longer active."
                    }
                    guard self.mirrorScopeIsCoherent else {
                        return "The draft belongs to a different composer scope."
                    }
                    guard tv.window != nil else { return "This composer is no longer mounted." }
                    guard tv.isEditable else { return "The composer is currently disabled." }
                    guard !tv.hasMarkedText() else { return "Finish text composition before using this action." }
                    return nil
                }, prepare: { [weak self, weak tv] in
                    guard let self, let tv, self.contextMenuScopeMatches(scope),
                          self.mirrorScopeIsCoherent, tv.window != nil,
                          tv.isEditable, !tv.hasMarkedText() else { return false }
                    if let namespace = scope.namespace {
                        guard ComposerFlushRegistry.flushIfMounted(namespace) else { return false }
                    } else {
                        self.flush(tv)
                        self.onFlushPersist?()
                    }
                    return self.contextMenuScopeMatches(scope) && self.mirrorScopeIsCoherent
                        && tv.window != nil && tv.isEditable && !tv.hasMarkedText()
                }, finishEdit: { [weak self, weak tv] in
                    guard let self, let tv, self.contextMenuScopeMatches(scope),
                          self.mirrorScopeIsCoherent, tv.window != nil,
                          tv.isEditable, !tv.hasMarkedText() else { return }
                    self.flush(tv)
                    self.onFlushPersist?()
                })
        }

        private func contextMenuScopeMatches(_ scope: ComposerContextMenu.Scope) -> Bool {
            !contextMenuRetired && registeredKey == scope.namespace
                && registrationToken == scope.registration && contextMenuOwner == scope.owner
        }

        func retireContextMenu(_ tv: ComposerTextView) {
            contextMenuRetired = true
            tv.retireContextMenu()
        }

        // Cache the project's git-tracked files (for @-mentions), loaded once
        // per working dir off the main thread.
        func reloadFiles(_ dir: String) {
            guard !dir.isEmpty, dir != loadedDir else { return }
            loadedDir = dir
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                let list = Coordinator.gitFiles(dir)
                DispatchQueue.main.async { self?.files = list }
            }
        }

        private static func gitFiles(_ dir: String) -> [String] {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            p.arguments = ["-C", dir, "ls-files"]
            let out = Pipe()
            p.standardOutput = out
            p.standardError = FileHandle.nullDevice
            do { try p.run() } catch { return [] }
            let data = out.fileHandleForReading.readDataToEndOfFile()
            p.waitUntilExit()
            return String(data: data, encoding: .utf8)?
                .split(separator: "\n").map(String.init) ?? []
        }

        func textDidChange(_ note: Notification) {
            guard let tv = note.object as? ComposerTextView else { return }
            if mirrorScopeIsCoherent, tv.string.isEmpty { onManualClear?() }
            let perfT0 = CommandemExec.perfEnabled ? Date() : nil
            defer {
                if let perfT0 {
                    let us = Int(Date().timeIntervalSince(perfT0) * 1_000_000)
                    // Per-keystroke main-thread handler cost (token detection +
                    // 2x string→NSString bridge). A burst of these = typing lag.
                    CommandemExec.perfWrite("composer.textDidChange \(us)us")
                }
            }
            // DECOUPLE typing from SwiftUI. NSTextView owns the text natively
            // while the user types; pushing to the @Binding on every keystroke
            // re-evaluated the WHOLE ChatPaneView body per character (the typing
            // lag -- "type prompt after prompt without ANY lag"). Debounce the
            // push so the pane re-renders at most a few times per second while
            // typing; send() flushes synchronously (below) so it's never stale.
            // draft-aware niceties (nudge / suggestions / send-button enable)
            // simply update on the same short delay.
            syncItem?.cancel()
            let item = DispatchWorkItem { [weak self, weak tv] in
                guard let self, let tv else { return }
                self.syncItem = nil
                self.lastPushed = tv.string
                self.text.wrappedValue = tv.string
            }
            syncItem = item
            // 450ms IDLE debounce (cancel-and-reschedule per keystroke): the
            // draft push -- and the whole-pane re-eval it triggers -- fires only
            // ~450ms AFTER you stop typing, so continuous AND natural
            // word-by-word typing does NOT churn SwiftUI or contend with
            // keystroke handling on the main thread. send() flushes
            // synchronously so it's never stale; the send-button enable simply
            // lags this beat (invisible).
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.45, execute: item)
            // Pop the completion list when the caret first ENTERS an @file or
            // /command token; NSTextView's session then live-filters as more
            // is typed, so we don't re-invoke complete() each keystroke (which
            // would close + reopen the panel and flicker). Deferred to the next
            // tick so it runs after the keystroke finishes (avoids re-entrancy
            // into the field editor, the same reason send() is deferred).
            let r = tv.rangeForUserCompletion
            let ns = tv.string as NSString
            var inToken = false
            if r.location != NSNotFound, r.length > 0, NSMaxRange(r) <= ns.length {
                let partial = ns.substring(with: r)
                // Only auto-pop the picker when the trigger begins a fresh word
                // (start-of-input or after whitespace), so an email (foo@bar) or
                // an inline '@' never hijacks into the file completer.
                let atBoundary = r.location == 0 || {
                    let c = ns.character(at: r.location - 1)
                    return c == 0x20 || c == 0x0A || c == 0x09
                }()
                if atBoundary {
                    // '@' opens only once at least one char follows it (r.length
                    // >= 2), so a bare '@' stays a literal '@' -- Return then
                    // sends, and you can type "@here" or an email without the
                    // file picker swallowing it; it appears the moment you start
                    // naming a file ("@sr"). '/' still opens on a bare line-start
                    // slash: that's the command menu, not a character people type.
                    if partial.hasPrefix("@") { inToken = r.length >= 2 }
                    else if partial.hasPrefix("/") { inToken = true }
                }
            }
            // The custom @ list (tab names + commands) takes the token when it
            // has anything to show; native file completion only runs otherwise,
            // so two panels never compete for one token.
            let mentionShown = updateMentionList(tv, token: r, in: ns)
            if inToken && !wasInToken && !mentionShown {
                DispatchQueue.main.async { tv.complete(nil) }
            }
            wasInToken = inToken || mentionShown
        }

        // MARK: @ suggestion list

        /// Recompute the list for the @ token under the caret. Pure memory:
        /// cached directory + counts, no process, no disk, no defaults write.
        /// Returns whether the custom list is showing.
        @discardableResult
        func updateMentionList(_ tv: NSTextView, token r: NSRange, in ns: NSString) -> Bool {
            guard !mentionProject.isEmpty, r.location != NSNotFound, r.length >= 1,
                  NSMaxRange(r) <= ns.length, ns.substring(with: r).hasPrefix("@"),
                  r.location == 0 || [0x20, 0x0A, 0x09].contains(ns.character(at: r.location - 1)),
                  tv.selectedRange().length == 0 else {
                hideMentionList(); return false
            }
            if dismissedTokenStart == r.location { hideMentionList(); return false }
            dismissedTokenStart = nil
            let query = ns.substring(with: NSRange(location: r.location + 1, length: r.length - 1))
            let leading = ns.substring(to: r.location).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            let all = mentionDirectory.allEntries(project: mentionProject, commander: agentMention,
                                                  agents: agentMentions, insideAdmiral: mentionInsideAdmiral)
            let ranked = MentionSuggestionRanker.rank(all, query: query,
                                                      counts: mentionFrequency.snapshot, leading: leading)
            if mentionState.entries.isEmpty { mentionDirectory.refreshIfStale(project: mentionProject) }
            guard !ranked.isEmpty else { hideMentionList(); return false }
            var next = MentionListState(entries: ranked, selected: nil)
            // A typed prefix preselects the top match (Return/Tab accept it);
            // a bare '@' selects nothing so Return still sends.
            if !query.isEmpty { next.selected = 0 }
            if let prev = mentionState.selected, mentionState.entries.indices.contains(prev),
               let keep = ranked.firstIndex(of: mentionState.entries[prev]) { next.selected = keep }
            if next != mentionState || !mentionPopup.isShown || mentionTokenRange != r {
                mentionState = next
                mentionTokenRange = r
                presentMentionList(tv)
            }
            return true
        }

        private func presentMentionList(_ tv: NSTextView) {
            mentionPopup.show(state: mentionState, anchor: tv, tokenRange: mentionTokenRange) { [weak self, weak tv] entry in
                guard let self, let tv else { return }
                self.acceptMention(entry, in: tv)
            }
        }

        func hideMentionList() {
            guard mentionState.isOpen || mentionPopup.isShown else { return }
            mentionState = MentionListState()
            mentionPopup.hide()
        }

        /// Only Tab / Return / click land here. Replaces the typed '@query'.
        func acceptMention(_ entry: MentionEntry, in tv: NSTextView) {
            let range = mentionTokenRange
            let ns = tv.string as NSString
            guard range.location != NSNotFound, NSMaxRange(range) <= ns.length else { hideMentionList(); return }
            hideMentionList()
            mentionFrequency.record(entry.handle)
            tv.insertText(entry.insertion, replacementRange: range)
        }

        func dismissMentionList() {
            dismissedTokenStart = mentionTokenRange.location
            hideMentionList()
        }

        /// Keys while the list is open. Returns true when consumed.
        private func handleMentionCommand(_ tv: NSTextView, _ sel: Selector) -> Bool {
            guard mentionState.isOpen else { return false }
            if sel == #selector(NSResponder.moveDown(_:)) {
                mentionState.moveDown(); presentMentionList(tv); return true
            }
            if sel == #selector(NSResponder.moveUp(_:)) {
                mentionState.moveUp(); presentMentionList(tv); return true
            }
            if sel == #selector(NSResponder.insertTab(_:)) {
                let i = mentionState.selected ?? 0
                acceptMention(mentionState.entries[i], in: tv); return true
            }
            if sel == #selector(NSResponder.insertNewline(_:)), let i = mentionState.selected,
               !Self.shouldInsertNewline(for: NSApp.currentEvent?.modifierFlags ?? []) {
                acceptMention(mentionState.entries[i], in: tv); return true
            }
            if sel == #selector(NSResponder.cancelOperation(_:)) {
                dismissMentionList(); return true
            }
            return false
        }

        func textViewDidChangeSelection(_ notification: Notification) {
            guard mentionState.isOpen, let tv = notification.object as? NSTextView else { return }
            // Caret left the @ token (click elsewhere, arrow keys): retire the
            // list. Compared against the live token so typing never flickers it.
            let live = tv.rangeForUserCompletion
            if tv.selectedRange().length != 0 || live.location != mentionTokenRange.location {
                hideMentionList()
            }
        }

        // Supply the completion candidates for the active @/​/ token. Returning
        // [] for anything else suppresses NSTextView's default dictionary
        // completions in the composer.
        func textView(_ tv: NSTextView, completions words: [String],
                      forPartialWordRange charRange: NSRange,
                      indexOfSelectedItem index: UnsafeMutablePointer<Int>?) -> [String] {
            let ns = tv.string as NSString
            guard charRange.location != NSNotFound, NSMaxRange(charRange) <= ns.length else { return [] }
            let partial = ns.substring(with: charRange)
            if partial.hasPrefix("@") {
                // Fuzzy-rank (fzf-style) so "usrhlp" finds "user_helpers.swift"
                // and the closest match sorts first -- not a raw substring list.
                let q = String(partial.dropFirst())
                var out: [String] = []
                // The super-agent summon candidate ("@Commander"), FIRST and
                // only for the leading token: CommanderSummon.parse routes a
                // summon only at the very start of the message, so offering it
                // mid-text would complete something the submit path treats as
                // plain text. Candidate keeps the '@' (unlike file candidates,
                // which replace the token with a bare path) and carries a
                // trailing space so accepting it yields "@Commander <task>"
                // directly -- parse requires a separator after the name, and
                // "@Commanderstatus" would silently NOT summon.
                let prefix = ns.substring(to: charRange.location)
                if prefix.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    out += MentionRoute.completions(query: q, commander: agentMention,
                                                    knownAgents: agentMentions)
                }
                out.append(contentsOf: Fuzzy.rank(q, files, limit: 25))
                return out
            }
            if partial.hasPrefix("/") {
                let q = String(partial.dropFirst()).lowercased()
                // Rank prefix matches ("/co" -> "/compact") ahead of mid-string
                // matches ("/mcp__co…"), alphabetical within each group, so the
                // command the user is spelling out surfaces first. Empty query
                // is a plain sorted list.
                let matched = slashCommands.filter { q.isEmpty || $0.lowercased().contains(q) }
                let ranked = matched.sorted { a, b in
                    let ap = a.lowercased().hasPrefix(q), bp = b.lowercased().hasPrefix(q)
                    if ap != bp { return ap }
                    return a.localizedCaseInsensitiveCompare(b) == .orderedAscending
                }
                return ranked.prefix(25).map { "/\($0)" }
            }
            return []
        }

        // Return sends; Shift/Option+Return inserts a newline.
        // The caret is on the first display LINE (no newline precedes it) -- the
        // gate for Up entering the history ring, so Up still moves the caret
        // between lines of a multi-line draft.
        private func caretOnFirstLine(_ tv: NSTextView) -> Bool {
            let sel = tv.selectedRange()
            guard sel.location != NSNotFound else { return true }
            let ns = tv.string as NSString
            guard sel.location <= ns.length else { return true }
            return ns.range(of: "\n", options: [],
                            range: NSRange(location: 0, length: sel.location)).location == NSNotFound
        }

        /// Keep the Return contract independently testable. Every composer
        /// state, including the held-burst merge preview, routes through this
        /// coordinator: plain Return submits, while Shift/Option+Return keeps
        /// editing by inserting a newline.
        static func shouldInsertNewline(for modifiers: NSEvent.ModifierFlags) -> Bool {
            modifiers.contains(.shift) || modifiers.contains(.option)
        }

        func textView(_ tv: NSTextView, doCommandBy sel: Selector) -> Bool {
            // History ring (shell/Cursor idiom). Up walks BACK through prior
            // user messages, Down walks FORWARD, Escape restores the draft.
            // Consumption is decided SYNCHRONOUSLY (caret position + isRecalling)
            // so multi-line caret navigation is never stolen; the hooks mutate
            // SwiftUI state, so they fire DEFERRED (like send) to avoid
            // re-entrancy while the field editor is mid-keystroke. Up ENTERS the
            // ring from the first line (or continues it while cycling); Down and
            // Escape only act WHILE cycling (else the caret moves / Escape is
            // free).
            let ctv = tv as? ComposerTextView
            if handleMentionCommand(tv, sel) { return true }
            if sel == #selector(NSResponder.moveUp(_:)) {
                if (ctv?.isRecalling == true || caretOnFirstLine(tv)), ctv?.onRecall != nil {
                    Task { @MainActor in _ = ctv?.onRecall?() }
                    return true
                }
                return false
            }
            if sel == #selector(NSResponder.moveDown(_:)) {
                if ctv?.isRecalling == true, ctv?.onRecallForward != nil {
                    Task { @MainActor in _ = ctv?.onRecallForward?() }
                    return true
                }
                return false
            }
            if sel == #selector(NSResponder.cancelOperation(_:)) {
                if ctv?.isRecalling == true, ctv?.onRecallCancel != nil {
                    Task { @MainActor in _ = ctv?.onRecallCancel?() }
                    return true
                }
                return false
            }
            guard sel == #selector(NSResponder.insertNewline(_:)) else { return false }
            let mods = NSApp.currentEvent?.modifierFlags ?? []
            if Self.shouldInsertNewline(for: mods) {
                tv.insertNewlineIgnoringFieldEditor(nil)
                return true
            }
            // Flush the debounced draft SYNCHRONOUSLY first so send() never
            // fires with a stale draft (the binding push is otherwise debounced;
            // see textDidChange).
            flush(tv)
            // Defer to the next runloop tick: running send() here would
            // mutate SwiftUI state (and rebuild this view) WHILE the text
            // view is still processing the keystroke -- a re-entrancy that
            // can crash. Async lets the event finish first.
            let send = (tv as? ComposerTextView)?.onSend
            Task { @MainActor in send?() }
            return true
        }
    }
}

// ComposerTextView adds a placeholder + a send hook to NSTextView, and routes
// @file / line-start-/command tokens through native completion.
final class ComposerTextView: NSTextView {
    var onFocusChange: ((Bool) -> Void)?
    /// See ComposerPaste: an image on the pasteboard attaches instead of pasting.
    var onPasteAttachments: ((NSPasteboard) -> Bool)?
    /// Trace only: the chat namespace this composer belongs to.
    var traceNamespace: String = ""
    /// Test seam: the pasteboard Cmd-V reads. Production reads the general one.
    var pasteboardSource: () -> NSPasteboard = { .general }

    /// Trace only, no behavior: window class and level answer docked (the main window) versus popped out.
    private var windowTraceKind: String {
        guard let window else { return "none" }
        return "\(String(describing: type(of: window))):main=\(window.isMainWindow):panel=\(window is NSPanel):level=\(window.level.rawValue)"
    }

    private func attachmentTrace(_ board: NSPasteboard, operation: String, handled: Bool, lengthBefore: Int? = nil, lengthAfter: Int? = nil) {
        // Metadata only: never record image bytes, text, paths, or file names.
        let types = board.types ?? []
        let promise = board.canReadObject(forClasses: [NSFilePromiseReceiver.self], options: nil)
        ChatTrace.note("COMPOSER-ATTACH operation=\(operation) hook=\(onPasteAttachments != nil) handled=\(handled) promise=\(promise) png=\(types.contains(.png)) tiff=\(types.contains(.tiff)) file_url=\(types.contains(.fileURL)) text=\(types.contains(.string)) namespace=\(traceNamespace.debugDescription) window=\(windowTraceKind) len_before=\(lengthBefore.map(String.init) ?? "-") len_after=\(lengthAfter.map(String.init) ?? "-")")
    }

    /// True when the pasteboard was an image and the attachment hook took it.
    private func attachPaste(operation: String) -> Bool {
        let board = pasteboardSource()
        let handled = onPasteAttachments?(board) ?? false
        attachmentTrace(board, operation: operation, handled: handled)
        // An image beside meaningful text attaches the image and pastes the text too.
        if handled, let text = ComposerPaste.companionText(board) {
            insertText(text, replacementRange: selectedRange())
        }
        return handled
    }

    override func paste(_ sender: Any?) {
        if attachPaste(operation: "paste") { return }
        let before = string.utf16.count
        super.paste(sender)
        attachmentTrace(pasteboardSource(), operation: "paste-text", handled: false, lengthBefore: before, lengthAfter: string.utf16.count)
    }

    /// Plain-text Paste and Paste and Match Style. A non-rich text view can
    /// send this instead of paste:, which used to insert nothing for image data.
    override func pasteAsPlainText(_ sender: Any?) {
        if attachPaste(operation: "paste-plain") { return }
        super.pasteAsPlainText(sender)
    }

    // NSTextView is the native drag destination inside the hosted SwiftUI
    // composer. Its plain-text reader does not deliver images to onDrop.
    private func acceptsAttachmentDrop(_ sender: NSDraggingInfo) -> Bool {
        isEditable && onPasteAttachments != nil && ComposerPaste.hasAttachment(sender.draggingPasteboard)
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        acceptsAttachmentDrop(sender) ? .copy : super.draggingEntered(sender)
    }

    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation {
        acceptsAttachmentDrop(sender) ? .copy : super.draggingUpdated(sender)
    }

    override func prepareForDragOperation(_ sender: NSDraggingInfo) -> Bool {
        acceptsAttachmentDrop(sender) || super.prepareForDragOperation(sender)
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        if acceptsAttachmentDrop(sender) {
            let handled = onPasteAttachments?(sender.draggingPasteboard) ?? false
            attachmentTrace(sender.draggingPasteboard, operation: "drop", handled: handled)
            if handled { return true }
        }
        return super.performDragOperation(sender)
    }

    /// Edit > Paste (and so Cmd-V) is enabled for an attachable image even though
    /// this plain-text view reads no image type. Without this the menu item is
    /// disabled for an image-only pasteboard and AppKit swallows Cmd-V before
    /// `paste` runs (Mission m-85506ede).
    override func validateUserInterfaceItem(_ item: NSValidatedUserInterfaceItem) -> Bool {
        let pasteAction = item.action == #selector(NSText.paste(_:))
            || item.action == #selector(NSTextView.pasteAsPlainText(_:))
        if pasteAction, onPasteAttachments != nil,
           ComposerPaste.hasAttachment(pasteboardSource()) { return true }
        return super.validateUserInterfaceItem(item)
    }
    private var focusRevision: UInt64 = 0
    private var lastPublishedFocus: Bool?

    private func scheduleFocusPublication() {
        focusRevision &+= 1
        let revision = focusRevision
        DispatchQueue.main.async { [weak self] in
            guard let self, self.focusRevision == revision,
                  let callback = self.onFocusChange else { return }
            let focused = self.window?.firstResponder === self
            guard self.lastPublishedFocus != focused else { return }
            self.lastPublishedFocus = focused
            callback(focused)
        }
    }

    func invalidateFocusPublication() {
        focusRevision &+= 1
        onFocusChange = nil
        lastPublishedFocus = nil
    }

    override func becomeFirstResponder() -> Bool {
        let accepted = super.becomeFirstResponder()
        if accepted { scheduleFocusPublication() }
        return accepted
    }

    override func resignFirstResponder() -> Bool {
        let accepted = super.resignFirstResponder()
        if accepted { onResignMentions?() }
        if accepted { scheduleFocusPublication() }
        return accepted
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        scheduleFocusPublication()
    }

    private var composerMenuScope: ComposerContextMenu.Scope?
    private var composerMenuRevision: UInt64 = 0
    private var composerMenuRetired = false
    private var composerMenuAdmission: (() -> String?)?
    private var composerMenuPrepare: (() -> Bool)?
    private var composerMenuFinishEdit: (() -> Void)?
    private var menuAttachImage: (() -> Void)?
    private var menuQuickActions: (() -> Void)?
    private var menuDiscoverRecipes: (() -> Void)?

    // Preserve adapter handler ownership: NSMenuItem.target is weak, and the
    // shared adapter retains its target in representedObject. The marker owns
    // that previous object while letting a reused native menu remove only ours.
    private final class ComposerMenuOwnership {
        let previous: Any?
        init(_ previous: Any?) { self.previous = previous }
    }

    func configureContextMenu(scope: ComposerContextMenu.Scope,
                              attachImage: (() -> Void)?, quickActions: (() -> Void)?,
                              discoverRecipes: (() -> Void)?,
                              admission: @escaping () -> String?, prepare: @escaping () -> Bool,
                              finishEdit: @escaping () -> Void) {
        guard !composerMenuRetired else { return }
        if composerMenuScope != scope { composerMenuRevision &+= 1 }
        composerMenuScope = scope
        menuAttachImage = attachImage
        menuQuickActions = quickActions
        menuDiscoverRecipes = discoverRecipes
        composerMenuAdmission = admission
        composerMenuPrepare = prepare
        composerMenuFinishEdit = finishEdit
    }

    func retireContextMenu() {
        composerMenuRetired = true
        composerMenuRevision &+= 1
        composerMenuAdmission = nil
        composerMenuPrepare = nil
        composerMenuFinishEdit = nil
        menuAttachImage = nil
        menuQuickActions = nil
        menuDiscoverRecipes = nil
    }

    private var composerMenuSnapshot: ComposerContextMenu.Snapshot {
        let reason: String?
        if composerMenuRetired || composerMenuAdmission == nil {
            reason = "This composer is no longer active."
        } else {
            reason = composerMenuAdmission?()
        }
        return .init(unavailableReason: reason, hasText: !string.isEmpty, isRecalling: isRecalling,
                     canAttachImage: menuAttachImage != nil, canOpenQuickActions: menuQuickActions != nil,
                     canDiscoverRecipes: menuDiscoverRecipes != nil,
                     canRecallPrevious: onRecall != nil, canRecallNext: onRecallForward != nil,
                     canCancelRecall: onRecallCancel != nil)
    }

    #if DEBUG
    /// Bounded test instrument: native superclass path on the actual mounted
    /// composer. Never used by a product action or shipped in Release.
    func nativeMenuForContextMenuDiagnostic(_ event: NSEvent) -> NSMenu? {
        super.menu(for: event)
    }
    #endif

    override func menu(for event: NSEvent) -> NSMenu? {
        let native = super.menu(for: event) ?? NSMenu()
        for item in native.items where item.representedObject is ComposerMenuOwnership {
            native.removeItem(item)
        }
        let revision = composerMenuRevision
        var entries = ComposerContextMenu.entries(snapshot: composerMenuSnapshot) { [weak self] action in
            guard let self, self.composerMenuRevision == revision else { return }
            _ = self.performContextMenuAction(action)
        }
        // Some macOS native menus already provide this responder command.
        // Preserve that row rather than showing the same operation twice.
        if nativeContainsPlainPaste(native) {
            entries.removeAll { entry in
                if case .action(let descriptor) = entry { return descriptor.id == .pastePlainText }
                return false
            }
        }
        while let first = entries.first, case .separator = first { entries.removeFirst() }
        let nativeCount = native.items.count
        if nativeCount > 0, native.items.last?.isSeparatorItem != true { native.addItem(.separator()) }
        ContextMenuPresentation.append(entries, to: native)
        for item in native.items.dropFirst(nativeCount) {
            item.representedObject = ComposerMenuOwnership(item.representedObject)
        }
        return native
    }

    private func nativeContainsPlainPaste(_ menu: NSMenu) -> Bool {
        menu.items.contains { item in
            item.action == #selector(NSTextView.pasteAsPlainText(_:))
                || item.submenu.map(nativeContainsPlainPaste) == true
        }
    }

    @discardableResult
    func performContextMenuAction(_ action: ComposerContextMenu.Action) -> Bool {
        guard !composerMenuRetired, composerMenuAdmission?() == nil,
              composerMenuPrepare != nil else { return false }
        let admitted = ComposerContextMenu.entries(snapshot: composerMenuSnapshot, dispatch: { _ in }).contains { entry in
            if case .action(let descriptor) = entry { return descriptor.id == action && descriptor.isEnabled }
            return false
        }
        guard admitted, composerMenuPrepare?() == true else { return false }
        switch action {
        case .pastePlainText:
            pasteAsPlainText(nil)
            composerMenuFinishEdit?()
        case .attachImage: menuAttachImage?()
        case .quickActions: menuQuickActions?()
        case .discoverRecipes: menuDiscoverRecipes?()
        case .recallPrevious: onRecall?()
        case .recallNext: onRecallForward?()
        case .cancelRecall: onRecallCancel?()
        case .clearDraftText:
            // insertText uses native undo and textDidChange, which owns the
            // canonical manual-clear hook. The full range is UTF-16, not
            // grapheme count. Attachment state is never read or mutated here.
            breakUndoCoalescing()
            insertText("", replacementRange: NSRange(location: 0, length: (string as NSString).length))
            undoManager?.setActionName("Clear Draft Text")
            composerMenuFinishEdit?()
        }
        return true
    }

    var onSend: (() -> Void)?
    var onResignMentions: (() -> Void)?
    var onRecall: (() -> Void)?
    var onRecallForward: (() -> Void)?
    var onRecallCancel: (() -> Void)?
    var isRecalling = false
    var placeholderString = "" { didSet { needsDisplay = true } }

    // The range NSTextView completes. Default is the current alphanumeric
    // word; we extend it to an @file token (kept whole through slashes + dots,
    // stopping only at whitespace) or a line-start /command token.
    override var rangeForUserCompletion: NSRange {
        let ns = string as NSString
        let sel = selectedRange()
        guard sel.length == 0, sel.location != NSNotFound, sel.location <= ns.length else {
            return super.rangeForUserCompletion
        }
        let caret = sel.location
        var i = caret
        while i > 0 {
            let c = ns.character(at: i - 1)
            if c == 0x20 || c == 0x0A || c == 0x09 { return super.rangeForUserCompletion } // whitespace
            if c == 0x40 { return NSRange(location: i - 1, length: caret - (i - 1)) }       // '@'
            if c == 0x2F {                                                                   // '/'
                let lineStart = (i - 1 == 0) || ns.character(at: i - 2) == 0x0A
                return lineStart ? NSRange(location: i - 1, length: caret - (i - 1))
                                 : super.rangeForUserCompletion
            }
            i -= 1
        }
        return super.rangeForUserCompletion
    }

    /// A completion rewrites the user's text only on an EXPLICIT accept (Tab or
    /// Return in the list). AppKit also calls insertCompletion with isFinal ==
    /// false to PREVIEW the highlighted row inline (the typed "@g" became
    /// "@gemini " while the user was still typing a longer handle), and with
    /// isFinal == true for a cancel (Escape) or a keystroke that dismisses the
    /// list. None of those may touch the text.
    static func shouldApplyCompletion(movement: Int, isFinal: Bool) -> Bool {
        isFinal && (movement == NSReturnTextMovement || movement == NSTabTextMovement)
    }

    override func insertCompletion(_ word: String, forPartialWordRange charRange: NSRange,
                                   movement: Int, isFinal flag: Bool) {
        guard Self.shouldApplyCompletion(movement: movement, isFinal: flag) else { return }
        super.insertCompletion(word, forPartialWordRange: charRange, movement: movement, isFinal: flag)
    }

    override func draw(_ rect: NSRect) {
        super.draw(rect)
        guard string.isEmpty, !placeholderString.isEmpty else { return }
        let attrs: [NSAttributedString.Key: Any] = [
            .foregroundColor: NSColor.placeholderTextColor,
            .font: font ?? .systemFont(ofSize: NSFont.systemFontSize),
        ]
        placeholderString.draw(at: NSPoint(x: 8, y: 5), withAttributes: attrs)
    }
}
