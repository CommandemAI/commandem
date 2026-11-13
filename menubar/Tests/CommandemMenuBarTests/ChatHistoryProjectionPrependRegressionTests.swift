import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// EXTERNAL, UNCOMPILED author candidate. Copy only after root admits it.
/// Actual mounted renderer/viewport writes; no fabricated projection or trust.
@MainActor
final class ChatHistoryProjectionPrependRegressionTests: XCTestCase {
    private struct WireFixture: Decodable {
        let rows: [HistoryPageWire.Row]
        enum CodingKeys: String, CodingKey { case rows = "wire_rows" }
    }
    @MainActor private final class Driver: ObservableObject {
        @Published var messages: [CommandemChat.ChatMessage]
        @Published var publication: UInt64 = 0
        let expandedRuns: Set<UUID>
        init(messages: [CommandemChat.ChatMessage], expandedRuns: Set<UUID>) {
            self.messages = messages; self.expandedRuns = expandedRuns
        }
    }
    private struct Root: View {
        @ObservedObject var driver: Driver
        let viewport: ChatHistoryViewport
        let presentation: UUID
        let installed: () -> Void
        var body: some View {
            ScrollView {
                TranscriptDocView(messages: driver.messages, fontSizeName: "100",
                    fontDesignName: "System", newMarker: nil,
                    expandedRuns: driver.expandedRuns, onToggleRun: nil,
                    historyViewport: viewport, historyPublication: driver.publication,
                    historyPresentation: presentation,
                    onInstalledHistoryDocument: { _, _, _ in installed() },
                    historyUnfoldToolRuns: false)
                    .frame(maxWidth: .infinity)
            }
        }
    }
    @MainActor private final class Host {
        let driver: Driver
        let viewport = ChatHistoryViewport()
        let presentation = UUID()
        let hosting: NSHostingView<AnyView>
        let window: NSWindow
        var installs = 0
        var completions: [(HistoryReadingWindow.Token, Bool)] = []
        var failures: [ChatHistoryViewport.Failure] = []
        init(messages: [CommandemChat.ChatMessage], expandedRuns: Set<UUID>, defaults: UserDefaults) {
            driver = Driver(messages: messages, expandedRuns: expandedRuns)
            hosting = NSHostingView(rootView: AnyView(EmptyView()))
            hosting.frame = NSRect(x: 0, y: 0, width: 640, height: 96)
            window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            activate(browsing: false)
            hosting.rootView = AnyView(Root(driver: driver, viewport: viewport, presentation: presentation,
                installed: { [weak self] in self?.installs += 1 }).defaultAppStorage(defaults))
            window.contentView = hosting
            window.setIsVisible(true)
            hosting.layoutSubtreeIfNeeded()
        }
        func activate(browsing: Bool) {
            var callbacks = ChatHistoryViewport.Callbacks()
            callbacks.restored = { [weak self] token, result in self?.completions.append((token, result)) }
            callbacks.unavailable = { [weak self] reason in self?.failures.append(reason) }
            callbacks.publicationRefused = { [weak self] _, _, reason in self?.failures.append(reason) }
            viewport.activate(presentation: presentation, browsing: browsing,
                isPresented: { true }, callbacks: callbacks)
        }
        func replace(_ messages: [CommandemChat.ChatMessage], publication: UInt64) {
            driver.messages = messages
            driver.publication = publication
            hosting.layoutSubtreeIfNeeded()
        }
        func close() {
            hosting.rootView = AnyView(EmptyView())
            window.contentView = nil
            window.orderOut(nil)
            viewport.deactivate()
        }
    }
    private struct Native {
        let text: NSTextView
        let owner: TranscriptDocView.Coordinator
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func pumpUntil(_ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(3)
        while !condition(), Date() < end {
            RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01)))
        }
        return condition()
    }
    private func native(_ host: Host, after previousInstalls: Int = 0) throws -> Native {
        XCTAssertTrue(pumpUntil { host.installs > previousInstalls },
            "INSTRUMENT_INVALID: the actual representable must install the requested body")
        host.hosting.layoutSubtreeIfNeeded()
        let views = descendants(host.hosting).compactMap { $0 as? NSTextView }.filter {
            !$0.isEditable && $0.delegate is TranscriptDocView.Coordinator
        }
        XCTAssertEqual(views.count, 1)
        let text = try XCTUnwrap(views.first)
        let owner = try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        XCTAssertEqual(owner.historyMessageIDs, host.driver.messages.map(\.id))
        XCTAssertEqual(Set(owner.ranges.keys), Set(host.driver.messages.map(\.id)))
        return Native(text: text, owner: owner)
    }
    private func sourceRow(_ id: UUID, native: Native) throws -> TranscriptReaderOracle.Row {
        let range = try XCTUnwrap(native.owner.ranges[id])
        let scroll = try XCTUnwrap(native.text.enclosingScrollView)
        let document = try XCTUnwrap(scroll.documentView)
        // One source's actual native character range, measured independently.
        // No projected rectangle is supplied by the viewport under test.
        return try XCTUnwrap(ReadingAnchor.docRows(tv: native.text,
            ranges: [id: range], document: document).first)
    }
    private func fixture() throws -> [CommandemChat.ChatMessage] {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let wire = try JSONDecoder().decode(WireFixture.self,
            from: Data(contentsOf: root.appendingPathComponent("testdata/chat-history-real-sequence.json")))
        return try ChatHistoryRows.messages(wire.rows, preserving: [])
    }
    private func withPrivateFixture(_ body: (UserDefaults, [CommandemChat.ChatMessage]) throws -> Void) throws {
        guard TestPrefsOverride.active == nil, !AutoScrollLiveProbe.enabled else {
            XCTFail("INSTRUMENT_INVALID: private defaults and no live probe required")
            return
        }
        _ = NSApplication.shared
        let suite = "commandem.history.projection-prepend." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let source = try fixture()
        XCTAssertEqual(source.count, 25)
        XCTAssertTrue(source.allSatisfy { !$0.sourceID.isEmpty && !$0.recordRevision.isEmpty })
        try body(defaults, source)
    }
    private let prependedSummary = "Synthetic older readable reasoning before the retained expanded member"
    private func olderMembers(_ source: [CommandemChat.ChatMessage]) -> [CommandemChat.ChatMessage] {
        var reasoning = source[4]
        reasoning.id = UUID(); reasoning.sourceID = "synthetic-older-reasoning"; reasoning.recordRevision = "r1"
        reasoning.text = prependedSummary
        var tool = source[2]
        tool.id = UUID(); tool.sourceID = "synthetic-older-tool"; tool.recordRevision = "r1"
        tool.toolID = "synthetic-older-call"; tool.toolInput = "synthetic-prepend-control"
        return [reasoning, tool]
    }
    private func occurrences(_ needle: String, in body: String) -> Int {
        body.components(separatedBy: needle).count - 1
    }
    private func readableParts(_ source: [CommandemChat.ChatMessage]) -> [String] {
        [4, 7, 10, 13, 16, 19].flatMap { index in
            source[index].text.components(separatedBy: "\n")
                .filter { !$0.isEmpty }.map(ThinkingPresentation.text)
        }
    }

    /// The shipped counterpart of the test below: a saved reasoning run expanded IN PLACE still seals (the
    /// native installation is issued), and stays open when a prepend gives the run a new head, because the
    /// old head is still a member.
    func testShippedInlineSavedRunStaysSealedAndOpenAcrossPrependChangingItsHead() throws {
        try withPrivateFixture { defaults, source in
            let initial = Array(source[2...])
            let oldHead = source[4].id
            let older = olderMembers(source)
            let next = older + initial
            let host = Host(messages: initial, expandedRuns: [oldHead], defaults: defaults)
            defer { host.close() }
            let before = try native(host)
            XCTAssertNotNil(before.owner.nativeInstallation, "an inline-expanded saved run must still seal")
            let initialBody = try XCTUnwrap(before.text.textStorage).string
            // The header of the expanded run ("Saved reasoning \u{00B7} N steps"); a lone reasoning row keeps its
            // own "Saved reasoning" title and is not this.
            XCTAssertEqual(occurrences("Saved reasoning \u{00B7}", in: initialBody), 1, initialBody)
            XCTAssertTrue(initialBody.contains("in a window"), "the reader link carries the rest")
            XCTAssertFalse(initialBody.contains("Tool call:"), "reasoning expansion does not also expand tool noise")
            let installed = host.installs
            host.replace(next, publication: 0)
            let after = try native(host, after: installed)
            XCTAssertTrue(after.text === before.text, "The update must use the existing native renderer")
            let body = try XCTUnwrap(after.text.textStorage).string
            XCTAssertEqual(occurrences("Saved reasoning \u{00B7}", in: body), 1, "the run stays open under its new head")
            XCTAssertEqual(occurrences(prependedSummary, in: body), 1, "the prepended record is now its first line")
            XCTAssertNotNil(after.owner.nativeInstallation, "and it still seals after the prepend")
            XCTAssertLessThanOrEqual(body.utf16.count, HistoryReadingWindow.maximumPaintedCost)
            // The reader behind the "in a window" link follows the run to its new head.
            let initialRows = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(oldHead, messages: initial, newMarker: nil))
            let newRows = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(older[0].id, messages: next, newMarker: nil))
            XCTAssertEqual(newRows.map(\.id), older.map(\.id) + initialRows.map(\.id),
                           "the reader gets the older rows followed by the initial rows")
        }
    }

    func testMountedSavedDetailsRetainSourceAcrossPrependChangingItsHead() throws {
        // Pins the LEGACY look (owner decision 2026-11-13: saved runs expand in place, live thinking is a
        // timeline). The window route and the old thinking groups remain under HarnessLookSwitch.think == .today.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        try withPrivateFixture { defaults, source in
            // Remove the earlier assistant boundary so newly prepended members
            // join the central actual saved-history run. Keep its final boundary.
            let initial = Array(source[2...])
            let oldHead = source[4].id
            let older = olderMembers(source)
            let next = older + initial
            let host = Host(messages: initial, expandedRuns: [oldHead], defaults: defaults)
            defer { host.close() }
            let before = try native(host)
            XCTAssertNotNil(before.owner.nativeInstallation,
                "INSTRUMENT_INVALID: a healthy actual saved native owner is required")
            let initialBody = try XCTUnwrap(before.text.textStorage).string
            for part in readableParts(source) { XCTAssertFalse(initialBody.contains(part)) }
            let initialDetails = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(oldHead, messages: initial, newMarker: nil))
            let snapshot = try XCTUnwrap(SavedToolDetails.Fragment(messages: initialDetails, initialRecordID: oldHead))
            XCTAssertEqual(snapshot.allSourceIDs, initialDetails.map(\.id))
            let installed = host.installs
            host.replace(next, publication: 0)
            let after = try native(host, after: installed)
            XCTAssertTrue(after.text === before.text, "The update must use the existing native renderer")
            let body = try XCTUnwrap(after.text.textStorage).string
            XCTAssertFalse(body.contains(prependedSummary))
            for part in readableParts(source) { XCTAssertFalse(body.contains(part)) }
            XCTAssertEqual(occurrences("8 reasoning steps", in: body), 1)
            XCTAssertFalse(body.contains("Tool call:"), "Saved details must not expand tool noise in the main document")
            XCTAssertEqual(snapshot.allSourceIDs, initialDetails.map(\.id), "An open snapshot is immutable across prepend")
            XCTAssertFalse(snapshot.allSourceIDs.contains(older[0].id))
            let newRows = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(older[0].id, messages: next, newMarker: nil))
            let updated = try XCTUnwrap(SavedToolDetails.Fragment(messages: newRows, initialRecordID: older[0].id))
            XCTAssertEqual(updated.allSourceIDs, older.map(\.id) + initialDetails.map(\.id))
            let readable = updated.records.map { $0.excerpt ?? $0.summary }.joined(separator: "\n")
            XCTAssertEqual(occurrences(prependedSummary, in: readable), 1)
            for part in readableParts(source) { XCTAssertEqual(occurrences(part, in: readable), 1) }
            XCTAssertTrue(next.contains { $0.id == oldHead })
            XCTAssertEqual(next.first?.id, older[0].id)

            // Opposite: clearing every retained inline key leaves the same
            // compact saved body. Live inline expansion has separate controls.
            let collapsed = Host(messages: next, expandedRuns: [], defaults: defaults)
            defer { collapsed.close() }
            let closed = try native(collapsed)
            XCTAssertNotNil(closed.owner.nativeInstallation)
            let closedBody = try XCTUnwrap(closed.text.textStorage).string
            XCTAssertEqual(occurrences("8 reasoning steps", in: closedBody), 1)
            XCTAssertFalse(closedBody.contains(prependedSummary))
            for part in readableParts(source) { XCTAssertFalse(closedBody.contains(part)) }
        }
    }

    func testMountedPublicationRestoresOriginalSourceThroughNewFoldedRepresentative() throws {
        try withPrivateFixture { defaults, source in
            let initial = Array(source[2...])
            let originalSource = source[4].id
            let host = Host(messages: initial, expandedRuns: [], defaults: defaults)
            defer { host.close() }
            let before = try native(host)
            XCTAssertNotNil(before.owner.nativeInstallation,
                "INSTRUMENT_INVALID: actual folded install must qualify first")
            let scroll = try XCTUnwrap(before.text.enclosingScrollView)
            let initialRow = try sourceRow(originalSource, native: before)
            scroll.contentView.scroll(to: NSPoint(x: 0, y: initialRow.minY + 3))
            scroll.reflectScrolledClipView(scroll.contentView)
            let initialClip = scroll.contentView.bounds
            let anchor = try TranscriptReaderOracle.capture([initialRow],
                origin: initialClip.minY, height: initialClip.height)
            XCTAssertEqual(anchor.id, originalSource)
            let snapshot = try host.viewport.snapshotForAdoption()
            XCTAssertEqual(snapshot.evidence.anchorID, originalSource,
                "INSTRUMENT_INVALID: the reader must start on the original folded source header")
            XCTAssertNotNil(snapshot.sourceProjection)

            var boundary = source[23]
            boundary.id = UUID(); boundary.sourceID = "synthetic-older-assistant"; boundary.recordRevision = "r1"
            boundary.text = (0..<12).map { "Synthetic older assistant boundary line \($0)." }.joined(separator: "\n")
            let older = olderMembers(source)
            let next = [boundary] + older + initial
            XCTAssertLessThanOrEqual(next.count, HistoryReadingWindow.maximumPaintedRows)
            host.activate(browsing: true)
            try host.viewport.preparePublication(snapshot, nextIDs: next.map(\.id), nextPublication: 1)
            let installed = host.installs
            host.replace(next, publication: 1)
            let after = try native(host, after: installed)
            XCTAssertTrue(after.text === before.text)
            XCTAssertTrue(pumpUntil { !host.completions.isEmpty },
                "The real bounded native restore schedule must deliver its terminal result")
            let completion = try XCTUnwrap(host.completions.last)
            XCTAssertEqual(host.completions.count, 1)
            XCTAssertEqual(completion.0.presentation, host.presentation)
            XCTAssertEqual(completion.0.publication, 1)
            XCTAssertTrue(completion.1)
            XCTAssertTrue(host.failures.isEmpty)
            let finalRow = try sourceRow(originalSource, native: after)
            XCTAssertGreaterThan(abs(finalRow.minY - initialClip.minY - anchor.offset), 100,
                "INSTRUMENT_INVALID: retaining the old raw origin must fail this geometry")
            XCTAssertEqual(after.owner.ranges[originalSource], after.owner.ranges[older[0].id],
                "The original source must now share the newly painted older header")
            XCTAssertEqual(occurrences("8 reasoning steps", in: try XCTUnwrap(after.text.textStorage).string), 1)
            let finalClip = scroll.contentView.bounds
            XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor, rows: [finalRow],
                origin: finalClip.minY, height: finalClip.height, tolerance: 2),
                "Independent current TextKit measurement must preserve the original source UUID and offset")
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption())

            // The NEW installation must reject an unrelated assistant alias,
            // while its genuine ranges remain a healthy opposite afterward.
            let assistant = source[23].id
            let genuine = try XCTUnwrap(after.owner.ranges[assistant])
            let forged = try XCTUnwrap(after.owner.ranges[originalSource])
            XCTAssertNotEqual(genuine, forged)
            after.owner.ranges[assistant] = forged
            defer { after.owner.ranges[assistant] = genuine }
            XCTAssertThrowsError(try host.viewport.snapshotForAdoption())
            after.owner.ranges[assistant] = genuine
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption())
        }
    }

    func testActualInstalledBodyRejectsAttributeOnlyTamperAndReadoptsGenuineBody() throws {
        try withPrivateFixture { defaults, source in
            let host = Host(messages: source, expandedRuns: [], defaults: defaults)
            defer { host.close() }
            let actual = try native(host)
            let proof = try XCTUnwrap(actual.owner.nativeInstallation,
                "INSTRUMENT_INVALID: the genuine actual installed body must issue a native proof")
            let installation = try XCTUnwrap(actual.owner.sourceProjectionInstallation)
            let storage = try XCTUnwrap(actual.text.textStorage)
            let genuine = NSAttributedString(attributedString: storage)
            let genuineRanges = actual.owner.ranges
            XCTAssertGreaterThan(storage.length, 0)
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption(),
                "The same genuine renderer-owned body must qualify before tampering")
            let tamperedKern = NSNumber(value: 123)
            XCTAssertFalse((genuine.attribute(.kern, at: 0, effectiveRange: nil) as? NSNumber)?
                .isEqual(to: tamperedKern) == true)
            storage.addAttribute(.kern, value: tamperedKern, range: NSRange(location: 0, length: 1))
            defer { storage.setAttributedString(genuine) }
            XCTAssertEqual(storage.string, genuine.string, "Tamper changes attributes only")
            XCTAssertEqual(actual.owner.ranges, genuineRanges)
            XCTAssertEqual(storage.attribute(.kern, at: 0, effectiveRange: nil) as? NSNumber, tamperedKern,
                "INSTRUMENT_INVALID: the synthetic attribute tamper must reach actual NSTextStorage")
            XCTAssertThrowsError(try host.viewport.snapshotForAdoption(),
                "Equal text/ranges cannot waive a later attribute change to a sealed installation")

            host.viewport.disconnect(actual.text)
            actual.owner.connectHistory(actual.text, to: host.viewport)
            XCTAssertTrue(host.viewport.needsNativeReadoption)
            XCTAssertFalse(host.viewport.readoptNativeInstallation(proof, view: actual.text,
                owner: actual.owner, inputs: installation.inputs, key: installation.key))
            storage.setAttributedString(genuine)
            XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(genuine, storage),
                "INSTRUMENT_INVALID: restore the actual genuine body, including all original attributes")
            XCTAssertTrue(host.viewport.readoptNativeInstallation(proof, view: actual.text,
                owner: actual.owner, inputs: installation.inputs, key: installation.key),
                "An unchanged genuine body must remain the healthy readoption opposite")
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption())
        }
    }

}
