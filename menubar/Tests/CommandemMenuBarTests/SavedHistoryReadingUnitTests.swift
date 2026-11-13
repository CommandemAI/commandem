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
    /// The shipped look: the run expands in place inside its reading allowance, and the reader link under it
    /// delivers the same bounded details (and retires on dismantle) that the legacy label did.
    func testShippedSavedGroupExpandsBoundedAndItsReaderLinkDeliversBoundedDetails() throws {
        let source = tools(400), style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let closed = TranscriptDoc.buildWithRanges(source, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(closed.text.string.contains("200 saved steps") && closed.text.string.contains("Show steps"))
        XCTAssertFalse(closed.text.string.contains("Owned input"))
        let built = TranscriptDoc.buildWithRanges(source, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [source[0].id]))
        XCTAssertTrue(built.text.string.contains("Owned input"), "saved steps expand in the chat")
        XCTAssertLessThanOrEqual(built.text.length, SavedHistoryReadingUnits.foldedRunAllowance,
                                 "four hundred records never outgrow one folded run's reading allowance")
        XCTAssertTrue(built.text.string.contains("Show all 200 in a window"), "400 paired call/output records are 200 saved steps")
        var reader: (URL, Int)?
        built.text.enumerateAttribute(.link, in: NSRange(location: 0, length: built.text.length)) { value, range, stop in
            guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == "toolrunwindow",
                  hit.id == source[0].id else { return }
            reader = (url, range.location); stop.pointee = true
        }
        let actual = try XCTUnwrap(reader)
        let coordinator = TranscriptDocView.Coordinator(), text = NSTextView()
        text.textStorage?.setAttributedString(built.text); text.delegate = coordinator
        var deliveries = 0, detail: SavedToolDetails.Fragment?
        coordinator.onToggleRun = { id in
            deliveries += 1
            // The transcript's own handler: only a reader click reaches the details rows.
            guard let rows = TranscriptDoc.legacyWindowRows(id, messages: source, newMarker: nil) else { return }
            detail = SavedToolDetails.Fragment(messages: rows, initialRecordID: TranscriptDoc.runClickTarget(id, messages: source))
        }
        XCTAssertTrue(coordinator.textView(text, clickedOnLink: actual.0, at: actual.1))
        let fragment = try XCTUnwrap(detail, "the reader link must reach the bounded details")
        XCTAssertEqual(fragment.allSourceIDs, source.map(\.id))
        XCTAssertEqual(SavedToolDetails.State(fragment: fragment).visibleRecords.map(\.id), Array(source.prefix(40)).map(\.id))
        let fold = try XCTUnwrap(link(built.text, id: source[0].id))
        detail = nil
        XCTAssertTrue(coordinator.textView(text, clickedOnLink: fold.0, at: fold.1))
        XCTAssertNil(detail, "the fold link toggles in place and opens no reader")
        coordinator.markDismantled()
        XCTAssertTrue(coordinator.textView(text, clickedOnLink: actual.0, at: actual.1))
        XCTAssertEqual(deliveries, 2, "Retained links cannot open a retired source snapshot")
    }

    /// The legacy look (`ThinkLookVariant.today`): the saved label opens the reader and nothing expands inline.
    func testActualSavedGroupRunLinkDeliversBoundedDetailsAndRetiresOnDismantle() throws {
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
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
            detail = SavedToolDetails.Fragment(messages: rows, initialRecordID: TranscriptDoc.runClickTarget(id, messages: source))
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
        // Shipped: the reasoning expands in place, bounded, with the reader one link away.
        let inline = TranscriptDoc.buildWithRanges(source, style: .init(bodySize: 13, designName: "System"), newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [id]))
        XCTAssertTrue(inline.text.string.contains("Owned reasoning 201") && inline.text.string.contains("Owned reasoning 203"))
        XCTAssertTrue(inline.text.string.contains("Show all"), inline.text.string)
        var inlineReader: (URL, Int)?
        inline.text.enumerateAttribute(.link, in: NSRange(location: 0, length: inline.text.length)) { value, range, stop in
            guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == "toolrunwindow" else { return }
            inlineReader = (url, range.location); stop.pointee = true
        }
        let inlineLink = try XCTUnwrap(inlineReader, "the inline expansion carries a reader link")
        let inlineCoordinator = TranscriptDocView.Coordinator(), inlineText = NSTextView()
        inlineText.textStorage?.setAttributedString(inline.text); inlineText.delegate = inlineCoordinator
        var inlineDetail: SavedToolDetails.Fragment?
        inlineCoordinator.onToggleRun = { clicked in
            guard let rows = TranscriptDoc.legacyWindowRows(clicked, messages: source, newMarker: nil) else { return }
            inlineDetail = SavedToolDetails.Fragment(messages: rows, initialRecordID: TranscriptDoc.runClickTarget(clicked, messages: source))
        }
        XCTAssertTrue(inlineCoordinator.textView(inlineText, clickedOnLink: inlineLink.0, at: inlineLink.1))
        let inlineFragment = try XCTUnwrap(inlineDetail, "the shipped reader link must reach the bounded details")
        XCTAssertTrue(SavedToolDetails.State(fragment: inlineFragment).visibleRecords.contains { $0.id == id },
                      "the shipped reader opens on the clicked reasoning page")
        // Legacy: nothing inline; the label opens the reader on the clicked record's page (below).
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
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
        #if DEBUG
        var measureSequence = 0, measurementOverflow = false
        var measurementTail: [[String: Any]] = []
        var firstZeroMeasurement: [String: Any]?
        let priorMeasurement = owner.historyMeasurementForTesting
        owner.historyMeasurementForTesting = { observation in
            measureSequence += 1
            var row = observation; row["sequence"] = measureSequence
            if firstZeroMeasurement == nil, let height = row["body_height"] as? Double, height == 0 {
                firstZeroMeasurement = row
            }
            if measurementTail.count == 8 { measurementTail.removeFirst(); measurementOverflow = true }
            measurementTail.append(row)
        }
        defer { owner.historyMeasurementForTesting = priorMeasurement }
        #endif
        XCTAssertEqual(owner.historyMessageIDs, source.map(\.id))
        XCTAssertNotNil(owner.sourceProjectionInstallation, "SOURCE400_NATIVE_SEAL_MISSING")
        // Passive stage receipts only: do not force layout, validate a seal,
        // capture pixels, wait longer or change any acceptance predicate.
        func receipt(_ phase: String, _ outcome: String, error: String? = nil) {
            func finite(_ value: CGFloat) -> Any { value.isFinite ? Double(value) as Any : NSNull() }
            func rect(_ value: NSRect) -> [String: Any] {
                ["x": finite(value.minX), "y": finite(value.minY),
                 "width": finite(value.width), "height": finite(value.height)]
            }
            let installation = owner.sourceProjectionInstallation
            let scroll = text.enclosingScrollView
            let candidates = descendants(hosting).compactMap { $0 as? NSTextView }
                .filter { $0.delegate is TranscriptDocView.Coordinator }
            var facts: [String: Any] = ["phase": phase, "outcome": outcome,
                "installs": model.installs, "payload_publication": model.payload.publication,
                "viewport_publication": viewport.currentToken.map { String($0.publication) } ?? "nil",
                "expected_count": model.payload.messages.count, "installed_count": owner.historyMessageIDs.count,
                "installed_ids_match_payload": owner.historyMessageIDs == model.payload.messages.map(\.id),
                "source_present": installation != nil, "source_count": installation?.projection.allSourceIDs.count ?? -1,
                "source_publication": installation.map { String($0.publication) } ?? "nil",
                "source_owner_equal": installation?.owner === owner,
                "source_view_equal": installation?.view === text,
                "source_storage_equal": installation?.storage === text.textStorage,
                "viewport_owner_equal": owner.historyViewport === viewport, "dismantled": owner.dismantled,
                "bootstrap_receipt_present": owner.nativeInstallation != nil,
                "text_owned_window": text.window === window, "text_has_superview": text.superview != nil,
                "text_frame": rect(text.frame), "text_bounds": rect(text.bounds),
                "text_visible_rect": rect(text.visibleRect), "text_storage_length": text.textStorage?.length ?? -1,
                "host_frame": rect(hosting.frame), "host_bounds": rect(hosting.bounds),
                "window_frame": rect(window.frame), "window_visible": window.isVisible,
                "window_key": window.isKeyWindow, "window_main": window.isMainWindow,
                "native_candidate_count": candidates.count, "native_candidate_overflow": candidates.count > 4,
                "native_candidates": candidates.prefix(4).map { candidate -> [String: Any] in
                    let candidateOwner = candidate.delegate as? TranscriptDocView.Coordinator
                    return ["same_text": candidate === text, "same_owner": candidateOwner === owner,
                        "owned_window": candidate.window === window, "frame": rect(candidate.frame),
                        "installed_count": candidateOwner?.historyMessageIDs.count ?? -1,
                        "source_present": candidateOwner?.sourceProjectionInstallation != nil]
                }]
            if let error { facts["error"] = error }
            if let scroll {
                facts["clip_bounds"] = rect(scroll.contentView.bounds)
                facts["document_bounds"] = scroll.documentView.map { rect($0.bounds) } ?? [:]
            }
            #if DEBUG
            if outcome != "before", let current = installation?.installedBodyComparisonForTesting() {
                facts["current_installed_seal_vs_storage"] = current
            }
            if let initial = owner.sourceProjectionBodyDifferenceForTesting,
               let encoded = try? JSONEncoder().encode(initial),
               let object = try? JSONSerialization.jsonObject(with: encoded) {
                facts["at_install_renderer_vs_native"] = object
            }
            facts["measurement_count"] = measureSequence
            facts["measurement_tail_limit"] = 8
            facts["measurement_tail_overflow"] = measurementOverflow
            facts["measurement_tail"] = measurementTail
            if let firstZeroMeasurement { facts["first_zero_measurement"] = firstZeroMeasurement }
            facts["source_install_phase"] = owner.sourceProjectionInstallationPhaseForTesting
            facts["source_match_phase"] = owner.sourceProjectionMatchPhaseForTesting
            facts["native_install_phase"] = owner.nativeInstallationPhaseForTesting
            facts["native_match_phase"] = owner.nativeDocumentMatchPhaseForTesting
            facts["native_write"] = owner.historyNativeWriteForTesting
            facts["viewport_boundary"] = viewport.passiveNativeBoundaryForTesting()
            #endif
            guard let data = try? JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]), data.count <= 16384 else {
                FileHandle.standardError.write(Data("SOURCE400_STAGE_V1 INSTRUMENT_INVALID diagnostic overflow\n".utf8))
                return
            }
            FileHandle.standardError.write(Data("SOURCE400_STAGE_V1 ".utf8) + data + Data([10]))
        }
        func stagedSnapshot(_ phase: String) throws -> ChatHistoryViewport.Snapshot {
            receipt(phase, "before")
            do {
                let result = try viewport.snapshotForAdoption()
                receipt(phase, "accepted")
                return result
            } catch {
                receipt(phase, "refused", error: String(describing: error))
                throw error // Preserve the exact original failure and deadline.
            }
        }
        let before = try stagedSnapshot("initial_latest")
        XCTAssertEqual(before.sourceProjection?.allSourceIDs, source.map(\.id))
        XCTAssertEqual(before.sourceProjection?.orderedPaintedRepresentativeIDs.count, 1)
        viewport.activate(presentation: presentation, browsing: true, isPresented: { true }, callbacks: callbacks)
        let snapshot = try stagedSnapshot("after_reading_activation")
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
        let after = try stagedSnapshot("after_older_restore")
        XCTAssertEqual(after.sourceProjection?.allSourceIDs, selection.ids)
        XCTAssertTrue(after.sourceProjection !== before.sourceProjection)
        XCTAssertEqual(after.evidence.token.publication, 1)
    }

}
