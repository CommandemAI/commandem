import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Real mounted renderer/projection controls. No test constructs a native
/// installation, sets trust, or fabricates row rectangles or source membership.
@MainActor
final class ChatHistoryNativeProjectionTests: XCTestCase {
    private struct WireFixture: Decodable {
        let rows: [HistoryPageWire.Row]
        enum CodingKeys: String, CodingKey { case rows = "wire_rows" }
    }
    private struct Root: View {
        let messages: [CommandemChat.ChatMessage]
        let expandedRuns: Set<UUID>
        let viewport: ChatHistoryViewport
        let presentation: UUID
        let installed: () -> Void
        var topInset: CGFloat = 0
        var declaredInset: CGFloat = 0
        var body: some View {
            ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100",
                    fontDesignName: "System", newMarker: nil,
                    expandedRuns: expandedRuns, onToggleRun: nil,
                    historyViewport: viewport, historyPresentation: presentation,
                    onInstalledHistoryDocument: { _, _, _ in installed() },
                    historyUnfoldToolRuns: false, historyLeadingInset: declaredInset)
                    .frame(maxWidth: .infinity)
                    .padding(.top, topInset)
            }
        }
    }
    @MainActor private final class Host {
        let messages: [CommandemChat.ChatMessage]
        let expandedRuns: Set<UUID>
        let viewport = ChatHistoryViewport()
        let hosting: NSHostingView<AnyView>
        let window: NSWindow
        var installs = 0
        var admitted: [ChatHistoryViewport.Snapshot] = []
        var refused: [ChatHistoryViewport.Failure] = []
        init(messages: [CommandemChat.ChatMessage], expandedRuns: Set<UUID>, defaults: UserDefaults,
             height: CGFloat = 96, topInset: CGFloat = 0, declaredInset: CGFloat = 0) {
            self.messages = messages; self.expandedRuns = expandedRuns
            hosting = NSHostingView(rootView: AnyView(EmptyView()))
            hosting.frame = NSRect(x: 0, y: 0, width: 640, height: height)
            window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            var callbacks = ChatHistoryViewport.Callbacks()
            callbacks.reserveIntent = { _ in true }
            callbacks.admitted = { [weak self] _, value in self?.admitted.append(value) }
            callbacks.unavailable = { [weak self] value in self?.refused.append(value) }
            let presentation = UUID()
            viewport.activate(presentation: presentation, browsing: false,
                isPresented: { true }, callbacks: callbacks)
            hosting.rootView = AnyView(Root(messages: messages, expandedRuns: expandedRuns,
                viewport: viewport, presentation: presentation, installed: { [weak self] in self?.installs += 1 },
                topInset: topInset, declaredInset: declaredInset)
                .defaultAppStorage(defaults))
            window.contentView = hosting
            window.setIsVisible(true)
            hosting.layoutSubtreeIfNeeded()
        }
        func close() {
            hosting.rootView = AnyView(EmptyView())
            window.contentView = nil
            window.orderOut(nil)
            viewport.deactivate()
            window.close()
        }
    }
    private struct Native {
        let text: NSTextView
        let coordinator: TranscriptDocView.Coordinator
        let inputs: TranscriptDoc.HistoryRenderInputs
        let key: Int
    }
    private func fixture() throws -> [CommandemChat.ChatMessage] {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let wire = try JSONDecoder().decode(WireFixture.self,
            from: Data(contentsOf: root.appendingPathComponent("testdata/chat-history-real-sequence.json")))
        return try ChatHistoryRows.messages(wire.rows, preserving: [])
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private func pumpUntil(_ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(3)
        while !condition(), Date() < end {
            RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01)))
        }
        return condition()
    }
    private func native(_ host: Host) throws -> Native {
        let installed = pumpUntil { host.installs > 0 }
        XCTAssertTrue(installed, "INSTRUMENT_INVALID: actual representable must install before measuring")
        let candidates = descendants(host.hosting).compactMap { $0 as? NSTextView }.filter {
            !$0.isEditable && $0.delegate is TranscriptDocView.Coordinator
        }
        XCTAssertEqual(candidates.count, 1)
        let text = try XCTUnwrap(candidates.first)
        let owner = try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        #if DEBUG
        let phases = ["projection": owner.sourceProjectionInstallationPhaseForTesting,
                      "projectionMatch": owner.sourceProjectionMatchPhaseForTesting,
                      "native": owner.nativeInstallationPhaseForTesting,
                      "nativeMatch": owner.nativeDocumentMatchPhaseForTesting]
        if let data = try? JSONSerialization.data(withJSONObject: phases, options: [.sortedKeys]),
           let line = String(data: data, encoding: .utf8) { print("NATIVE_PROJECTION_PHASES " + line) }
        if let facts = owner.sourceProjectionBodyDifferenceForTesting,
           let data = try? JSONEncoder().encode(facts),
           let line = String(data: data, encoding: .utf8) { print("NATIVE_PROJECTION_BODY_FACTS " + line) }
        #endif
        let storage = try XCTUnwrap(text.textStorage)
        let style = try XCTUnwrap(owner.lastStyle)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [],
            expandedRuns: host.expandedRuns)
        let expected = TranscriptDoc.buildWithRanges(host.messages, style: style,
            newMarker: nil, policy: policy)
        XCTAssertEqual(storage.string, expected.text.string)
        XCTAssertEqual(owner.ranges, expected.ranges)
        XCTAssertEqual(owner.historyMessageIDs, host.messages.map(\.id))
        XCTAssertEqual(Set(owner.ranges.keys), Set(owner.historyMessageIDs))
        let inputs = TranscriptDoc.HistoryRenderInputs(messages: host.messages,
            style: style, marker: nil, policy: policy)
        XCTAssertTrue(inputs.fitsNativeReadingBudget)
        return Native(text: text, coordinator: owner, inputs: inputs, key: owner.key)
    }
    private func withPrivateDefaults(_ body: (UserDefaults, [CommandemChat.ChatMessage]) throws -> Void) throws {
        guard TestPrefsOverride.active == nil, !AutoScrollLiveProbe.enabled else {
            XCTFail("INSTRUMENT_INVALID: private native test defaults required")
            return
        }
        _ = NSApplication.shared
        let suite = "commandem.history.native-projection." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let messages = try fixture()
        XCTAssertEqual(messages.count, 25)
        XCTAssertEqual(Set(messages.map(\.sourceID)).count, 25)
        XCTAssertTrue(messages.allSatisfy { !$0.sourceID.isEmpty && !$0.recordRevision.isEmpty })
        try body(defaults, messages)
    }
    private func aliasCount(_ native: Native) -> Int {
        let ranges = native.coordinator.ranges.values.map { "\($0.location):\($0.length)" }
        return ranges.count - Set(ranges).count
    }
    private func measuredRows(_ native: Native) throws -> [TranscriptReaderOracle.Row] {
        let scroll = try XCTUnwrap(native.text.enclosingScrollView)
        let document = try XCTUnwrap(scroll.documentView)
        let rows = ReadingAnchor.docRows(tv: native.text,
            ranges: native.coordinator.ranges, document: document)
        XCTAssertEqual(Set(rows.map(\.id)), Set(native.coordinator.historyMessageIDs))
        XCTAssertTrue(rows.allSatisfy { $0.minY.isFinite && $0.maxY.isFinite && $0.maxY > $0.minY })
        let clip = scroll.contentView.bounds
        XCTAssertGreaterThanOrEqual(rows.map(\.maxY).max() ?? -.infinity, clip.maxY,
            "INSTRUMENT_INVALID: this short viewport must isolate aliases from the separate underfill defect")
        return rows
    }

    func testRendererOwnedLeadingInsetAdmitsActualZeroOriginButUnownedGapsRefuse() throws {
        try withPrivateDefaults { defaults, source in
            let baseline = Host(messages: source, expandedRuns: [], defaults: defaults)
            defer { baseline.close() }
            _ = try native(baseline)
            XCTAssertNoThrow(try baseline.viewport.snapshotForAdoption(),
                "INSTRUMENT_INVALID: the same installed source must admit without a top gap")

            let owned = Host(messages: source, expandedRuns: [], defaults: defaults,
                topInset: Space.md, declaredInset: Space.md)
            defer { owned.close() }
            let value = try native(owned)
            let scroll = try XCTUnwrap(value.text.enclosingScrollView)
            let document = try XCTUnwrap(scroll.documentView)
            let frame = value.text.convert(value.text.bounds, to: document)
            XCTAssertEqual(scroll.contentView.bounds.minY, 0, accuracy: 0.001)
            XCTAssertEqual(frame.minY, document.bounds.minY + Space.md, accuracy: 0.001,
                "INSTRUMENT_INVALID: measure the renderer's actual owned top padding")
            XCTAssertGreaterThan(frame.maxY, scroll.contentView.bounds.maxY,
                "INSTRUMENT_INVALID: this is a leading gap, not a wholly visible short document")
            let installation = try XCTUnwrap(value.coordinator.sourceProjectionInstallation)
            XCTAssertEqual(installation.readingGeometry(view: value.text, document: document)?.leadingStart,
                Double(document.bounds.minY))
            XCTAssertNoThrow(try owned.viewport.snapshotForAdoption(),
                "OWNED_TOP_INSET: real clip zero must admit the renderer-owned 12-point padding")

            // The same numeric gap without a renderer declaration is not owned.
            let unowned = Host(messages: source, expandedRuns: [], defaults: defaults,
                topInset: Space.md, declaredInset: 0)
            defer { unowned.close() }
            let other = try native(unowned)
            let otherScroll = try XCTUnwrap(other.text.enclosingScrollView)
            let otherDocument = try XCTUnwrap(otherScroll.documentView)
            XCTAssertEqual(other.text.convert(other.text.bounds, to: otherDocument).minY,
                otherDocument.bounds.minY + Space.md, accuracy: 0.001)
            XCTAssertNil(other.coordinator.sourceProjectionInstallation?
                .readingGeometry(view: other.text, document: otherDocument)?.leadingStart)
            XCTAssertThrowsError(try unowned.viewport.snapshotForAdoption()) {
                XCTAssertEqual($0 as? ChatHistoryViewport.Failure, .incompleteCoverage)
            }

            // Keep the genuine seal but move only this owned native frame.
            // A declaration cannot authorize a different/middle-document hole.
            let original = value.text.frame
            let parent = try XCTUnwrap(value.text.superview)
            let zero = parent.convert(NSPoint.zero, from: document)
            let shifted = parent.convert(NSPoint(x: 0, y: Space.md), from: document)
            value.text.setFrameOrigin(NSPoint(x: original.minX + shifted.x - zero.x,
                y: original.minY + shifted.y - zero.y))
            defer { value.text.setFrameOrigin(original.origin) }
            XCTAssertEqual(value.text.convert(value.text.bounds, to: document).minY,
                frame.minY + Space.md, accuracy: 0.001)
            XCTAssertNil(installation.readingGeometry(view: value.text, document: document)?.leadingStart)
            XCTAssertThrowsError(try owned.viewport.snapshotForAdoption()) {
                XCTAssertEqual($0 as? ChatHistoryViewport.Failure, .incompleteCoverage)
            }
        }
    }

    func testActualFoldedRendererAliasesAdmitSnapshotAndOlderIntent() throws {
        try withPrivateDefaults { defaults, source in
            let host = Host(messages: source, expandedRuns: [], defaults: defaults)
            defer { host.close() }
            let value = try native(host)
            _ = try measuredRows(value)
            XCTAssertGreaterThan(aliasCount(value), 0)
            XCTAssertEqual(value.coordinator.ranges[source[2].id], value.coordinator.ranges[source[5].id])
            XCTAssertEqual(value.coordinator.ranges[source[4].id], value.coordinator.ranges[source[22].id])
            let earlierThinking = try XCTUnwrap(value.coordinator.ranges[source[4].id])
            let laterTool = try XCTUnwrap(value.coordinator.ranges[source[5].id])
            XCTAssertLessThan(laterTool.location, earlierThinking.location,
                "The real shape includes nonconsecutive aliases that move backwards in source order")
            XCTAssertNotNil(value.coordinator.nativeInstallation,
                "RED: actual renderer-owned fold aliases must mint the ordinary native installation proof")
            let snapshot = try? host.viewport.snapshotForAdoption()
            XCTAssertNotNil(snapshot,
                "RED: real fold membership must be admitted without pretending every source is a distinct painted block")
            if let snapshot {
                XCTAssertEqual(snapshot.evidence.currentIDs, source.map(\.id))
                XCTAssertTrue(Set(source.map(\.id)).contains(snapshot.evidence.anchorID))
            }
            host.viewport.requestOlder()
            XCTAssertEqual(host.admitted.count, 1)
            XCTAssertTrue(host.refused.isEmpty)
        }
    }

    func testWhollyVisibleProvenNativeDocumentAdmitsButPartialFramesRefuse() throws {
        try withPrivateDefaults { defaults, source in
            let host = Host(messages: source, expandedRuns: [], defaults: defaults, height: 1000)
            defer { host.close() }
            let value = try native(host)
            let scroll = try XCTUnwrap(value.text.enclosingScrollView)
            let document = try XCTUnwrap(scroll.documentView)
            let clip = scroll.contentView
            let original = clip.bounds
            let nativeFrame = value.text.convert(value.text.bounds, to: document)
            XCTAssertGreaterThan(nativeFrame.height, 0)
            XCTAssertLessThan(nativeFrame.height, original.height)
            XCTAssertGreaterThanOrEqual(nativeFrame.minY, original.minY)
            XCTAssertLessThanOrEqual(nativeFrame.maxY, original.maxY)
            XCTAssertNotNil(value.coordinator.sourceProjectionInstallation)
            let full = try host.viewport.snapshotForAdoption()
            XCTAssertNotNil(full.sourceProjection)
            XCTAssertEqual(full.evidence.currentIDs, source.map(\.id))
            // Move only this test's owned native view; NSClipView clamps
            // impossible origins in an underfilled document. Measure actual
            // frames before requiring either partial-coverage refusal.
            let originalFrame = value.text.frame
            let parent = try XCTUnwrap(value.text.superview)
            func moveNativeFrame(byDocumentY delta: CGFloat) {
                // Translate a document-space vector through the actual view
                // transform; the native parent may have the opposite flip.
                let zero = parent.convert(NSPoint.zero, from: document)
                let translated = parent.convert(NSPoint(x: 0, y: delta), from: document)
                value.text.setFrameOrigin(NSPoint(x: originalFrame.minX + translated.x - zero.x,
                    y: originalFrame.minY + translated.y - zero.y))
            }
            moveNativeFrame(byDocumentY: original.minY - nativeFrame.minY - 1)
            let partialTop = value.text.convert(value.text.bounds, to: document)
            XCTAssertEqual(partialTop.minY, original.minY - 1, accuracy: 0.001)
            XCTAssertThrowsError(try host.viewport.snapshotForAdoption()) {
                XCTAssertEqual($0 as? ChatHistoryViewport.Failure, .incompleteCoverage)
            }
            moveNativeFrame(byDocumentY: original.maxY - nativeFrame.maxY + 1)
            let partialBottom = value.text.convert(value.text.bounds, to: document)
            XCTAssertEqual(partialBottom.maxY, original.maxY + 1, accuracy: 0.001)
            XCTAssertThrowsError(try host.viewport.snapshotForAdoption()) {
                XCTAssertEqual($0 as? ChatHistoryViewport.Failure, .incompleteCoverage)
            }
            value.text.setFrameOrigin(originalFrame.origin)
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption())
        }
    }

    func testForgedAssistantAliasRefusesButGenuineExpandedOwnerStillReadopts() throws {
        try withPrivateDefaults { defaults, source in
            // Saved groups stay compact even when their IDs are in expandedRuns;
            // their excerpts now open in bounded details. The genuine mounted
            // owner must still issue a proof, so the forged-alias negative cannot
            // pass merely because all folded projections are refused.
            let host = Host(messages: source, expandedRuns: Set(source.map(\.id)), defaults: defaults)
            defer { host.close() }
            let value = try native(host)
            _ = try measuredRows(value)
            XCTAssertGreaterThan(aliasCount(value), 0,
                "Saved groups remain compact under the inline expansion policy")
            XCTAssertEqual(value.coordinator.ranges[source[4].id], value.coordinator.ranges[source[22].id],
                "Genuine saved reasoning members share their renderer-owned group range")
            let proof = try XCTUnwrap(value.coordinator.nativeInstallation,
                "INSTRUMENT_INVALID: healthy compact native owner must issue a genuine proof")
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption())
            let sourceID = source[1].id // actual assistant boundary, not a reasoning member
            let genuine = try XCTUnwrap(value.coordinator.ranges[sourceID])
            let forged = try XCTUnwrap(value.coordinator.ranges[source[4].id])
            XCTAssertNotEqual(genuine, forged)
            value.coordinator.ranges[sourceID] = forged
            defer { value.coordinator.ranges[sourceID] = genuine }
            XCTAssertEqual(Set(value.coordinator.ranges.keys), Set(source.map(\.id)))
            XCTAssertThrowsError(try host.viewport.snapshotForAdoption(),
                "Positive in-bounds equal ranges are insufficient: the assistant is not a member of this reasoning block")
            host.viewport.disconnect(value.text)
            value.coordinator.connectHistory(value.text, to: host.viewport)
            XCTAssertTrue(host.viewport.needsNativeReadoption)
            XCTAssertFalse(host.viewport.readoptNativeInstallation(proof, view: value.text,
                owner: value.coordinator, inputs: value.inputs, key: value.key))
            value.coordinator.ranges[sourceID] = genuine
            XCTAssertTrue(host.viewport.readoptNativeInstallation(proof, view: value.text,
                owner: value.coordinator, inputs: value.inputs, key: value.key),
                "The same real owner's unchanged renderer ranges must remain a healthy opposite")
            XCTAssertNoThrow(try host.viewport.snapshotForAdoption())
            XCTAssertTrue(host.admitted.isEmpty)
        }
    }

    func testForeignActualNativeProofRefusesAndOwnActualProofReadopts() throws {
        try withPrivateDefaults { defaults, source in
            let expanded = Set(source.map(\.id))
            let a = Host(messages: source, expandedRuns: expanded, defaults: defaults)
            let b = Host(messages: source, expandedRuns: expanded, defaults: defaults)
            defer { b.close(); a.close() }
            let own = try native(a), foreign = try native(b)
            let ownProof = try XCTUnwrap(own.coordinator.nativeInstallation)
            let foreignProof = try XCTUnwrap(foreign.coordinator.nativeInstallation)
            XCTAssertNoThrow(try a.viewport.snapshotForAdoption())
            XCTAssertNoThrow(try b.viewport.snapshotForAdoption())
            a.viewport.disconnect(own.text)
            own.coordinator.connectHistory(own.text, to: a.viewport)
            XCTAssertTrue(a.viewport.needsNativeReadoption)
            XCTAssertFalse(a.viewport.readoptNativeInstallation(foreignProof, view: own.text,
                owner: own.coordinator, inputs: own.inputs, key: own.key),
                "Equal source IDs/body/ranges do not transfer native ownership authority")
            XCTAssertTrue(a.viewport.readoptNativeInstallation(ownProof, view: own.text,
                owner: own.coordinator, inputs: own.inputs, key: own.key))
            XCTAssertNoThrow(try a.viewport.snapshotForAdoption())
            XCTAssertTrue(a.admitted.isEmpty && b.admitted.isEmpty)
        }
    }
}
