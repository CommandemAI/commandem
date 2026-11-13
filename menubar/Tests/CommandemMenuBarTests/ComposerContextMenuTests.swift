import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// No menu popup, posted input, owner clipboard, panel, query or provider call.
/// Native controls construct a real menu and invoke only inert callbacks or
/// reversible native text edits in non-key/non-main private fixture windows.
@MainActor
final class ComposerContextMenuTests: XCTestCase {
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: rect.size)
        }
    }

    @MainActor private final class Probe {
        var draft = "committed draft"
        var saved = "committed draft"
        var recalled: [String] = []
        var quick: [String] = []
        var attached = 0
        var discovered = 0
        var next = 0
        var cancelled = 0
        var manualClears = 0
        var sends = 0
        var persists = 0
        let chat = CommandemChat()
        var binding: Binding<String> { Binding(get: { self.draft }, set: { self.draft = $0 }) }
        var operationCount: Int {
            recalled.count + quick.count + attached + discovered + next + cancelled + manualClears + sends
        }
        func persist() { saved = draft; persists += 1 }
    }

    private struct Fixture {
        let host: NSHostingView<ComposerField>
        let window: FixtureWindow
        let editor: ComposerTextView
        let coordinator: ComposerField.Coordinator
        let probe: Probe
        let namespace: String
        func close() {
            if let scroll = editor.enclosingScrollView {
                ComposerField.dismantleNSView(scroll, coordinator: coordinator)
            }
            window.orderOut(nil); window.contentView = nil; window.close()
        }
    }

    private var suiteName = ""
    private var defaults: UserDefaults?
    private var priorDefaults: UserDefaults?

    override func setUp() {
        super.setUp()
        suiteName = "composer-context-tests-" + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suiteName)
        priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = priorDefaults
        defaults?.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    private func field(_ probe: Probe, namespace: String, scope: String = "owner-one",
                       enabled: Bool = true, quickVersion: String = "first", recalling: Bool = false) -> ComposerField {
        ComposerField(text: probe.binding, placeholder: "Synthetic composer", isEnabled: enabled,
            onSend: { probe.sends += 1 },
            onManualClear: {
                probe.manualClears += 1
                probe.chat.abandonSuggestionOnManualDraftClear()
            },
            onRecall: { probe.recalled.append(probe.draft) },
            onRecallForward: { probe.next += 1 }, onRecallCancel: { probe.cancelled += 1 },
            isRecalling: recalling, flushKey: namespace, allowsMirroredTransfer: true,
            onFlushPersist: { probe.persist() }, contextMenuScopeKey: scope,
            onAttachImage: { probe.attached += 1 }, onOpenQuickActions: { probe.quick.append(quickVersion) },
            onDiscoverRecipes: { probe.discovered += 1 })
    }

    private func editor(in view: NSView) -> ComposerTextView? {
        if let result = view as? ComposerTextView { return result }
        return view.subviews.lazy.compactMap { self.editor(in: $0) }.first
    }

    private func mount(_ suppliedProbe: Probe? = nil, enabled: Bool = true, recalling: Bool = false) throws -> Fixture {
        let probe = suppliedProbe ?? Probe()
        _ = NSApplication.shared
        let namespace = "composer-context-synthetic-" + UUID().uuidString
        let host = NSHostingView(rootView: field(probe, namespace: namespace, enabled: enabled, recalling: recalling))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 120)
        let window = FixtureWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host; window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        let editor = try XCTUnwrap(editor(in: host))
        let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
        XCTAssertFalse(window.isKeyWindow || window.isMainWindow)
        return Fixture(host: host, window: window, editor: editor, coordinator: coordinator, probe: probe, namespace: namespace)
    }

    private func menu(_ fixture: Fixture, at point: NSPoint = NSPoint(x: 5, y: 5)) throws -> NSMenu {
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: fixture.editor.convert(point, to: nil), modifierFlags: [], timestamp: 0,
            windowNumber: fixture.window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        return try XCTUnwrap(fixture.editor.menu(for: event))
    }

    private func item(_ action: ComposerContextMenu.Action, in menu: NSMenu) throws -> NSMenuItem {
        try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == action.menuIdentifier })
    }

    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }

    private func actions(_ entries: [ContextMenuEntry<ComposerContextMenu.Action>])
        -> [ContextMenuAction<ComposerContextMenu.Action>] {
        entries.compactMap { if case .action(let action) = $0 { return action }; return nil }
    }

    func testFactoryUsesOnlySupportedCallbacksWithDisabledRecallAndEmptyDraftOpposites() throws {
        var dispatched: [ComposerContextMenu.Action] = []
        let unsupported = ComposerContextMenu.Snapshot(unavailableReason: nil, hasText: false, isRecalling: false,
            canAttachImage: false, canOpenQuickActions: false, canDiscoverRecipes: false,
            canRecallPrevious: false, canRecallNext: false, canCancelRecall: false)
        let minimal = actions(ComposerContextMenu.entries(snapshot: unsupported) { dispatched.append($0) })
        XCTAssertEqual(minimal.map(\.id), [.pastePlainText, .clearDraftText])
        XCTAssertEqual(minimal.last?.disabledReason, "The draft text is already empty.")
        minimal.last?.perform()
        XCTAssertEqual(dispatched, [])
        var supported = unsupported
        supported.hasText = true; supported.canAttachImage = true; supported.canOpenQuickActions = true
        supported.canDiscoverRecipes = true; supported.canRecallPrevious = true
        supported.canRecallNext = true; supported.canCancelRecall = true
        let all = actions(ComposerContextMenu.entries(snapshot: supported) { dispatched.append($0) })
        XCTAssertEqual(all.map(\.id), ComposerContextMenu.Action.allCases)
        XCTAssertEqual(all.first { $0.id == .recallNext }?.disabledReason, "Draft recall is not active.")
        XCTAssertEqual(all.first { $0.id == .cancelRecall }?.isEnabled, false)
        XCTAssertTrue(all.first { $0.id == .recallPrevious }?.isEnabled == true)
        supported.isRecalling = true
        let recalling = actions(ComposerContextMenu.entries(snapshot: supported) { dispatched.append($0) })
        XCTAssertTrue(recalling.allSatisfy(\.isEnabled))
        supported.unavailableReason = "Synthetic scope unavailable"
        let blocked = actions(ComposerContextMenu.entries(snapshot: supported) { dispatched.append($0) })
        XCTAssertTrue(blocked.allSatisfy { $0.disabledReason == "Synthetic scope unavailable" })
        blocked.forEach { $0.perform() }
        XCTAssertEqual(dispatched, [])
        try XCTUnwrap(recalling.first { $0.id == .quickActions }).perform()
        XCTAssertEqual(dispatched, [.quickActions], "enabled opposite proves callback delivery")
        XCTAssertFalse(ComposerContextMenu.Action.allCases.map(\.rawValue).contains("send"))
        XCTAssertFalse(ComposerContextMenu.Action.allCases.map(\.rawValue).contains("rewind"))
    }

    func testActualNativeMenuKeepsCopyPasteSelectionAndDraftWithoutConstructionEffects() throws {
        let f = try mount(); defer { f.close() }
        let selected = (f.editor.string as NSString).range(of: "draft")
        f.editor.setSelectedRange(selected)
        let before = f.editor.string
        // In the matched synthetic native-super/override control, (5,5)
        // selected "committed"; an interior "draft" glyph preserved "draft".
        // Reuse that measured interior target for selection preservation.
        let layout = try XCTUnwrap(f.editor.layoutManager)
        let container = try XCTUnwrap(f.editor.textContainer)
        layout.ensureLayout(for: container)
        let glyph = layout.glyphRange(forCharacterRange: NSRange(location: selected.location + 1, length: 1),
                                      actualCharacterRange: nil)
        let glyphRect = layout.boundingRect(forGlyphRange: glyph, in: container)
        let point = NSPoint(x: glyphRect.midX + f.editor.textContainerOrigin.x,
                            y: glyphRect.midY + f.editor.textContainerOrigin.y)
        guard NSLocationInRange(f.editor.characterIndexForInsertion(at: point), selected) else {
            XCTFail("INSTRUMENT_INVALID: selection-preservation click did not land in selected glyphs")
            return
        }
        let native = try menu(f, at: point)
        XCTAssertTrue(native.items.contains { $0.action == #selector(NSText.copy(_:)) })
        XCTAssertTrue(native.items.contains { $0.action == #selector(NSText.paste(_:)) })
        XCTAssertEqual(f.editor.string, before)
        XCTAssertEqual(f.editor.selectedRange(), selected)
        XCTAssertEqual(f.probe.operationCount, 0)
        XCTAssertEqual(f.probe.persists, 0)
        let second = try menu(f, at: point)
        XCTAssertEqual(f.editor.selectedRange(), selected)
        for action in ComposerContextMenu.Action.allCases {
            XCTAssertLessThanOrEqual(second.items.filter { $0.identifier?.rawValue == action.menuIdentifier }.count, 1,
                                     "reused native menu cannot accumulate our owned rows")
        }
        XCTAssertEqual(f.probe.operationCount, 0)
    }

    func testRecallFlushesFreshNativeUnicodeBeforeExistingCallbackWithoutSending() throws {
        let f = try mount(); defer { f.close() }
        let fresh = "native e\u{301} 🧭\nsecond line"
        f.editor.insertText(fresh, replacementRange: NSRange(location: 0, length: (f.editor.string as NSString).length))
        XCTAssertTrue(f.coordinator.hasPendingNativeSync)
        XCTAssertNotEqual(Array(f.probe.draft.utf8), Array(fresh.utf8))
        let native = try menu(f)
        try invoke(item(.recallPrevious, in: native))
        XCTAssertEqual(f.probe.recalled.count, 1)
        XCTAssertEqual(Array(try XCTUnwrap(f.probe.recalled.first).utf8), Array(fresh.utf8))
        XCTAssertEqual(Array(f.probe.saved.utf8), Array(fresh.utf8))
        XCTAssertFalse(f.coordinator.hasPendingNativeSync)
        XCTAssertEqual(f.probe.sends, 0)
    }

    func testClearTextUsesNativeUndoCanonicalManualClearAndPersistenceWithoutTouchingAttachments() throws {
        let probe = Probe()
        probe.draft = "Unicode e\u{301} 🧭\nkept attachments"
        probe.chat.pendingImages = ["synthetic-image-one", "synthetic-image-two"]
        let f = try mount(probe); defer { f.close() }
        let before = f.editor.string
        let images = probe.chat.pendingImages
        try invoke(item(.clearDraftText, in: menu(f)))
        XCTAssertEqual(f.editor.string, "")
        XCTAssertEqual(probe.draft, "")
        XCTAssertEqual(probe.saved, "")
        XCTAssertEqual(probe.manualClears, 1)
        XCTAssertEqual(probe.chat.pendingImages, images)
        XCTAssertEqual(probe.sends, 0)
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        let undo = try XCTUnwrap(f.editor.undoManager)
        XCTAssertTrue(undo.canUndo)
        undo.undo()
        XCTAssertEqual(Array(f.editor.string.utf8), Array(before.utf8))
        XCTAssertEqual(probe.chat.pendingImages, images)
        XCTAssertEqual(probe.sends, 0)
    }

    func testDisabledAndMarkedEditorsRefuseAppActionWhileEnabledOppositeRuns() throws {
        let disabled = try mount(enabled: false); defer { disabled.close() }
        let blocked = try item(.quickActions, in: menu(disabled))
        XCTAssertFalse(blocked.isEnabled)
        XCTAssertEqual(blocked.toolTip, "The composer is currently disabled.")
        XCTAssertFalse(disabled.editor.performContextMenuAction(.quickActions))
        XCTAssertEqual(disabled.probe.operationCount, 0)
        let marked = try mount(); defer { marked.close() }
        marked.editor.setMarkedText("composing", selectedRange: NSRange(location: 9, length: 0),
            replacementRange: NSRange(location: 0, length: (marked.editor.string as NSString).length))
        XCTAssertTrue(marked.editor.hasMarkedText(), "treatment must reach native IME state")
        XCTAssertFalse(marked.editor.performContextMenuAction(.quickActions))
        XCTAssertEqual(marked.probe.quick, [])
        marked.editor.unmarkText()
        XCTAssertFalse(marked.editor.hasMarkedText())
        XCTAssertTrue(marked.editor.performContextMenuAction(.quickActions))
        XCTAssertEqual(marked.probe.quick, ["first"])
    }

    func testSameScopeCallbackRefreshUsesLatestRouteButRetainedOldScopeMenuRefuses() throws {
        let f = try mount(); defer { f.close() }
        let retained = try item(.quickActions, in: menu(f))
        f.host.rootView = field(f.probe, namespace: f.namespace, quickVersion: "refreshed")
        f.host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertTrue(editor(in: f.host) === f.editor)
        try invoke(retained)
        XCTAssertEqual(f.probe.quick, ["refreshed"], "same text/scope must refresh canonical callbacks")
        f.host.rootView = field(f.probe, namespace: f.namespace, scope: "owner-two", quickVersion: "new-owner")
        f.host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        try invoke(retained)
        XCTAssertEqual(f.probe.quick, ["refreshed"], "retained menu must not navigate a different owner scope")
        try invoke(item(.quickActions, in: menu(f)))
        XCTAssertEqual(f.probe.quick, ["refreshed", "new-owner"])
    }

    func testDirtyNamespaceReuseRefusesThroughActualCoordinatorCoherenceGuard() throws {
        let f = try mount(); defer { f.close() }
        f.editor.insertText("unpublished native draft", replacementRange: NSRange(location: 0, length: (f.editor.string as NSString).length))
        XCTAssertTrue(f.coordinator.hasPendingNativeSync)
        f.host.rootView = field(f.probe, namespace: f.namespace + "-other", scope: "owner-two")
        f.host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertTrue(editor(in: f.host) === f.editor)
        XCTAssertFalse(f.coordinator.mirrorScopeIsCoherent, "actual dirty reuse must deliver the production guard")
        XCTAssertFalse(f.editor.performContextMenuAction(.quickActions))
        XCTAssertEqual(f.probe.quick, [])
        XCTAssertEqual(f.editor.string, "unpublished native draft")
    }

    func testDismantleRetiresRetainedMenuCallbacksEvenWhileOldEditorIsStillAttached() throws {
        let f = try mount(); defer { f.close() }
        let retained = try item(.quickActions, in: menu(f))
        let scroll = try XCTUnwrap(f.editor.enclosingScrollView)
        ComposerField.dismantleNSView(scroll, coordinator: f.coordinator)
        XCTAssertNotNil(f.editor.window, "retirement must be the guard, not an absent-window shortcut")
        try invoke(retained)
        XCTAssertFalse(f.editor.performContextMenuAction(.quickActions))
        XCTAssertEqual(f.probe.operationCount, 0)
        XCTAssertEqual(f.probe.persists, 0)
    }
}
