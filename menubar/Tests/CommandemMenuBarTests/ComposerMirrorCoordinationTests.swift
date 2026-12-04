import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Bounded Mission 667 follow-up. Acceptance criteria were written first in
/// menubar/ComposerMirrorCoordinationCriteria.md. These controls exercise the
/// production registry and mounted ComposerField/ChatPaneView seams, without
/// physical drag input or a provider process. Unknown or different drafts keep
/// the accepted conservative refusal; matching ordinary drafts need no winner.
@MainActor
final class ComposerMirrorCoordinationTests: XCTestCase {
    // ISOLATION: PrivacyModePrefs (defaults-injectable, but armed here since
    // the test never passes it explicitly) and ChatTabStore/ChatRegistry
    // (no injectable parameter at all) -- routed through TestPrefsOverride
    // into a per-test isolated suite instead of racing other `swift test`
    // processes on the real, shared UserDefaults.standard domain.
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-composer-mirror-coordination-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ComposerFlushRegistry.resetForTesting()
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ComposerFlushRegistry.resetForTesting()
        ChatTabStore.resetForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    @MainActor
    private final class DraftProbe {
        var draft = "last committed"
        var saved = "last committed"
        var writes = 0
        var persists = 0
        var pendingSave: Task<Void, Never>?

        var binding: Binding<String> {
            Binding(get: { self.draft }, set: { self.draft = $0; self.writes += 1 })
        }

        func queueStalePersistence() {
            let stale = draft
            pendingSave = Task {
                // STAYS: this models the stale delayed save the tests must see cancelled.
                try? await Task.sleep(for: .milliseconds(400))
                guard !Task.isCancelled else { return }
                saved = stale
                persists += 1
            }
        }

        func persistFlushedDraft() {
            pendingSave?.cancel()
            pendingSave = nil
            saved = draft
            persists += 1
        }
    }

    @MainActor
    private final class MountedField {
        let host: NSHostingView<ComposerField>
        let window: NSWindow
        let probe: DraftProbe
        var editor: ComposerTextView?

        init(namespace: String, allowsMirroredTransfer: Bool = true,
             initialDraft: String = "last committed", hasPersistence: Bool = true) {
            _ = NSApplication.shared
            let probe = DraftProbe()
            probe.draft = initialDraft
            probe.saved = initialDraft
            self.probe = probe
            host = NSHostingView(rootView: ComposerField(
                text: probe.binding, placeholder: "Fixture draft", isEnabled: true,
                onSend: {}, flushKey: namespace, allowsMirroredTransfer: allowsMirroredTransfer,
                onFlushPersist: hasPersistence ? { probe.persistFlushedDraft() } : nil))
            host.frame = NSRect(x: 0, y: 0, width: 500, height: 120)
            window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
        }

        func mount() async throws {
            let mounted = try await ComposerMirrorCoordinationTests.waitFor(
                "native editor mounts", pump: { host.layoutSubtreeIfNeeded() },
                { ComposerMirrorCoordinationTests.findEditor(in: host) != nil })
            if mounted { self.editor = ComposerMirrorCoordinationTests.findEditor(in: host) }
        }

        func type(_ draft: String) throws {
            let editor = try XCTUnwrap(editor)
            editor.insertText(draft, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        }

        func detach() {
            probe.pendingSave?.cancel()
            window.orderOut(nil)
            window.contentView = nil
        }

        /// Simulates SwiftUI reusing THIS SAME NSHostingView/Coordinator for a
        /// different namespace (no .id() across a tab or project switch) by
        /// assigning a new rootView in place -- the exact mechanism
        /// ChatPaneView/ChatTabHost rely on, and the one that let one dirty
        /// handoff anywhere permanently disable this host (2026-10-09 audit
        /// finding 1).
        func switchNamespace(to newNamespace: String, probe newProbe: DraftProbe) {
            host.rootView = ComposerField(
                text: newProbe.binding, placeholder: "Fixture draft", isEnabled: true,
                onSend: {}, flushKey: newNamespace, allowsMirroredTransfer: true,
                onFlushPersist: { newProbe.persistFlushedDraft() })
        }
    }

    /// Polls until `condition` holds, pumping layout between polls. It returns as
    /// soon as the condition is true (a fixed sleep always pays its full length),
    /// and on a miss it fails with a NAMED timeout instead of falling through to
    /// a confusing later assertion. COMMANDEM_TEST_PLANT_WAIT=<what> makes that
    /// named wait's condition never true (the planted-bug control: the test must
    /// fail with this message, not hang).
    @discardableResult
    static func waitFor(_ what: String, ceiling: TimeInterval = 10,
                        file: StaticString = #filePath, line: UInt = #line,
                        pump: @MainActor () -> Void = {},
                        _ condition: @MainActor () -> Bool) async throws -> Bool {
        let planted = ProcessInfo.processInfo.environment["COMMANDEM_TEST_PLANT_WAIT"] == what
        let bound = planted ? min(ceiling, 1) : ceiling
        let start = ProcessInfo.processInfo.systemUptime
        func holds() -> Bool { pump(); return !planted && condition() }
        while !holds(), ProcessInfo.processInfo.systemUptime - start < bound {
            try await Task.sleep(for: .milliseconds(5))
        }
        let met = holds()
        if !met {
            let waited = ProcessInfo.processInfo.systemUptime - start
            XCTFail("WAIT_TIMEOUT \(what) waited=\(String(format: "%.2f", waited))s ceiling=\(bound)s planted=\(planted)",
                    file: file, line: line)
        }
        return met
    }

    private static func findEditor(in view: NSView) -> ComposerTextView? {
        if let editor = view as? ComposerTextView { return editor }
        for child in view.subviews {
            if let editor = findEditor(in: child) { return editor }
        }
        return nil
    }

    func testMatchingMountedEditorsFlushEveryBindingAndCancelBothDebounces() async throws {
        let first = MountedField(namespace: "matching")
        let second = MountedField(namespace: "matching")
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        XCTAssertFalse(first.window === second.window, "actual separate windows are required")
        let fresh = "Fresh matching draft\nUTF-8: café 🧭"
        for field in [first, second] {
            field.probe.queueStalePersistence()
            try field.type(fresh)
            XCTAssertEqual(field.probe.draft, "last committed", "native edits must precede binding debounce")
        }

        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("matching"))
        for field in [first, second] {
            XCTAssertEqual(field.probe.draft, fresh)
            XCTAssertEqual(field.probe.saved, fresh)
            XCTAssertEqual(field.probe.writes, 1)
            XCTAssertEqual(field.probe.persists, 1)
            XCTAssertEqual(try XCTUnwrap(field.editor?.delegate as? ComposerField.Coordinator).lastPushed, fresh)
        }
        // Counting callbacks discriminates cancellation from an old callback
        // that happens to write the same visible text after the flush.
        // FIXED SLEEP STAYS: waits past the debounce to assert nothing happened.
        try await Task.sleep(for: .milliseconds(650))
        for field in [first, second] {
            XCTAssertEqual(field.probe.writes, 1, "native debounce must have been cancelled")
            XCTAssertEqual(field.probe.persists, 1, "binding persistence debounce must have been cancelled")
            XCTAssertEqual(field.probe.saved, fresh)
        }
    }

    func testDifferentMountedDraftsRefuseBeforeAnyFlushOrRootPlacement() async throws {
        let namespace = "divergent-root"
        let sourceBefore = ChatTabStore.state(for: namespace)
        let destinationBefore = ChatTabStore.state(for: "destination")
        let first = MountedField(namespace: namespace)
        let second = MountedField(namespace: namespace)
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        try first.type("first window draft")
        try second.type("second window draft")

        let accepted = ComposerFlushRegistry.flushIfMounted(namespace)
        if accepted { _ = ChatTabStore.moveRoot(from: namespace, to: "destination", before: nil) }
        XCTAssertFalse(accepted)
        XCTAssertEqual(first.editor?.string, "first window draft")
        XCTAssertEqual(second.editor?.string, "second window draft")
        for field in [first, second] {
            XCTAssertEqual(field.probe.draft, "last committed")
            XCTAssertEqual(field.probe.writes, 0)
            XCTAssertEqual(field.probe.persists, 0)
        }
        XCTAssertEqual(ChatTabStore.state(for: namespace), sourceBefore)
        XCTAssertEqual(ChatTabStore.state(for: "destination"), destinationBefore)
        XCTAssertFalse(ChatTabStore.rootWasBackfilled(namespace))
    }

    func testCanonicallyEquivalentButDifferentUTF8DraftsRefuse() async throws {
        let first = MountedField(namespace: "unicode")
        let second = MountedField(namespace: "unicode")
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        let composed = "caf\u{e9}"
        let decomposed = "cafe\u{301}"
        XCTAssertEqual(composed, decomposed, "control must differ only in Unicode representation")
        XCTAssertFalse(composed.utf8.elementsEqual(decomposed.utf8))
        try first.type(composed)
        try second.type(decomposed)
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("unicode"))
        XCTAssertEqual(first.probe.persists + second.probe.persists, 0)
        XCTAssertTrue(try XCTUnwrap(first.editor).string.utf8.elementsEqual(composed.utf8))
        XCTAssertTrue(try XCTUnwrap(second.editor).string.utf8.elementsEqual(decomposed.utf8))
    }

    func testMatchingMountedDraftsMoveWithoutChangingNamespace() async throws {
        ChatTabStore.addTab(to: "source")
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "source")
        let first = MountedField(namespace: namespace)
        let second = MountedField(namespace: namespace)
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        try first.type("shared draft before transfer")
        try second.type("shared draft before transfer")
        let accepted = ComposerFlushRegistry.flushIfMounted(namespace)
        XCTAssertTrue(accepted)
        if accepted {
            XCTAssertTrue(ChatTabStore.move(1, from: "source", to: "destination", before: nil))
        }
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: "destination"), namespace)
        XCTAssertEqual(ChatRegistry.basePaneKey(namespace), "destination")
        XCTAssertEqual(first.probe.saved, "shared draft before transfer")
        XCTAssertEqual(second.probe.saved, "shared draft before transfer")
    }

    func testMatchingNativeUTF8ReplacesCanonicallyEquivalentBindingBytes() async throws {
        let native = "caf\u{e9}"
        let committed = "cafe\u{301}"
        let first = MountedField(namespace: "exact-retention", initialDraft: committed)
        let second = MountedField(namespace: "exact-retention", initialDraft: committed)
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        try first.type(native)
        try second.type(native)
        for field in [first, second] {
            XCTAssertTrue(try XCTUnwrap(field.editor).string.utf8.elementsEqual(native.utf8))
            XCTAssertFalse(field.probe.draft.utf8.elementsEqual(native.utf8))
        }
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("exact-retention"))
        for field in [first, second] {
            XCTAssertTrue(field.probe.draft.utf8.elementsEqual(native.utf8))
            XCTAssertTrue(field.probe.saved.utf8.elementsEqual(native.utf8))
            XCTAssertEqual(field.probe.writes, 1)
        }
    }

    func testAnUnavailableSnapshotKeepsTheConservativeRefusal() {
        var flushes = 0
        ComposerFlushRegistry.register(namespace: "unavailable", snapshot: { "matching" }) { flushes += 1 }
        let missing = ComposerFlushRegistry.register(namespace: "unavailable") { flushes += 1 }
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("unavailable"))
        XCTAssertEqual(flushes, 0)
        ComposerFlushRegistry.unregister(namespace: "unavailable", token: missing)
        let unreadable = ComposerFlushRegistry.register(namespace: "unavailable", snapshot: { nil }) { flushes += 1 }
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("unavailable"))
        XCTAssertEqual(flushes, 0)
        ComposerFlushRegistry.unregister(namespace: "unavailable", token: unreadable)
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("unavailable"), "sole editor semantics remain intact")
        XCTAssertEqual(flushes, 1)
    }

    func testNativeMarkedTextRefusesMatchingMirroredTransfer() async throws {
        let first = MountedField(namespace: "marked")
        let second = MountedField(namespace: "marked")
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        let editor = try XCTUnwrap(first.editor)
        editor.setMarkedText("composing", selectedRange: NSRange(location: 9, length: 0),
                             replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        try second.type(editor.string)
        XCTAssertTrue(editor.hasMarkedText(), "the treatment must reach native composition state")
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("marked"))
        XCTAssertEqual(first.probe.persists + second.probe.persists, 0)
    }

    func testMatchingNativeDraftsRefuseWhenAPersistenceHookIsMissing() async throws {
        let first = MountedField(namespace: "no-retention")
        let second = MountedField(namespace: "no-retention", hasPersistence: false)
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        for field in [first, second] { try field.type("same uncommitted native draft") }
        let coordinator = try XCTUnwrap(second.editor?.delegate as? ComposerField.Coordinator)
        XCTAssertTrue(coordinator.allowsMirroredTransfer)
        XCTAssertNil(coordinator.onFlushPersist, "the missing hook must reach the real coordinator")
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("no-retention"))
        XCTAssertEqual(first.probe.writes + second.probe.writes, 0)
        XCTAssertEqual(first.probe.persists + second.probe.persists, 0)
    }

    func testReusedEditorRegistrationAndPolicyAreReadFresh() async throws {
        let first = MountedField(namespace: "old")
        let second = MountedField(namespace: "new")
        defer { first.detach(); second.detach() }
        try await first.mount()
        try await second.mount()
        let editor = try XCTUnwrap(first.editor)
        let probe = first.probe
        first.host.rootView = ComposerField(text: first.probe.binding, placeholder: "Fixture draft",
            isEnabled: true, onSend: {}, flushKey: "new", allowsMirroredTransfer: false,
            onFlushPersist: { probe.persistFlushedDraft() })
        try await Self.waitFor("first host rekeys to new", pump: { first.host.layoutSubtreeIfNeeded() }) {
            (editor.delegate as? ComposerField.Coordinator)?.registeredKey == "new"
        }
        XCTAssertTrue(Self.findEditor(in: first.host) === editor, "exercise updateNSView on the reused native editor")
        XCTAssertFalse(ComposerFlushRegistry.isRegistered("old"))
        XCTAssertEqual((editor.delegate as? ComposerField.Coordinator)?.registeredKey, "new")
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("new"), "updated policy must refuse even matching drafts")
        XCTAssertEqual(first.probe.persists + second.probe.persists, 0)
    }

    func testReusedNativeEditorFlushesOnlyItsCurrentBindingAndNamespace() async throws {
        let field = MountedField(namespace: "prior-scope")
        let mirror = MountedField(namespace: "prior-scope")
        defer { field.detach(); mirror.detach() }
        try await field.mount()
        try await mirror.mount()
        let editor = try XCTUnwrap(field.editor)
        let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
        let retained = "qualified prior-scope text"
        try field.type(retained)
        try mirror.type(retained)
        // The real transfer boundary is preflight FIRST, then topology/reuse.
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("prior-scope"))
        XCTAssertEqual(field.probe.saved, retained)
        XCTAssertEqual(mirror.probe.saved, retained)
        XCTAssertFalse(coordinator.hasPendingNativeSync)
        XCTAssertTrue(ChatTabStore.moveRoot(from: "prior-scope", to: "arrival-scope", before: nil))

        let current = DraftProbe()
        field.host.rootView = ComposerField(text: current.binding, placeholder: "Fixture draft",
            isEnabled: true, onSend: {}, flushKey: "current-scope", allowsMirroredTransfer: true,
            onFlushPersist: { current.persistFlushedDraft() })
        try await Self.waitFor("field rekeys to current-scope", pump: { field.host.layoutSubtreeIfNeeded() }) {
            coordinator.registeredKey == "current-scope"
        }
        XCTAssertTrue(Self.findEditor(in: field.host) === editor,
                      "exercise actual updateNSView on the same native editor")
        XCTAssertEqual(coordinator.registeredKey, "current-scope")
        XCTAssertTrue(ComposerFlushRegistry.isRegistered("prior-scope"),
                      "rekey removes only this token; the other mounted mirror must survive")
        XCTAssertEqual(editor.string, "last committed")
        XCTAssertTrue(coordinator.mirrorScopeIsCoherent)
        // The preflush cancelled old work before this representable rekeys.
        // FIXED SLEEP STAYS: waits past the debounce to assert nothing happened.
        try await Task.sleep(for: .milliseconds(650))
        XCTAssertEqual(field.probe.draft, retained)
        XCTAssertEqual(field.probe.writes, 1)
        XCTAssertEqual(current.draft, "last committed")
        XCTAssertEqual(current.writes, 0)

        try field.type("fresh current-scope text")
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("current-scope"))
        XCTAssertEqual(current.draft, "fresh current-scope text")
        XCTAssertEqual(current.saved, "fresh current-scope text")
        XCTAssertEqual(current.writes, 1)
        XCTAssertEqual(current.persists, 1)
        XCTAssertEqual(field.probe.draft, retained)
        XCTAssertEqual(field.probe.writes, 1)
        XCTAssertEqual(field.probe.persists, 1)
        // FIXED SLEEP STAYS: waits past the debounce to assert nothing happened.
        try await Task.sleep(for: .milliseconds(650))
        XCTAssertEqual(current.writes, 1, "current debounce must be cancelled by the flush")
    }

    func testQualifiedTransferThenDismantleCannotResurrectOldNativeWork() async throws {
        let field = MountedField(namespace: "dismantled")
        let mirror = MountedField(namespace: "dismantled")
        defer { field.detach(); mirror.detach() }
        try await field.mount()
        try await mirror.mount()
        let editor = try XCTUnwrap(field.editor)
        let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
        let scroll = try XCTUnwrap(editor.enclosingScrollView)
        try field.type("pending old editor text")
        try mirror.type("pending old editor text")
        XCTAssertEqual(field.probe.writes, 0, "deliver before the actual native debounce")
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("dismantled"))
        XCTAssertEqual(field.probe.saved, "pending old editor text")
        XCTAssertEqual(mirror.probe.saved, "pending old editor text")
        XCTAssertFalse(coordinator.hasPendingNativeSync)
        XCTAssertTrue(ChatTabStore.moveRoot(from: "dismantled", to: "arrived", before: nil))
        // Exercise the real representable lifecycle seam while retaining the
        // old native view and coordinator, as a later stale host can do.
        ComposerField.dismantleNSView(scroll, coordinator: coordinator)
        XCTAssertTrue(ComposerFlushRegistry.isRegistered("dismantled"),
                      "teardown removes only its own token, not the surviving mirror")
        field.probe.draft = "retained draft from arriving editor"
        field.probe.saved = field.probe.draft
        // FIXED SLEEP STAYS: waits past the debounce to assert nothing happened.
        try await Task.sleep(for: .milliseconds(650))
        XCTAssertEqual(field.probe.draft, "retained draft from arriving editor")
        XCTAssertEqual(field.probe.saved, "retained draft from arriving editor")
        XCTAssertEqual(field.probe.writes, 1)
        XCTAssertEqual(field.probe.persists, 1)
        XCTAssertEqual(editor.string, "pending old editor text", "do not discard the old native buffer")
    }

    func testUnsafeRekeyRefusesSoleAndMirroredFlushIncludingUndoWithPendingWork() async throws {
        for undoToBase in [false, true] {
            let oldKey = "unsafe-old-\(undoToBase)"
            let newKey = "unsafe-new-\(undoToBase)"
            let field = MountedField(namespace: oldKey)
            defer { field.detach() }
            try await field.mount()
            let editor = try XCTUnwrap(field.editor)
            let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
            try field.type("unflushed prior-scope text")
            if undoToBase { try field.type("last committed") }
            let priorLive = editor.string
            XCTAssertTrue(coordinator.hasPendingNativeSync,
                          "equal native bytes alone are insufficient when work remains queued")
            let current = DraftProbe()
            current.draft = "different current scope committed"
            current.saved = current.draft
            field.host.rootView = ComposerField(text: current.binding, placeholder: "Fixture draft",
                isEnabled: true, onSend: {}, flushKey: newKey, allowsMirroredTransfer: true,
                onFlushPersist: { current.persistFlushedDraft() })
            try await Self.waitFor("field rekeys to \(newKey)", pump: { field.host.layoutSubtreeIfNeeded() }) {
                coordinator.registeredKey == newKey
            }
            XCTAssertTrue(Self.findEditor(in: field.host) === editor)
            XCTAssertEqual(coordinator.registeredKey, newKey)
            XCTAssertFalse(coordinator.mirrorScopeIsCoherent)
            XCTAssertEqual(editor.string, priorLive, "do not clear unsaved old native text")
            XCTAssertFalse(ComposerFlushRegistry.flushIfMounted(newKey), "sole unsafe rekey must refuse too")
            let mirror = MountedField(namespace: newKey)
            defer { mirror.detach() }
            try await mirror.mount()
            try mirror.type(priorLive)
            XCTAssertFalse(ComposerFlushRegistry.flushIfMounted(newKey), "matching bytes cannot repair scope identity")
            XCTAssertEqual(current.writes + current.persists, 0)
            // FIXED SLEEP STAYS: waits past the debounce to assert nothing happened.
            try await Task.sleep(for: .milliseconds(650))
            XCTAssertEqual(field.probe.draft, priorLive, "keep original queued work bound to its original probe")
            XCTAssertEqual(current.draft, "different current scope committed")
            XCTAssertEqual(current.writes + current.persists, 0, "never feed the pending item a new binding")
            XCTAssertFalse(coordinator.mirrorScopeIsCoherent, "scope refusal stays latched until a fresh host")
            XCTAssertFalse(ComposerFlushRegistry.flushIfMounted(newKey))
        }
    }

    func testDeliveredIdleDebounceAllowsSafeCurrentBindingRefresh() async throws {
        let field = MountedField(namespace: "idle-old")
        defer { field.detach() }
        try await field.mount()
        let editor = try XCTUnwrap(field.editor)
        let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
        try field.type("delivered old draft")
        try await Self.waitFor("typed draft is delivered to the binding") {
            field.probe.draft == "delivered old draft" && !coordinator.hasPendingNativeSync
        }
        XCTAssertEqual(field.probe.draft, "delivered old draft")
        XCTAssertFalse(coordinator.hasPendingNativeSync, "a delivered item is not still pending")
        let current = DraftProbe()
        field.host.rootView = ComposerField(text: current.binding, placeholder: "Fixture draft",
            isEnabled: true, onSend: {}, flushKey: "idle-new", allowsMirroredTransfer: true,
            onFlushPersist: { current.persistFlushedDraft() })
        try await Self.waitFor("field rekeys to idle-new", pump: { field.host.layoutSubtreeIfNeeded() }) {
            coordinator.registeredKey == "idle-new"
        }
        XCTAssertTrue(coordinator.mirrorScopeIsCoherent)
        try field.type("fresh idle-new draft")
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("idle-new"))
        XCTAssertEqual(current.saved, "fresh idle-new draft")
        XCTAssertEqual(field.probe.draft, "delivered old draft")
        XCTAssertEqual(field.probe.writes, 1)
    }

    func testSameNamespaceRenderDoesNotResetUncommittedNativeTyping() async throws {
        let field = MountedField(namespace: "same-scope")
        defer { field.detach() }
        try await field.mount()
        let editor = try XCTUnwrap(field.editor)
        let probe = field.probe
        try field.type("fresh text before parent render")
        field.host.rootView = ComposerField(text: probe.binding, placeholder: "Updated placeholder",
            isEnabled: true, onSend: {}, flushKey: "same-scope", allowsMirroredTransfer: true,
            onFlushPersist: { probe.persistFlushedDraft() })
        try await Self.waitFor("placeholder updates", pump: { field.host.layoutSubtreeIfNeeded() }) {
            editor.placeholderString == "Updated placeholder"
        }
        XCTAssertEqual(editor.placeholderString, "Updated placeholder", "deliver the real updateNSView")
        XCTAssertEqual(editor.string, "fresh text before parent render")
        XCTAssertEqual(probe.writes, 0)
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("same-scope"))
        XCTAssertEqual(probe.saved, "fresh text before parent render")
    }

    func testAFlushThatChangesAnotherLiveDraftCannotAcceptPlacement() {
        var first = "matching"
        var second = "matching"
        var flushes = 0
        ComposerFlushRegistry.register(namespace: "changing", snapshot: { first }) {
            flushes += 1
            second = "new draft in second window"
        }
        ComposerFlushRegistry.register(namespace: "changing", snapshot: { second }) {
            flushes += 1
            first = "new draft in first window"
        }
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("changing"))
        XCTAssertEqual(flushes, 1, "first callback creates a conflict in either dictionary order")
        XCTAssertTrue(first != "matching" || second != "matching", "conflicting live text remains intact")
    }

    func testAFlushThatReplacesARegistrationCannotAcceptPlacement() {
        var tokens: [UUID] = []
        var flushes = 0
        let replace: () -> Void = {
            flushes += 1
            for token in tokens { ComposerFlushRegistry.unregister(namespace: "replaced", token: token) }
            ComposerFlushRegistry.register(namespace: "replaced", snapshot: { "matching" }) { flushes += 100 }
        }
        tokens.append(ComposerFlushRegistry.register(namespace: "replaced", snapshot: { "matching" }, flush: replace))
        tokens.append(ComposerFlushRegistry.register(namespace: "replaced", snapshot: { "matching" }, flush: replace))
        XCTAssertFalse(ComposerFlushRegistry.flushIfMounted("replaced"))
        XCTAssertEqual(flushes, 1, "a newly registered host cannot substitute for the inspected hosts")
    }

    func testCoordinatedFlushRefusesRecursivePreflight() {
        var nested: [Bool] = []
        for _ in 0..<2 {
            ComposerFlushRegistry.register(namespace: "recursive", snapshot: { "matching" }) {
                nested.append(ComposerFlushRegistry.flushIfMounted("recursive"))
            }
        }
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("recursive"))
        XCTAssertEqual(nested, [false, false])
    }

    func testProductionOrdinaryComposersRetainMatchingFreshDrafts() async throws {
        try await verifyProductionComposers(privacy: .standard)
    }

    func testProductionEphemeralComposersRefuseMatchingDraftsWithoutPersistence() async throws {
        try await verifyProductionComposers(privacy: .incognito)
    }

    private func verifyProductionComposers(privacy: PrivacyMode) async throws {
        let priorSoak = ProcessInfo.processInfo.environment["COMMANDEM_SOAK"]
        setenv("COMMANDEM_SOAK", "1", 1)
        defer {
            if let priorSoak { setenv("COMMANDEM_SOAK", priorSoak, 1) }
            else { unsetenv("COMMANDEM_SOAK") }
        }
        _ = NSApplication.shared
        let project = "composer-mirror-fixture-" + UUID().uuidString
        let namespace = project
        PrivacyModePrefs.set(privacy, project: project, paneKey: namespace)
        let model = CommandemModel()
        model.commandemPath = "/usr/bin/true"
        let chatState = ChatRegistry.shared.viewState(project: project, key: namespace)
        let chat = ChatRegistry.shared.chat(project: project, key: namespace, agent: chatState.chatAgent)
        var windows: [NSWindow] = []
        var hosts: [NSHostingView<ChatTabHost>] = []
        defer {
            for window in windows { window.orderOut(nil); window.contentView = nil }
            ChatRegistry.shared.closeChatTab(namespace: namespace)
            for key in defaults.dictionaryRepresentation().keys where key.contains(project) {
                defaults.removeObject(forKey: key)
            }
        }
        for _ in 0..<2 {
            let host = NSHostingView(rootView: ChatTabHost(project: project, model: model,
                paneChat: chat, chatState: chatState, chatRegistry: ChatRegistry.shared,
                namespace: namespace, openRoadmapRef: nil,
                onOpenCrossSearchResult: nil))
            host.frame = NSRect(x: 0, y: 0, width: 800, height: 650)
            let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                                  backing: .buffered, defer: false)
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            windows.append(window)
            hosts.append(host)
        }
        try await Self.waitFor("all hosts mount their editors", pump: { hosts.forEach { $0.layoutSubtreeIfNeeded() } }) {
            hosts.allSatisfy { Self.findEditor(in: $0) != nil }
        }
        // onAppear sets the privacy mode; wait until every actual coordinator
        // saw that policy before delivering any native text treatment.
        try await Self.waitFor("coordinators see the privacy policy", pump: { hosts.forEach { $0.layoutSubtreeIfNeeded() } }) {
            hosts.allSatisfy {
                guard let editor = Self.findEditor(in: $0),
                      let coordinator = editor.delegate as? ComposerField.Coordinator else { return false }
                return coordinator.allowsMirroredTransfer == !privacy.usesEphemeralRetention
                    && coordinator.registeredKey == namespace
            }
        }
        let editors = try hosts.map { try XCTUnwrap(Self.findEditor(in: $0)) }
        for editor in editors {
            let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
            XCTAssertEqual(coordinator.allowsMirroredTransfer, !privacy.usesEphemeralRetention)
            XCTAssertEqual(coordinator.registeredKey, namespace)
        }
        let fresh = "Production mirrored draft: café 🧭"
        for editor in editors {
            editor.insertText(fresh, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
            XCTAssertNotEqual((editor.delegate as? ComposerField.Coordinator)?.lastPushed, fresh)
        }
        XCTAssertEqual(ComposerFlushRegistry.flushIfMounted(namespace), !privacy.usesEphemeralRetention)
        if privacy.usesEphemeralRetention {
            XCTAssertEqual(ChatDraftPrefs.draft(for: namespace), "")
            for editor in editors {
                XCTAssertEqual(editor.string, fresh)
                XCTAssertNotEqual((editor.delegate as? ComposerField.Coordinator)?.lastPushed, fresh)
            }
        } else {
            XCTAssertEqual(ChatDraftPrefs.draft(for: namespace), fresh, "actual onFlushPersist must retain text synchronously")
            for editor in editors {
                XCTAssertEqual((editor.delegate as? ComposerField.Coordinator)?.lastPushed, fresh)
            }
            // FIXED SLEEP STAYS: waits past the debounce to assert nothing changed.
            try await Task.sleep(for: .milliseconds(950))
            XCTAssertEqual(ChatDraftPrefs.draft(for: namespace), fresh)
            for editor in editors { XCTAssertEqual(editor.string, fresh) }
        }
        XCTAssertFalse(chat.isRunning, "provider starts must remain suppressed")
    }

    // MARK: - Host reuse across a namespace switch (2026-10-09 audit finding 1)
    //
    // ChatPaneView deliberately has no .id() across a tab or project switch
    // (the reused-host freeze fix), so the SAME ComposerField host/Coordinator
    // shows a different namespace after one. A switch landing inside the
    // 450ms native-typing debounce window used to leave mirrorScopeIsCoherent
    // FALSE for the rest of that host's lifetime once broken: wrong-tab draft
    // delivery (the stale text from before the switch stays on screen), send
    // no longer clearing the composer, and every later ComposerFlushRegistry
    // flush silently refused. Two independent fixes, tested separately below:
    // prevention (flush before the switch, at the real call sites) and
    // recovery (a clean handoff restores coherence, so one missed flush
    // anywhere is bounded to that one switch, not permanent).

    func testFlushBeforeNamespaceSwitchNeverBreaksCoherenceAndDeliversTheNewDraft() async throws {
        let field = MountedField(namespace: "prevent-a")
        defer { field.detach() }
        try await field.mount()
        try field.type("prevent-a draft still in the 450ms debounce window")

        // The fix at the real call sites (ProjectDetailView.selectChatTab/
        // addChatTab, CommandemWindowView.addNewChatTab and its project-switch
        // onChange): flush BEFORE the namespace changes, while still coherent.
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("prevent-a"))

        let probeB = DraftProbe()
        probeB.draft = "prevent-b's own saved draft"
        probeB.saved = probeB.draft
        field.switchNamespace(to: "prevent-b", probe: probeB)
        try await Self.waitFor("namespace switch applied: prevent-b", pump: { field.host.layoutSubtreeIfNeeded() }) {
            (field.editor?.delegate as? ComposerField.Coordinator)?.registeredKey == "prevent-b"
        }

        let coordinator = try XCTUnwrap(field.editor?.delegate as? ComposerField.Coordinator)
        XCTAssertTrue(coordinator.mirrorScopeIsCoherent, "a flushed handoff must never break coherence")
        XCTAssertEqual(field.editor?.string, "prevent-b's own saved draft",
                       "the new namespace's own draft must load, not the old tab's leftover text")
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("prevent-b"), "flush must keep working for the new namespace")
    }

    func testCoherenceRecoversAfterACleanHandoffEvenAfterAnEarlierDirtyOne() async throws {
        let field = MountedField(namespace: "recover-a")
        defer { field.detach() }
        try await field.mount()
        try field.type("unflushed recover-a text")

        // An UNPATCHED caller: switch namespace without flushing first --
        // exactly the pre-fix bug, and still possible from any site this
        // change doesn't cover (e.g. a future one).
        let probeB = DraftProbe()
        field.switchNamespace(to: "recover-b", probe: probeB)
        try await Self.waitFor("namespace switch applied: recover-b", pump: { field.host.layoutSubtreeIfNeeded() }) {
            (field.editor?.delegate as? ComposerField.Coordinator)?.registeredKey == "recover-b"
        }
        let coordinator = try XCTUnwrap(field.editor?.delegate as? ComposerField.Coordinator)
        XCTAssertFalse(coordinator.mirrorScopeIsCoherent, "a genuinely dirty handoff must still break coherence")

        // Something cleans up the stranded native buffer (the same
        // Coordinator.flush send() itself calls, which bypasses the
        // registry's canFlush gate -- exactly how a user hitting Send on the
        // stuck content would recover it in the field).
        coordinator.flush(try XCTUnwrap(field.editor))

        // A LATER, CLEAN handoff (nothing unflushed now) must restore
        // coherence. Before this fix it stayed false for the rest of the
        // host's lifetime, so every later move was silently refused.
        let probeC = DraftProbe()
        field.switchNamespace(to: "recover-c", probe: probeC)
        try await Self.waitFor("namespace switch applied: recover-c", pump: { field.host.layoutSubtreeIfNeeded() }) {
            (field.editor?.delegate as? ComposerField.Coordinator)?.registeredKey == "recover-c"
        }
        XCTAssertTrue(coordinator.mirrorScopeIsCoherent, "a clean handoff must restore coherence")
        XCTAssertTrue(ComposerFlushRegistry.flushIfMounted("recover-c"), "flushing must work again after recovery")
    }
}
