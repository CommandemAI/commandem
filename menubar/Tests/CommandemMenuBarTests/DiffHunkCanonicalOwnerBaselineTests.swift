#if DEBUG
import AppKit
import SwiftUI
import XCTest
import CryptoKit
@testable import CommandemMenuBar

/// Real HunkStagingView owner, before any new metadata/menu product.
/// Delegate delivery is a public protocol-boundary injection, NOT physical click proof.
@MainActor
final class DiffHunkCanonicalOwnerBaselineTests: XCTestCase {
    private typealias CopyFixture = DiffHunkContextMenuFixture
    private enum Invalid: Error { case instrument }
    private let syntheticDir = "/synthetic-diff-owner-not-opened"
    @MainActor private final class PendingProbe {
        var values: [(patch: String, mode: CommandemDiff.Mode)] = []
    }
    @MainActor private struct State {
        let model: CommandemDiff
        let harness: CommandemDiff.OwnerTestHarness
        let observation: CommandemDiff.OwnerTestObservation
        let expectedBody: String
        let raw: [CommandemDiff.Hunk]
    }
    private func need(_ condition: @autoclosure () -> Bool, _ reason: String) throws {
        guard condition() else {
            XCTFail("DIFF_OWNER_INSTRUMENT_INVALID: " + reason)
            throw Invalid.instrument
        }
    }
    private func digest(_ value: String) -> String {
        SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
    }
    private func receipt(_ fields: [String: Any]) throws {
        var line = Data("DIFF_CANONICAL_OWNER schema=1 ".utf8)
        line.append(try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys]))
        line.append(0x0A)
        try FileHandle.standardOutput.write(contentsOf: line)
    }
    private func settle() async throws {
        for _ in 0..<3 { await Task.yield() }
        try await Task.sleep(nanoseconds: 10_000_000)
    }
    private func wait(_ reason: String, _ predicate: @MainActor () -> Bool) async throws {
        for _ in 0..<100 {
            if predicate() { return }
            await Task.yield()
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        try need(false, reason)
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private func makeState(staged: Bool = false) throws -> State {
        let model = CommandemDiff()
        let harness = CommandemDiff.OwnerTestHarness()
        let raw = [CopyFixture.hunk("first.txt", "+PRIVATE-FIRST"),
                   CopyFixture.hunk("second.txt", "+PRIVATE-SECOND")]
        let display = [CopyFixture.hunk("first.txt", "+maskedFirst"),
                       CopyFixture.hunk("second.txt", "+maskedSecond")]
        let mode: CommandemDiff.Mode = staged ? .staged : .worktree
        let observation = CommandemDiff.OwnerTestObservation(mode: mode, loadedMode: mode,
            loading: false, display: display.map(\.patch).joined(), raw: raw.map(\.patch).joined(),
            untracked: ["second-untracked.txt"])
        try need(model.installOwnerTestHarness(harness, observation: observation), "fresh hermetic model required")
        try need(!model.installOwnerTestHarness(CommandemDiff.OwnerTestHarness(), observation: observation),
                 "an installed owner harness cannot be replaced")
        let actualRaw = model.parseHunks(from: observation.raw)
        let shown = model.parseHunks(from: observation.display)
        try need(actualRaw.count == 2 && shown.count == 2, "actual parser must receive both synthetic hunks")
        let selection = DiffPaneFind.select(display: shown, raw: actualRaw, query: "second", lens: [])
        try need(selection.aligned && selection.patch(at: 0)?.patch == actualRaw[1].patch,
                 "filtered slot0 must target complete original second hunk")
        let document = DiffPaneFind.document(selection: selection, staged: staged,
                                             untracked: observation.untracked)
        try need(document.text.string.contains("maskedSecond")
                 && !document.text.string.contains("PRIVATE-")
                 && !document.text.string.contains("maskedFirst"), "real masked renderer prerequisite")
        return State(model: model, harness: harness, observation: observation,
                     expectedBody: document.text.string, raw: actualRaw)
    }
    private func withOwner(_ state: State, pending: PendingProbe,
                           _ body: @MainActor (NSHostingView<AnyView>, PaneTextDocument.DocumentTextView, NSWindow) async throws -> Void) async throws {
        _ = NSApplication.shared
        let owner = try XCTUnwrap(HunkStagingView.ownerTesting(diff: state.model, workingDir: syntheticDir,
            commandemPath: nil, query: "second", pendingObserver: { hunk, mode in
                pending.values.append((hunk.patch, mode))
            }), "DIFF_OWNER_INSTRUMENT_INVALID: test factory must require installed per-instance harness")
        let host = NSHostingView(rootView: AnyView(owner.frame(width: 640, height: 300)))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 300)
        let window = CopyFixture.Window(contentRect: host.frame, styleMask: .borderless,
                                         backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer {
            // Owned-window cleanup only, never presented as canonical Cancel evidence.
            if let sheet = window.attachedSheet { window.endSheet(sheet, returnCode: .cancel); sheet.orderOut(nil) }
            host.rootView = AnyView(EmptyView()); host.layoutSubtreeIfNeeded()
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        try await wait("actual owner parse task must render its real unique PaneTextDocument") {
            host.layoutSubtreeIfNeeded()
            let native = descendants(host).compactMap { $0 as? PaneTextDocument.DocumentTextView }
            return native.count == 1 && native[0].string == state.expectedBody
        }
        let matches = descendants(host).compactMap { $0 as? PaneTextDocument.DocumentTextView }
        try need(matches.count == 1, "no unrelated native/root fallback")
        let text = try XCTUnwrap(matches.first)
        try need(text.window === window && text.isSelectable && text.delegate is PaneTextDocument.Coordinator,
                 "actual owner native consumer/coordinator must be installed")
        try need(window.isVisible && !window.isKeyWindow && !window.isMainWindow,
                 "owned nonkey/nonmain root required")
        _ = try CopyFixture.menu(text)
        try CopyFixture.nativeSelectedCopy(text, expectedBody: state.expectedBody,
                                            forbiddenRawPatches: state.raw.map(\.patch))
        try need(state.harness.operations.isEmpty && pending.values.isEmpty,
                 "real mount/native Copy must not perform or propose any hunk action")
        try receipt(["phase": "realOwnerHealthy", "bodySHA256": digest(text.string),
                     "bodyCount": text.string.utf8.count, "nativeCoordinator": true,
                     "operations": 0, "pending": 0])
        try await body(host, text, window)
    }
    private func links(_ action: String, in text: NSTextView) throws -> [(URL, NSRange)] {
        let storage = try XCTUnwrap(text.textStorage)
        var values: [(URL, NSRange)] = []
        storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, _ in
            if let url = value as? URL, let parsed = DiffDoc.parseLink(url), parsed.action == action {
                values.append((url, range))
            }
        }
        return values
    }
    @MainActor private struct NativeLink {
        let text: PaneTextDocument.DocumentTextView
        let coordinator: PaneTextDocument.Coordinator
        let url: URL
        let range: NSRange
        let action: String
    }
    private func route(_ action: String, in text: PaneTextDocument.DocumentTextView) throws -> NativeLink {
        let actual = try links(action, in: text)
        try need(actual.count == 1, "actual rendered owner inline route must exist uniquely: " + action)
        let hit = try XCTUnwrap(actual.first)
        let parsed = try XCTUnwrap(DiffDoc.parseLink(hit.0))
        try need(parsed.index == 0, "filtered rendered inline slot must be0")
        let coordinator = try XCTUnwrap(text.delegate as? PaneTextDocument.Coordinator)
        return NativeLink(text: text, coordinator: coordinator, url: hit.0, range: hit.1, action: action)
    }
    private func deliver(_ actual: NativeLink) throws {
        try need(actual.text.delegate === actual.coordinator && actual.text.window != nil,
                 "captured public route must stay on the actual installed owner consumer")
        // The installed public native delegate dispatches its production onLink.
        // No private stage/proposeDiscard/confirmation closure is called here.
        try need(actual.coordinator.textView(actual.text, clickedOnLink: actual.url, at: actual.range.location),
                 "real installed native delegate must admit its existing link route")
        try receipt(["phase": "installedNativeDelegateDelivered", "action": actual.action,
                     "renderedIndex": 0, "physicalMouseDelivery": false])
    }
    private func deliver(_ action: String, to text: PaneTextDocument.DocumentTextView) throws {
        try deliver(route(action, in: text))
    }
    private func dialogButton(_ title: String, in window: NSWindow) async throws -> (NSWindow, NSButton) {
        try await wait("UNKNOWN_PUBLIC_CONFIRMATION: actual owned attached dialog with unique native button " + title) {
            guard let sheet = window.attachedSheet, let content = sheet.contentView else { return false }
            return descendants(content).compactMap { $0 as? NSButton }.filter { $0.title == title }.count == 1
        }
        let sheet = try XCTUnwrap(window.attachedSheet)
        let content = try XCTUnwrap(sheet.contentView)
        let buttons = descendants(content).compactMap { $0 as? NSButton }.filter { $0.title == title }
        try need(buttons.count == 1, "UNKNOWN_PUBLIC_CONFIRMATION: exact native control required")
        let button = try XCTUnwrap(buttons.first)
        try need(button.window === sheet && button.isEnabled && button.target != nil && button.action != nil,
                 "UNKNOWN_PUBLIC_CONFIRMATION: owned real enabled target/action required")
        return (sheet, button)
    }

    func testActualOwnerStageAndUnstageUseCompleteRawSecondAndRefuseStaleLoading() async throws {
        for staged in [false, true] {
            let state = try makeState(staged: staged), pending = PendingProbe()
            try await withOwner(state, pending: pending) { host, text, _ in
                let initialRoute = try route("stage", in: text)
                try deliver(initialRoute)
                try await wait("real canonical stage task must reach hermetic external boundary") {
                    state.harness.operations.count == 1
                }
                let operation = try XCTUnwrap(state.harness.operations.first)
                XCTAssertEqual(operation.kind, .apply)
                XCTAssertEqual(operation.hunk.patch, state.raw[1].patch)
                XCTAssertNotEqual(operation.hunk.patch, state.raw[0].patch)
                XCTAssertEqual(operation.reverse, staged)
                XCTAssertEqual(operation.workingDir, syntheticDir)
                XCTAssertNil(operation.commandemPath)
                state.model.loading = true
                try deliver(initialRoute)
                try await settle()
                XCTAssertEqual(state.harness.operations.count, 1, "actual currentness must reject loading before external boundary")
                state.model.loading = false
                try await wait("fresh owner must reparse after loading clears") {
                    host.layoutSubtreeIfNeeded()
                    return text.string == state.expectedBody
                }
                try deliver("stage", to: text)
                try await wait("fresh unchanged owner opposite must still dispatch") { state.harness.operations.count == 2 }
                XCTAssertTrue(pending.values.isEmpty)
            }
        }
    }
    func testActualOwnerDiscardProposesCompleteRawAndStagedOmitsDiscard() async throws {
        let state = try makeState(), pending = PendingProbe()
        try await withOwner(state, pending: pending) { _, text, _ in
            try deliver("discard", to: text)
            try await wait("canonical proposal must report its actual pending state") { pending.values.count == 1 }
            XCTAssertEqual(pending.values.first?.patch, state.raw[1].patch)
            XCTAssertEqual(pending.values.first?.mode, .worktree)
            XCTAssertTrue(state.harness.operations.isEmpty, "proposal must not cross discard operation boundary")
        }
        let staged = try makeState(staged: true)
        try await withOwner(staged, pending: PendingProbe()) { _, text, _ in
            XCTAssertTrue(try links("discard", in: text).isEmpty)
            XCTAssertEqual(try links("stage", in: text).count, 1)
            XCTAssertTrue(staged.harness.operations.isEmpty)
        }
    }
    func testActualOwnedDiscardDialogConfirmAndCancelUseExistingOwner() async throws {
        for confirm in [false, true] {
            let state = try makeState(), pending = PendingProbe()
            try await withOwner(state, pending: pending) { _, text, window in
                try deliver("discard", to: text)
                try need(pending.values.count == 1 && state.harness.operations.isEmpty,
                         "real proposal precedes confirmation")
                let (sheet, button) = try await dialogButton(confirm ? "Discard hunk" : "Cancel", in: window)
                try need(window.attachedSheet === sheet, "only this owned dialog may be selected")
                button.performClick(nil)
                try await wait("actual owned dialog must dismiss through its existing button") { window.attachedSheet == nil }
                if confirm {
                    try await wait("actual canonical confirmation must reach hermetic discard boundary") {
                        state.harness.operations.count == 1
                    }
                    let operation = try XCTUnwrap(state.harness.operations.first)
                    XCTAssertEqual(operation.kind, .discard)
                    XCTAssertEqual(operation.hunk.patch, state.raw[1].patch)
                    XCTAssertEqual(operation.workingDir, syntheticDir)
                    XCTAssertNil(operation.reverse)
                } else {
                    try await settle()
                    XCTAssertTrue(state.harness.operations.isEmpty, "actual Cancel must never request discard")
                }
            }
        }
    }
    func testActualOwnedDiscardDialogRefusesChangedLoadingOrMode() async throws {
        for change in ["loading", "mode", "loadedMode"] {
            let state = try makeState(), pending = PendingProbe()
            try await withOwner(state, pending: pending) { _, text, window in
                try deliver("discard", to: text)
                let (sheet, button) = try await dialogButton("Discard hunk", in: window)
                switch change {
                case "loading": state.model.loading = true
                case "mode": state.model.mode = .staged
                default:
                    let old = state.observation
                    try need(state.model.replaceOwnerTestObservation(.init(mode: old.mode, loadedMode: .staged,
                        loading: old.loading, display: old.display, raw: old.raw, untracked: old.untracked)),
                        "hermetic observation replacement must not refresh")
                }
                try need(window.attachedSheet === sheet && button.window === sheet,
                         "UNKNOWN_PUBLIC_CONFIRMATION: changed observation must retain actual owned confirmation target")
                button.performClick(nil)
                try await wait("rejected actual confirmation must dismiss") { window.attachedSheet == nil }
                try await settle()
                XCTAssertTrue(state.harness.operations.isEmpty)
                XCTAssertEqual(state.model.lastError,
                    "Hunk action unavailable: the selected diff mode changed. Review the hunk again.")
            }
        }
    }

    // These methods compile on the untreated owner. Only an actual native
    // body-menu item is missing there; no new product API is named by tests.
    private func bodyAction(_ id: String, in text: PaneTextDocument.DocumentTextView) throws -> NSMenuItem {
        let menu = try CopyFixture.menu(text)
        let matches = menu.items.filter { $0.identifier?.rawValue == id }
        return try XCTUnwrap(matches.count == 1 ? matches.first : nil,
                             "Existing Diff owner body menu must offer " + id)
    }
    func testActualBodyMenuStageAndUnstageUseRawSecondAndRefuseRetainedLoading() async throws {
        for staged in [false, true] {
            let state = try makeState(staged: staged), pending = PendingProbe()
            try await withOwner(state, pending: pending) { host, text, _ in
                let menu = try CopyFixture.menu(text)
                XCTAssertTrue(state.harness.operations.isEmpty && pending.values.isEmpty,
                              "native construction must not act or propose confirmation")
                let id = staged ? "diff.hunk.unstage" : "diff.hunk.stage"
                let item = try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == id },
                                        "Existing Diff owner body menu must offer " + id)
                XCTAssertEqual(item.title, staged ? "Unstage hunk" : "Stage hunk")
                XCTAssertEqual(menu.items.filter { $0.identifier?.rawValue.hasPrefix("diff.hunk.") == true }.count,
                               staged ? 1 : 2)
                try CopyFixture.invoke(item)
                try await wait("real body menu must dispatch the canonical stage owner") { state.harness.operations.count == 1 }
                let operation = try XCTUnwrap(state.harness.operations.first)
                XCTAssertEqual(operation.kind, .apply)
                XCTAssertEqual(operation.hunk.patch, state.raw[1].patch)
                XCTAssertNotEqual(operation.hunk.patch, state.raw[0].patch)
                XCTAssertEqual(operation.reverse, staged)
                XCTAssertEqual(operation.workingDir, syntheticDir)
                XCTAssertNil(operation.commandemPath)
                state.model.loading = true
                try CopyFixture.invoke(item)
                try await settle()
                XCTAssertEqual(state.harness.operations.count, 1)
                XCTAssertTrue(pending.values.isEmpty)
                state.model.loading = false
                try await wait("fresh owner must render after loading clears") {
                    host.layoutSubtreeIfNeeded()
                    return text.string == state.expectedBody
                }
                let fresh = try bodyAction(id, in: text)
                try CopyFixture.invoke(fresh)
                try await wait("fresh body-menu opposite still dispatches") { state.harness.operations.count == 2 }
            }
        }
    }
    func testActualBodyMenuDiscardUsesExistingPublicCancelAndConfirmAndStagedOmitsIt() async throws {
        for confirm in [false, true] {
            let state = try makeState(), pending = PendingProbe()
            try await withOwner(state, pending: pending) { _, text, window in
                let item = try bodyAction("diff.hunk.discard", in: text)
                XCTAssertEqual(item.title, "Discard hunk…")
                XCTAssertTrue(state.harness.operations.isEmpty && pending.values.isEmpty,
                              "opening body menu must not propose or discard")
                try CopyFixture.invoke(item)
                try await wait("real body menu must propose existing confirmation") { pending.values.count == 1 }
                XCTAssertEqual(pending.values.first?.patch, state.raw[1].patch)
                XCTAssertEqual(pending.values.first?.mode, .worktree)
                XCTAssertTrue(state.harness.operations.isEmpty)
                let (sheet, button) = try await dialogButton(confirm ? "Discard hunk" : "Cancel", in: window)
                try need(window.attachedSheet === sheet && button.window === sheet, "actual owner public confirmation required")
                button.performClick(nil)
                try await wait("real body-menu confirmation must dismiss") { window.attachedSheet == nil }
                if confirm {
                    try await wait("confirmed body-menu request reaches existing external boundary") { state.harness.operations.count == 1 }
                    let operation = try XCTUnwrap(state.harness.operations.first)
                    XCTAssertEqual(operation.kind, .discard)
                    XCTAssertEqual(operation.hunk.patch, state.raw[1].patch)
                    XCTAssertEqual(operation.workingDir, syntheticDir)
                    XCTAssertNil(operation.reverse)
                } else {
                    try await settle()
                    XCTAssertTrue(state.harness.operations.isEmpty)
                }
            }
        }
        let staged = try makeState(staged: true)
        try await withOwner(staged, pending: PendingProbe()) { _, text, _ in
            let menu = try CopyFixture.menu(text)
            XCTAssertTrue(menu.items.contains { $0.identifier?.rawValue == "diff.hunk.unstage" })
            XCTAssertFalse(menu.items.contains { $0.identifier?.rawValue == "diff.hunk.discard" })
            XCTAssertTrue(staged.harness.operations.isEmpty)
        }
    }
    func testActualBodyMenuDiscardConfirmationRefusesChangedObservation() async throws {
        for change in ["loading", "mode", "loadedMode"] {
            let state = try makeState(), pending = PendingProbe()
            try await withOwner(state, pending: pending) { _, text, window in
                let item = try bodyAction("diff.hunk.discard", in: text)
                try CopyFixture.invoke(item)
                let (sheet, button) = try await dialogButton("Discard hunk", in: window)
                switch change {
                case "loading": state.model.loading = true
                case "mode": state.model.mode = .staged
                default:
                    let old = state.observation
                    try need(state.model.replaceOwnerTestObservation(.init(mode: old.mode, loadedMode: .staged,
                        loading: old.loading, display: old.display, raw: old.raw, untracked: old.untracked)),
                        "hermetic observation must replace without refresh")
                }
                try need(window.attachedSheet === sheet && button.window === sheet,
                         "UNKNOWN_PUBLIC_CONFIRMATION: unchanged real button must remain owned")
                button.performClick(nil)
                try await wait("stale body-menu confirmation must dismiss") { window.attachedSheet == nil }
                try await settle()
                XCTAssertTrue(state.harness.operations.isEmpty)
                XCTAssertEqual(state.model.lastError,
                    "Hunk action unavailable: the selected diff mode changed. Review the hunk again.")
            }
        }
    }
}
#endif
