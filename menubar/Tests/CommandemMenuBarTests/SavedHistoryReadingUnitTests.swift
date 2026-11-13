import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SavedHistoryReadingUnitTests: XCTestCase {
    private func tools(_ count: Int) -> [CommandemChat.ChatMessage] {
        (0..<count).map { index in
            var value = CommandemChat.ChatMessage(role: "history_activity", text: index.isMultiple(of: 2) ? "" : "Owned output", historical: true)
            value.historyActivityKind = index.isMultiple(of: 2) ? "tool_call" : "tool_output"
            value.sourceID = "owned-\(index)"; value.recordRevision = "revision-\(index)"
            value.historyPartial = true; value.toolName = "owned_tool"; value.toolInput = "Owned input"
            return value
        }
    }
    private func link(_ text: NSAttributedString, id: UUID) -> (URL, Int)? {
        var result: (URL, Int)?
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { value, range, stop in
            guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == "toolrun", hit.id == id else { return }
            result = (url, range.location); stop.pointee = true
        }
        return result
    }
    func testActualSavedGroupRunLinkDeliversBoundedDetailsAndRetiresOnDismantle() throws {
        let source = tools(400), style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let built = TranscriptDoc.buildWithRanges(source, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [source[0].id]))
        XCTAssertTrue(built.text.string.contains("200 saved steps"))
        XCTAssertTrue(built.text.string.contains("View saved steps"))
        XCTAssertFalse(built.text.string.contains("Owned input"), "A retained inline expansion key must not bypass bounded details")
        XCTAssertNotNil(built.text.attribute(.link, at: 0, effectiveRange: nil), "The saved label itself is clickable")
        let actual = try XCTUnwrap(link(built.text, id: source[0].id))
        let coordinator = TranscriptDocView.Coordinator(), text = NSTextView()
        text.textStorage?.setAttributedString(built.text); text.delegate = coordinator
        var deliveries = 0, detail: SavedToolDetails.Fragment?
        coordinator.onToggleRun = { id in
            deliveries += 1
            guard let rows = TranscriptDoc.savedRunDetailsMessages(id, messages: source, newMarker: nil) else { return }
            detail = SavedToolDetails.Fragment(messages: rows, initialRecordID: id)
        }
        XCTAssertTrue(coordinator.textView(text, clickedOnLink: actual.0, at: actual.1))
        let fragment = try XCTUnwrap(detail)
        XCTAssertEqual(fragment.allSourceIDs, source.map(\.id))
        XCTAssertEqual(fragment.sourceRecordIDs, source.map(\.sourceID))
        var state = SavedToolDetails.State(fragment: fragment)
        XCTAssertEqual(state.visibleRecords.map(\.id), Array(source.prefix(40)).map(\.id))
        state.movePage(1)
        XCTAssertEqual(state.visibleRecords.map(\.id), Array(source[40..<80]).map(\.id))
        state.movePage(-1)
        XCTAssertEqual(state.visibleRecords.map(\.id), Array(source.prefix(40)).map(\.id))
        coordinator.markDismantled()
        XCTAssertTrue(coordinator.textView(text, clickedOnLink: actual.0, at: actual.1))
        XCTAssertEqual(deliveries, 1, "Retained AX/delegate links cannot open a retired source snapshot")
    }
    func testFoldedSavedReasoningDetailsStartsOnClickedReasoningPage() throws {
        var source = tools(400)
        for index in [201, 203] {
            source[index].historyActivityKind = "thinking"; source[index].toolInput = ""; source[index].text = "Owned reasoning \(index)"
        }
        let id = source[201].id
        let built = TranscriptDoc.buildWithRanges(source, style: .init(bodySize: 13, designName: "System"), newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [id]))
        XCTAssertFalse(built.text.string.contains("Owned reasoning"))
        XCTAssertNotNil(link(built.text, id: id))
        let rows = try XCTUnwrap(TranscriptDoc.savedRunDetailsMessages(id, messages: source, newMarker: nil))
        let fragment = try XCTUnwrap(SavedToolDetails.Fragment(messages: rows, initialRecordID: id))
        let state = SavedToolDetails.State(fragment: fragment)
        XCTAssertEqual(fragment.allSourceIDs, source.map(\.id))
        XCTAssertTrue(state.visibleRecords.contains { $0.id == id }, "A reasoning link opens its relevant page, not the first200 tool records")
        XCTAssertEqual(Set(built.ranges.keys), Set(source.map(\.id)))
    }
    func testWholeUnitSelectorRetainsAllAliasesAndRejectsUnsealedLargeWindow() throws {
        let source = tools(400), earlier = CommandemChat.ChatMessage(role: "user", text: "Owned earlier conversation", historical: true)
        let built = TranscriptDoc.buildWithRanges(source, style: .init(bodySize: 13, designName: "System"), newMarker: nil)
        let token = HistoryReadingWindow.Token(presentation: UUID(), publication: 0, interaction: 0)
        var evidence = HistoryReadingWindow.Evidence(token: token, currentIDs: source.map(\.id), anchorID: source[0].id,
            visibleIDs: [source[0].id], requiredCoverageIDs: [source[0].id], protectedIDs: [source[399].id],
            provenAboveViewport: [], provenBelowViewport: [], coverageComplete: true)
        evidence.sourceProjection = built.sourceProjection
        let ordered = SavedHistoryReadingUnits.entries([earlier] + source)
        switch HistoryReadingWindow.select(ordered: ordered, direction: .older, evidence: evidence, currentToken: token,
            hasUnloadedBefore: false, hasUnloadedAfter: false) {
        case .failure(let failure): XCTFail("GROUP_SELECTOR_REFUSED: \(failure)")
        case .success(let result):
            XCTAssertEqual(result.ids, [earlier.id] + source.map(\.id))
            XCTAssertEqual(result.anchorID, source[0].id)
            XCTAssertTrue(result.ids.contains(source[399].id))
        }
        evidence.sourceProjection = nil
        if case .success = HistoryReadingWindow.select(ordered: ordered, direction: .older, evidence: evidence, currentToken: token,
            hasUnloadedBefore: false, hasUnloadedAfter: false) { XCTFail("Unsealed raw400 window gained folded authority") }
    }
    func testCustomBudgetRawPolicyAndFastFirstPaintOpposeFoldAssumptions() {
        let source = tools(400), entries = SavedHistoryReadingUnits.entries(source)
        XCTAssertNil(SavedHistoryReadingUnits.window(entries, newest: true, budget: 100))
        XCTAssertEqual(SavedHistoryReadingUnits.window(entries, newest: true, budget: 12_000), 0..<400)
        XCTAssertNil(SavedHistoryReadingUnits.window(entries, newest: true, unitLimit: 0))
        var rawStyle = TranscriptDoc.Style(bodySize: 13, designName: "System"); rawStyle.foldSteps = false
        XCTAssertFalse(TranscriptDoc.HistoryRenderInputs(messages: source, style: rawStyle, marker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [])).fitsNativeReadingBudget)
        let initial = ChatHistoryTranscriptPolicy.messages(saved: nil, latest: source, fastFirstPaint: true, firstPaintCount: 12)
        XCTAssertEqual(initial.map(\.id), Array(source.suffix(12)).map(\.id))
        let reading = ChatHistoryTranscriptPolicy.messages(saved: source, latest: [], fastFirstPaint: true, firstPaintCount: 12)
        XCTAssertEqual(reading.map(\.id), source.map(\.id), "Reading windows do not take the legacy first-paint slice")
    }
    func testInitialFoldOffKeepsRawTailWhileFoldOnAdmitsWholeSourceUnit() throws {
        guard TestPrefsOverride.active == nil else { return XCTFail("INSTRUMENT_INVALID: private default owner required") }
        let suite = "commandem.saved-unit.initial-policy." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let source = tools(400)
        defaults.set(false, forKey: ChatAppearancePrefs.foldStepsKey)
        XCTAssertEqual(ChatTranscriptView.visibleCount(source), 400,
            "The default document renderer keeps its explicit compact saved-source policy")
        XCTAssertEqual(ChatTranscriptView.visibleCount(source, compactSavedActivities: false), 60,
            "An unfolded AppKit renderer must retain the raw row budget")
        defaults.set(true, forKey: ChatAppearancePrefs.foldStepsKey)
        XCTAssertEqual(ChatTranscriptView.visibleCount(source, compactSavedActivities: true), 400)
        let nonSource = (0..<80).map { _ in CommandemChat.ChatMessage(role: "tool", text: "Owned live row") }
        XCTAssertEqual(ChatTranscriptView.visibleCount(nonSource), 60, "Live/raw row ceiling is unchanged")
    }
    private struct NativePayload {
        var messages: [CommandemChat.ChatMessage]
        var publication: UInt64 = 0
        var reserve: ChatHistoryViewport.ReadingReserve?
    }
    private final class NativeModel: ObservableObject {
        @Published var payload: NativePayload
        var installs = 0
        init(_ messages: [CommandemChat.ChatMessage]) { payload = .init(messages: messages) }
    }
    private struct NativeRoot: View {
        @ObservedObject var model: NativeModel
        let viewport: ChatHistoryViewport
        let presentation: UUID
        var body: some View {
            ScrollView {
                TranscriptDocView(messages: model.payload.messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                    historyViewport: viewport, historyPublication: model.payload.publication, historyPresentation: presentation,
                    onInstalledHistoryDocument: { _, _, _ in model.installs += 1 }, historyUnfoldToolRuns: false,
                    historyReadingReserve: model.payload.reserve)
                    .frame(maxWidth: .infinity)
            }
        }
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func until(_ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(3)
        while !condition(), Date() < end { RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01))) }
        return condition()
    }
    func testActualNativeFourHundredAliasesMoveOlderWithRetainedSourceSeal() throws {
        guard TestPrefsOverride.active == nil, !AutoScrollLiveProbe.enabled else {
            return XCTFail("INSTRUMENT_INVALID: isolated native defaults required")
        }
        _ = NSApplication.shared
        let originalKey = NSApp.keyWindow
        let suite = "commandem.saved-unit.native." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let source = tools(400), model = NativeModel(source), viewport = ChatHistoryViewport(), presentation = UUID()
        let hosting = NSHostingView(rootView: AnyView(EmptyView()))
        hosting.frame = NSRect(x: 0, y: 0, width: 640, height: 300)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        var restores: [(HistoryReadingWindow.Token, Bool)] = []
        var callbacks = ChatHistoryViewport.Callbacks()
        callbacks.reserveIntent = { _ in true }
        callbacks.restored = { restores.append(($0, $1)) }
        viewport.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        defer {
            hosting.rootView = AnyView(EmptyView()); window.contentView = nil; window.orderOut(nil)
            viewport.deactivate(); window.close()
            XCTAssertTrue(NSApp.keyWindow === originalKey, "Owned offscreen qualification must not take owner focus")
        }
        hosting.rootView = AnyView(NativeRoot(model: model, viewport: viewport, presentation: presentation).defaultAppStorage(defaults))
        window.contentView = hosting; window.setIsVisible(true); hosting.layoutSubtreeIfNeeded()
        XCTAssertTrue(until { model.installs > 0 }, "Actual source400 document must install")
        let candidates = descendants(hosting).compactMap { $0 as? NSTextView }.filter { $0.delegate is TranscriptDocView.Coordinator }
        XCTAssertEqual(candidates.count, 1)
        let text = try XCTUnwrap(candidates.first), owner = try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        XCTAssertEqual(owner.historyMessageIDs, source.map(\.id))
        XCTAssertNotNil(owner.sourceProjectionInstallation, "SOURCE400_NATIVE_SEAL_MISSING")
        let before = try viewport.snapshotForAdoption()
        XCTAssertEqual(before.sourceProjection?.allSourceIDs, source.map(\.id))
        XCTAssertEqual(before.sourceProjection?.orderedPaintedRepresentativeIDs.count, 1)
        viewport.activate(presentation: presentation, browsing: true, isPresented: { true }, callbacks: callbacks)
        let snapshot = try viewport.snapshotForAdoption()
        let earlier = CommandemChat.ChatMessage(role: "user", text: "Owned earlier conversation", historical: true)
        let ordered = SavedHistoryReadingUnits.entries([earlier] + source)
        let result = HistoryReadingWindow.select(ordered: ordered, direction: .older, evidence: snapshot.evidence,
            currentToken: snapshot.evidence.token, hasUnloadedBefore: false, hasUnloadedAfter: false)
        guard case .success(let selection) = result else { return XCTFail("NATIVE400_SELECTOR_REFUSED: \(result)") }
        XCTAssertEqual(selection.ids, [earlier.id] + source.map(\.id))
        let reserve = try viewport.readingReserve(for: snapshot)
        try viewport.preparePublication(snapshot, nextIDs: selection.ids, nextPublication: 1)
        model.payload = .init(messages: [earlier] + source, publication: 1, reserve: reserve)
        XCTAssertTrue(until { restores.contains { $0.0.publication == 1 } }, "Actual native older publication must close its finite restore")
        XCTAssertEqual(restores.filter { $0.0.publication == 1 }.map { $0.1 }, [true])
        XCTAssertEqual(owner.historyMessageIDs, selection.ids)
        XCTAssertEqual(Set(owner.ranges.keys), Set(selection.ids))
        let after = try viewport.snapshotForAdoption()
        XCTAssertEqual(after.sourceProjection?.allSourceIDs, selection.ids)
        XCTAssertTrue(after.sourceProjection !== before.sourceProjection)
        XCTAssertEqual(after.evidence.token.publication, 1)
    }

}
