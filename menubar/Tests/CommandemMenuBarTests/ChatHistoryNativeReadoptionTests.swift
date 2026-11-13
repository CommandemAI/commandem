import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API baseline plus actual-factory opaque-installation opposites.
/// No fabricated Context/trust, synthetic geometry, CLI or backend fixture.
@MainActor
final class ChatHistoryNativeReadoptionTests: XCTestCase {
    @MainActor
    private final class Trace {
        var events: [ChatHistoryViewport.ChronologyEvent] = []
        var overflow = false
        func append(_ event: ChatHistoryViewport.ChronologyEvent) {
            guard events.count < 256 else { overflow = true; return }
            events.append(event)
        }
        func has(since: Int, _ predicate: (ChatHistoryViewport.ChronologyEvent) -> Bool) -> Bool {
            events.dropFirst(since).contains(where: predicate)
        }
    }
    @MainActor
    private final class Pulse: ObservableObject { @Published var revision = 0 }
    @MainActor
    private final class Installs {
        var count = 0
        var exact = true
        var allValuesEqual = true
        var allMarkersNil = true
        var allFoldFalse = true
    }
    private struct Root: View {
        @ObservedObject var pulse: Pulse
        let messages: [CommandemChat.ChatMessage]
        let viewport: ChatHistoryViewport
        let presentation: UUID?
        let installs: Installs
        var body: some View {
            let revision = pulse.revision
            ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100",
                    fontDesignName: "System", newMarker: nil,
                    onToggleFold: nil, historyViewport: viewport, historyPublication: 0,
                    historyPresentation: presentation,
                    onInstalledHistoryDocument: { values, marker, fold in
                        _ = revision // force an ordinary update; NOT part of docKey
                        installs.count += 1
                        let valuesEqual = values == messages
                        let markerNil = marker == nil
                        let foldFalse = !fold
                        installs.allValuesEqual = installs.allValuesEqual && valuesEqual
                        installs.allMarkersNil = installs.allMarkersNil && markerNil
                        installs.allFoldFalse = installs.allFoldFalse && foldFalse
                        installs.exact = installs.exact && valuesEqual && markerNil && foldFalse
                    }, historyUnfoldToolRuns: true)
                    .frame(maxWidth: .infinity)
            }
        }
    }
    @MainActor
    private final class Host {
        let pulse = Pulse()
        let installs = Installs()
        let hosting: NSHostingView<AnyView>
        let window: NSWindow
        let messages: [CommandemChat.ChatMessage]
        let viewport: ChatHistoryViewport
        let defaults: UserDefaults
        init(messages: [CommandemChat.ChatMessage], viewport: ChatHistoryViewport, defaults: UserDefaults) {
            self.messages = messages; self.viewport = viewport; self.defaults = defaults
            hosting = NSHostingView(rootView: AnyView(EmptyView()))
            hosting.frame = NSRect(x: 0, y: 0, width: 640, height: 360)
            window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            hosting.rootView = AnyView(Root(pulse: pulse, messages: messages,
                viewport: viewport, presentation: viewport.currentToken?.presentation,
                installs: installs).defaultAppStorage(defaults))
        }
        func attach() { window.contentView = hosting; window.setIsVisible(true); hosting.layoutSubtreeIfNeeded() }
        func detach() { window.contentView = nil }
        func removeRepresentable() { hosting.rootView = AnyView(EmptyView()); hosting.layoutSubtreeIfNeeded() }
        func closeOwned() { removeRepresentable(); window.contentView = nil; window.orderOut(nil) }
    }
    private struct Native {
        let text: TranscriptDocView.HistoryMountTextView
        let coordinator: TranscriptDocView.Coordinator
        let storage: NSTextStorage
        let body: NSAttributedString
        let ranges: [UUID: NSRange]
        let key: Int
        let ids: [UUID]
    }
    private func invalid(_ phase: String) -> NSError {
        NSError(domain: "HistoryNativeReadoptionControl", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + phase])
    }
    // Same bounded AppKit run-loop mechanism as the accepted mounted test.
    // This processes owned SwiftUI work, not a sleep/poll of an external job.
    private func wait(_ phase: String, _ condition: () -> Bool) throws {
        let end = Date().addingTimeInterval(3)
        while !condition(), Date() < end {
            RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01)))
        }
        guard condition() else { throw invalid(phase) }
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private func native(_ host: Host, phase: String) throws -> Native {
        let texts = descendants(host.hosting).compactMap { $0 as? TranscriptDocView.HistoryMountTextView }
        guard texts.count == 1, let tv = texts.first,
              let coordinator = tv.delegate as? TranscriptDocView.Coordinator,
              !coordinator.dismantled, !tv.isEditable, tv.isSelectable,
              let storage = tv.textStorage, storage.length > 0,
              let style = coordinator.lastStyle else { throw invalid("REAL_FACTORY_NATIVE_DOCUMENT") }
        let built = TranscriptDoc.buildWithRanges(host.messages, style: style, newMarker: nil,
            policy: TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: []))
        let normalizedExpected = ReadoptionAttributeProbe.normalized(built.text)
        guard normalizedExpected.string == built.text.string,
              normalizedExpected.length == built.text.length else {
            throw invalid("EXPECTED_NORMALIZATION_MUST_KEEP_EXACT_TEXT")
        }
        let idsEqual = coordinator.historyMessageIDs == host.messages.map(\.id)
        let rangesEqual = coordinator.ranges == built.ranges
        let attributedEqual = storage.isEqual(to: normalizedExpected)
        let stringEqual = storage.string == built.text.string // diagnostic only; no added admission criterion
        let installCountPositive = host.installs.count > 0
        let callbackExact = host.installs.exact
        let writeSiteSame = coordinator.historyWriteSiteViewForTesting(tv) == .same
        guard idsEqual, rangesEqual, attributedEqual, installCountPositive, callbackExact, writeSiteSame else {
            let facts: [String: Any] = [
                "schema": "history-readoption-failure-facts/1", "phase": phase,
                "ids_equal": idsEqual, "ranges_equal": rangesEqual,
                "attributed_equal": attributedEqual, "string_equal": stringEqual,
                "install_count_positive": installCountPositive, "callback_exact": callbackExact,
                "write_site_same": writeSiteSame,
                "callback_all_values_equal": host.installs.allValuesEqual,
                "callback_all_markers_nil": host.installs.allMarkersNil,
                "callback_all_fold_false": host.installs.allFoldFalse,
                "actual_id_count": coordinator.historyMessageIDs.count,
                "expected_id_count": host.messages.count,
                "actual_range_count": coordinator.ranges.count, "expected_range_count": built.ranges.count,
                "actual_utf16_count": storage.length, "expected_utf16_count": built.text.length,
                "install_count": host.installs.count]
            if let data = try? JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]),
               let line = String(data: data, encoding: .utf8) {
                print("READOPTION_FAILURE_FACTS " + line)
            }
            let attributeFacts = ReadoptionAttributeProbe.report(actual: storage, expected: built.text)
            var attributedReport = attributeFacts
            attributedReport["phase"] = phase
            if let data = try? JSONSerialization.data(withJSONObject: attributedReport, options: [.sortedKeys]),
               let line = String(data: data, encoding: .utf8) {
                print("READOPTION_ATTRIBUTE_FACTS " + line)
            }
            throw invalid("EXACT_ACTUAL_INSTALLED_BODY_RANGES_IDS")
        }
        return Native(text: tv, coordinator: coordinator, storage: storage,
            body: NSAttributedString(attributedString: storage), ranges: coordinator.ranges,
            key: coordinator.key, ids: coordinator.historyMessageIDs)
    }
    private func unchanged(_ value: Native, _ host: Host) throws {
        let now = try native(host, phase: "unchanged")
        guard now.text === value.text, now.coordinator === value.coordinator,
              now.storage === value.storage, now.storage.isEqual(to: value.body),
              now.ranges == value.ranges, now.ids == value.ids, now.key == value.key,
              value.coordinator.historyViewport === host.viewport else {
            throw invalid("SAME_SEMANTIC_NATIVE_DOCUMENT_AND_OWNER")
        }
    }
    private func geometry(_ value: Native, _ viewport: ChatHistoryViewport, presentation: UUID) throws {
        guard let scroll = value.text.enclosingScrollView, let document = scroll.documentView,
              let token = viewport.currentToken, token.presentation == presentation, token.publication == 0 else {
            throw invalid("ACTUAL_SCROLL_AND_CURRENT_BOOTSTRAP_TOKEN")
        }
        let rows = ReadingAnchor.docRows(tv: value.text, ranges: value.ranges, document: document)
        let frame = value.text.convert(value.text.bounds, to: document)
        // The production pure geometry validator receives ACTUAL measured rows,
        // not a replacement for public snapshot/trust admission.
        do {
            _ = try ChatHistoryViewport.snapshot(rows: rows, currentIDs: value.ids, token: token,
                origin: scroll.contentView.bounds.minY, height: scroll.contentView.bounds.height,
                documentMinY: frame.minY, documentMaxY: frame.maxY, protectedIDs: [])
        } catch { throw invalid("ACTUAL_MEASURED_GEOMETRY_REFUSED") }
    }

    func testRealFactoryBootstrapDisconnectRemountEqualKeyReadoptsCurrentDocument() throws {
        guard TestPrefsOverride.active == nil, !AutoScrollLiveProbe.enabled else {
            throw invalid("PRIVATE_FRESH_TEST_PROCESS_REQUIRED")
        }
        let messages = (0..<40).map { index in
            var value = CommandemChat.ChatMessage(role: "assistant",
                text: (0..<4).map { "Synthetic saved row \(index), line \($0)." }.joined(separator: "\n"),
                historical: true)
            value.sourceID = "readoption-row-\(index)"; value.recordRevision = "baseline"
            return value
        }
        // Admit the actual fixture through the production reading budget before
        // creating any defaults, viewport, host, or native document.
        let rowLimit = HistoryReadingWindow.maximumPaintedRows
        let costLimit = HistoryReadingWindow.maximumPaintedCost
        guard messages.count == 40, rowLimit == 60, costLimit == 12_000,
              messages.count <= rowLimit else { throw invalid("REAL_READING_BUDGET_LIMITS") }
        var readingCost = 0
        for message in messages {
            let amount = ChatHistoryReadingCost.cost(message)
            let sum = readingCost.addingReportingOverflow(amount)
            guard amount >= 0, !sum.overflow, sum.partialValue <= costLimit else {
                throw invalid("REAL_READING_BUDGET_EXCEEDED")
            }
            readingCost = sum.partialValue
        }
        let budgetReport: [String: Any] = [
            "count": messages.count, "cost": readingCost, "row_limit": rowLimit,
            "cost_limit": costLimit, "within_budget": true]
        guard let budgetData = try? JSONSerialization.data(withJSONObject: budgetReport, options: [.sortedKeys]),
              let budgetLine = String(data: budgetData, encoding: .utf8) else {
            throw invalid("REAL_READING_BUDGET_ENCODING")
        }
        print("READOPTION_BUDGET " + budgetLine)
        let suite = "commandem.history.readoption." + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { throw invalid("PRIVATE_DEFAULTS") }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let viewport = ChatHistoryViewport(), trace = Trace(), presentation = UUID()
        viewport.chronologyForTesting = { [trace] in trace.append($0) }
        // Delivered FALSE here; R8 itself did not directly record browsing.
        // No subsequent activation/request/reservation/publication/restore.
        viewport.activate(presentation: presentation, browsing: false,
                          isPresented: { true }, callbacks: .init())
        let _ = NSApplication.shared
        let a = Host(messages: messages, viewport: viewport, defaults: defaults)
        let b = Host(messages: messages, viewport: viewport, defaults: defaults)
        let c = Host(messages: messages, viewport: viewport, defaults: defaults)
        defer {
            viewport.chronologyForTesting = nil
            c.closeOwned(); b.closeOwned(); a.closeOwned(); viewport.deactivate()
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        let calibration = ReadoptionAttributeProbe.oracleCalibration()
        let calibrationFlags = ["immutable_copy_equal", "consistent_normalization_equal",
            "paragraph_inconsistency_changes", "paragraph_normalization_idempotent",
            "wrong_semantic_attribute_still_refused"]
        guard calibrationFlags.allSatisfy({ calibration[$0] as? Bool == true }) else {
            throw invalid("FULL_ATTRIBUTE_ORACLE_CALIBRATION")
        }
        let calibrationReport: [String: Any] = [
            "schema": "history-readoption-oracle-calibration/1", "calibration": calibration]
        guard let calibrationData = try? JSONSerialization.data(withJSONObject: calibrationReport, options: [.sortedKeys]),
              let calibrationLine = String(data: calibrationData, encoding: .utf8) else {
            throw invalid("FULL_ATTRIBUTE_ORACLE_CALIBRATION_ENCODING")
        }
        print("READOPTION_ORACLE_CALIBRATION " + calibrationLine)
        a.attach()
        try wait("A_REAL_FACTORY_WRITE") { a.installs.count > 0 }
        let originalA = try native(a, phase: "A")
        try geometry(originalA, viewport, presentation: presentation)
        _ = try viewport.snapshotForAdoption() // healthy bootstrap following
        a.detach()
        guard !originalA.coordinator.dismantled else { throw invalid("DETACH_MUST_RETAIN_A") }
        b.attach()
        try wait("B_REAL_FACTORY_WRITE") { b.installs.count > 0 }
        let survivor = try native(b, phase: "B")
        let survivorWrites = b.installs.count
        try geometry(survivor, viewport, presentation: presentation)
        _ = try viewport.snapshotForAdoption()
        let foreignStart = trace.events.count
        a.removeRepresentable()
        try wait("REAL_FOREIGN_DISMANTLE") {
            originalA.coordinator.dismantled && trace.has(since: foreignStart) {
                if case .disconnectForeignIgnored(trusted: true) = $0 { return true }; return false
            }
        }
        try unchanged(survivor, b)
        _ = try viewport.snapshotForAdoption() // healthy foreign-teardown opposite

        b.detach()
        guard !survivor.coordinator.dismantled else { throw invalid("DETACH_MUST_RETAIN_SURVIVOR") }
        c.attach()
        try wait("C_REAL_FACTORY_WRITE") { c.installs.count > 0 }
        let latest = try native(c, phase: "C")
        try geometry(latest, viewport, presentation: presentation)
        _ = try viewport.snapshotForAdoption()
        let ownedStart = trace.events.count
        c.removeRepresentable()
        try wait("REAL_OWNED_DISMANTLE") {
            latest.coordinator.dismantled && trace.has(since: ownedStart) {
                if case .disconnectOwnedReset(trustedBefore: true, trustedAfter: false) = $0 { return true }; return false
            }
        }
        guard trace.has(since: ownedStart, {
            if case .disconnectCallsite(reason: .representableDismantle, callerDismantled: true) = $0 { return true }; return false
        }) else { throw invalid("OWNED_REPRESENTABLE_CALLSITE") }
        let mountStart = trace.events.count
        b.attach()
        try wait("REAL_NATIVE_MOUNT_SAME_NONDISMANTLED") {
            trace.has(since: mountStart) {
                if case .connectCallsite(origin: .nativeMount, callerDismantled: false, writeSiteView: .same) = $0 { return true }; return false
            }
        }
        let updateStart = trace.events.count
        let writesBefore = b.installs.count
        b.pulse.revision += 1
        try wait("ORDINARY_EQUAL_KEY_UPDATE") {
            trace.has(since: updateStart) {
                if case .transcriptEqualKeyReturn(_, callerDismantled: false, writeSiteView: .same) = $0 { return true }; return false
            }
        }
        guard trace.has(since: updateStart, {
            if case .connectCallsite(origin: .representableUpdate, callerDismantled: false, writeSiteView: .same) = $0 { return true }; return false
        }) else { throw invalid("ORDINARY_REPRESENTABLE_UPDATE_DELIVERY") }
        try unchanged(survivor, b)
        try geometry(survivor, viewport, presentation: presentation)
        guard b.installs.count == survivorWrites, writesBefore == survivorWrites, !trace.overflow else {
            throw invalid("NO_REINSTALL_AND_BOUNDED_TRACE")
        }
        let recovered: ChatHistoryViewport.Snapshot?
        do { recovered = try viewport.snapshotForAdoption() }
        catch {
            guard error as? ChatHistoryViewport.Failure == .unavailable else {
                throw invalid("UNEXPECTED_RECOVERY_ERROR")
            }
            recovered = nil
        }
        try unchanged(survivor, b)
        print("READOPTION_CONTROL healthy_following=true foreign_teardown=true activate_false_delivered=true actual_factory=true exact_body_ranges=true actual_geometry=true owned_dismantle=true remount_same=true equal_key=true no_rewrite=true trace_overflow=false recovery=\(recovered == nil ? "unavailable" : "admitted")")
        XCTAssertNotNil(recovered,
            "CURRENT_INSTALLED_DOCUMENT_MUST_READOPT_AFTER_LEGITIMATE_RECONNECT_EQUAL_KEY")
    }
    // Focused controls obtain their opaque proof ONLY from the real factory's
    // actual write. No test constructs a NativeInstallation or sets trust.
    private func withActualInstallation(_ body: (ChatHistoryViewport, UUID, Host, Native,
                                                TranscriptDoc.HistoryRenderInputs) throws -> Void) throws {
        guard TestPrefsOverride.active == nil, !AutoScrollLiveProbe.enabled else {
            throw invalid("PRIVATE_FRESH_TEST_PROCESS_REQUIRED")
        }
        let suite = "commandem.history.installation." + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { throw invalid("PRIVATE_DEFAULTS") }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let viewport = ChatHistoryViewport(), presentation = UUID()
        viewport.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: .init())
        let messages = (0..<40).map { index in
            var message = CommandemChat.ChatMessage(role: "assistant",
                text: (0..<4).map { "Synthetic saved row \(index), line \($0)." }.joined(separator: "\n"), historical: true)
            message.sourceID = "readoption-row-\(index)"; message.recordRevision = "baseline"
            return message
        }
        let _ = NSApplication.shared
        let host = Host(messages: messages, viewport: viewport, defaults: defaults)
        defer {
            viewport.chronologyForTesting = nil
            host.closeOwned(); viewport.deactivate()
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
        }
        host.attach(); try wait("REAL_INSTALLATION_CONTROL_WRITE") { host.installs.count > 0 }
        let value = try native(host, phase: "A")
        try geometry(value, viewport, presentation: presentation)
        _ = try viewport.snapshotForAdoption()
        _ = try XCTUnwrap(value.coordinator.nativeInstallation, "INSTRUMENT_INVALID: real install did not mint proof")
        let inputs = TranscriptDoc.HistoryRenderInputs(messages: messages,
            style: try XCTUnwrap(value.coordinator.lastStyle), marker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(inputs.fitsNativeReadingBudget)
        try body(viewport, presentation, host, value, inputs)
    }

    func testActualOpaqueInstallationRejectsForeignInputsAndAcceptsUnchangedOwner() throws {
        try withActualInstallation { viewport, _, host, value, inputs in
            let proof = try XCTUnwrap(value.coordinator.nativeInstallation)
            let writes = host.installs.count
            viewport.disconnect(value.text)
            value.coordinator.connectHistory(value.text, to: viewport)
            let foreign = TranscriptDocView.Coordinator()
            XCTAssertFalse(viewport.readoptNativeInstallation(proof, view: value.text,
                owner: foreign, inputs: inputs, key: value.key))
            XCTAssertFalse(ChatHistoryViewport().readoptNativeInstallation(proof, view: value.text,
                owner: value.coordinator, inputs: inputs, key: value.key))
            XCTAssertFalse(viewport.readoptNativeInstallation(proof, view: value.text,
                owner: value.coordinator, inputs: inputs, key: value.key &+ 1))
            var changed = host.messages
            changed[0].text = changed[0].text.replacingOccurrences(of: "saved", with: "other")
            let other = TranscriptDoc.HistoryRenderInputs(messages: changed, style: inputs.style,
                marker: nil, policy: .init(canRetry: false, expanded: [], expandedTools: []))
            XCTAssertFalse(viewport.readoptNativeInstallation(proof, view: value.text,
                owner: value.coordinator, inputs: other, key: value.key))
            XCTAssertTrue(value.coordinator.readoptHistoryIfNeeded(value.text, inputs: inputs, key: value.key))
            XCTAssertNoThrow(try viewport.snapshotForAdoption())
            XCTAssertEqual(host.installs.count, writes)
            try unchanged(value, host)
        }
    }

    func testWholeBodySealDetachesParagraphAndRefusesUnsupportedMutablePayload() throws {
        let paragraph = NSMutableParagraphStyle()
        let actual = NSMutableAttributedString(string: "ab\n", attributes: [
            .paragraphStyle: paragraph, .foregroundColor: NSColor.labelColor])
        let sealed = try XCTUnwrap(ChatHistoryViewport.sealNativeBody(actual))
        // NSAttributedString.isEqual delegates to NSParagraphStyle.isEqual per
        // attribute run, which is unreliable here (measured 2026-10-28: false
        // in both directions for value-identical instances whenever either
        // side is NSMutableParagraphStyle, independent of customization).
        // nativeBodyMatches is sealNativeBody's own non-broken comparator;
        // verify fidelity through it instead of the generic isEqual.
        XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(sealed, actual))
        let mutable = try XCTUnwrap(actual.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSMutableParagraphStyle)
        mutable.paragraphSpacing = 7
        XCTAssertFalse(ChatHistoryViewport.nativeBodyMatches(sealed, actual), "Detached paragraph must retain original semantics")
        let unsupported = NSMutableAttributedString(string: "x", attributes: [
            NSAttributedString.Key("owned-control-mutable"): NSMutableDictionary(dictionary: ["flag": 1])])
        XCTAssertNil(ChatHistoryViewport.sealNativeBody(unsupported), "Never ignore an unsupported payload/key")
        try withActualInstallation { viewport, _, host, value, inputs in
            let writes = host.installs.count
            value.storage.addAttribute(.foregroundColor, value: NSColor.red,
                range: NSRange(location: 0, length: 1))
            viewport.disconnect(value.text); value.coordinator.connectHistory(value.text, to: viewport)
            XCTAssertFalse(value.coordinator.readoptHistoryIfNeeded(value.text, inputs: inputs, key: value.key))
            XCTAssertThrowsError(try viewport.snapshotForAdoption())
            XCTAssertEqual(host.installs.count, writes, "Refusal must not repair or rewrite the body")
        }
    }

    func testSemanticTransactionsRemainRevokedAfterDisconnectClearsTheirState() throws {
        for kind in ["activation", "navigation", "interaction", "reading", "pending", "post-swap-failure", "reentrant-navigation"] {
            try withActualInstallation { viewport, presentation, host, value, inputs in
                let writes = host.installs.count
                switch kind {
                case "activation":
                    viewport.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: .init())
                case "navigation": viewport.invalidateNavigation()
                case "interaction": viewport.requestOlder() // refused reservation still invalidates interaction
                case "reading":
                    viewport.activate(presentation: presentation, browsing: true, isPresented: { true }, callbacks: .init())
                    viewport.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: .init())
                case "pending":
                    try viewport.preparePublication(viewport.snapshotForAdoption(), nextIDs: value.ids, nextPublication: 1)
                case "post-swap-failure":
                    let mutation = try viewport.willReplace(nextIDs: value.ids, nextPublication: 0)
                    viewport.requestOlder()
                    viewport.didReplace(mutation, publication: 0) // legacy admitted=false/queued failure, never a proof
                default: break
                }
                viewport.disconnect(value.text) // deliberately clears pending/restore fields
                value.coordinator.connectHistory(value.text, to: viewport)
                if kind == "reentrant-navigation" {
                    // Viewport-owned callbacks must not retain their owner or native coordinator.
                    viewport.connect(value.text, rowsNow: { [weak viewport, weak text = value.text, ranges = value.ranges] in
                        guard let viewport, let text else { return [] }
                        viewport.invalidateNavigation() // after initial proof checks, during actual measurement
                        guard let scroll = text.enclosingScrollView,
                              let document = scroll.documentView else { return [] }
                        return ReadingAnchor.docRows(tv: text, ranges: ranges, document: document)
                    }, idsNow: { [ids = value.ids] in ids }, selectionIDsNow: { [] })
                }
                XCTAssertFalse(value.coordinator.readoptHistoryIfNeeded(value.text, inputs: inputs, key: value.key), kind)
                XCTAssertThrowsError(try viewport.snapshotForAdoption(), kind)
                XCTAssertEqual(host.installs.count, writes, kind)
                try unchanged(value, host)
            }
        }
    }

    func testDifferentAcceptedSamePublicationBodyRevokesOlderNativeInstallation() throws {
        try withActualInstallation { viewport, _, host, value, _ in
            var changed = host.messages
            changed[0].text = changed[0].text.replacingOccurrences(of: "saved", with: "other")
            XCTAssertEqual(changed[0].text.count, host.messages[0].text.count)
            let newer = Host(messages: changed, viewport: viewport, defaults: host.defaults)
            defer { newer.closeOwned() }
            host.detach(); newer.attach()
            try wait("NEWER_REAL_FACTORY_WRITE") { newer.installs.count > 0 }
            let next = try native(newer, phase: "C")
            _ = try XCTUnwrap(next.coordinator.nativeInstallation, "INSTRUMENT_INVALID: newer actual install lacks proof")
            XCTAssertEqual(next.key, value.key, "Full-input binding must distinguish a real same-key body")
            newer.removeRepresentable()
            try wait("NEWER_OWNED_DISMANTLE") { next.coordinator.dismantled }
            let trace = Trace()
            viewport.chronologyForTesting = { [trace] in trace.append($0) }
            host.attach(); host.pulse.revision += 1
            try wait("OLDER_EQUAL_KEY_DELIVERY") {
                trace.has(since: 0) {
                    if case .transcriptEqualKeyReturn(_, callerDismantled: false, writeSiteView: .same) = $0 { return true }
                    return false
                }
            }
            XCTAssertFalse(trace.overflow)
            XCTAssertThrowsError(try viewport.snapshotForAdoption(), "Old props/body cannot revive after newer accepted full inputs")
            try unchanged(value, host)
        }
    }


    /// A decoration type the seal does not know must be refused BY NAME (key and
    /// type), never as a silent nil: the chat look's BandDecoration once broke
    /// saved-history paging this way with nothing in the reader state.
    func testSealRefusalNamesUnknownDecorationKeyAndType() {
        final class UnknownDecoration: NSObject {}
        let key = NSAttributedString.Key("commandemFutureDecoration")
        let unknown = NSAttributedString(string: "x", attributes: [key: UnknownDecoration()])
        let refused = ChatHistoryViewport.sealNativeBodyReporting(unknown)
        XCTAssertNil(refused.sealed)
        let reason = refused.rejection ?? ""
        XCTAssertTrue(reason.contains("key=commandemFutureDecoration"), reason)
        XCTAssertTrue(reason.contains("UnknownDecoration"), reason)
        // The known decorations seal cleanly with no rejection.
        let band = NSAttributedString(string: "x", attributes: [TranscriptDoc.bandAttr:
            BandDecoration(kind: .line, color: .labelColor, alpha: 0.1)])
        let ok = ChatHistoryViewport.sealNativeBodyReporting(band)
        XCTAssertNotNil(ok.sealed)
        XCTAssertNil(ok.rejection)
    }
}

// External test-only SOURCE DRAFT; no invocation, compile or native acceptance.
@MainActor
private enum ReadoptionAttributeProbe {
    private static let maxSegments = 512, maxKeys = 32, maxCells = 64
    private static func category(_ key: NSAttributedString.Key) -> String {
        switch key {
        case .font: return "font"
        case .foregroundColor: return "foreground"
        case .backgroundColor: return "background"
        case .paragraphStyle: return "paragraph"
        case .link: return "link"
        case .attachment: return "attachment"
        case .underlineStyle: return "underline"
        case .baselineOffset: return "baseline"
        case .kern: return "kern"
        case .ligature: return "ligature"
        case TranscriptDoc.bubbleAttr: return "bubble"
        case TranscriptDoc.blockAttr: return "block"
        default: return "other_key" // NEVER emit raw unknown key names
        }
    }
    private static func kind(_ value: Any?) -> String {
        guard let value else { return "absent" }
        switch value {
        case is NSFont: return "font"
        case is NSColor: return "color"
        case is NSParagraphStyle: return "paragraph"
        case is BubbleDecoration: return "bubble"
        case is BlockDecoration: return "block"
        case is NSTextAttachment: return "attachment"
        case is NSURL: return "url"
        case is NSString: return "string"
        case is NSNumber: return "number"
        default: return "other_type" // NEVER describe a value or dynamic type
        }
    }
    private static func equal(_ left: Any?, _ right: Any?) -> Bool {
        if left == nil || right == nil { return left == nil && right == nil }
        guard let a = left as? NSObject, let b = right as? NSObject else { return false }
        return a.isEqual(b)
    }
    private struct Cell {
        let category: String, leftType: String, rightType: String
        let equal: Bool
        var segments = 0, utf16 = 0
    }
    private static func compare(_ left: NSAttributedString, _ right: NSAttributedString) -> [String: Any] {
        var offset = 0, segments = 0, overflow = false, unequal = 0, unknown = 0
        var cells: [String: Cell] = [:]
        let length = min(left.length, right.length)
        guard max(left.length, right.length) <= 20000 else { return ["overflow": true] }
        while offset < length {
            guard segments < maxSegments else { overflow = true; break }
            var ar = NSRange(), br = NSRange()
            let a = left.attributes(at: offset, effectiveRange: &ar)
            let b = right.attributes(at: offset, effectiveRange: &br)
            let end = min(min(NSMaxRange(ar), NSMaxRange(br)), length)
            guard end > offset else { overflow = true; break }
            let keys = Set(a.keys).union(b.keys)
            guard keys.count <= maxKeys else { overflow = true; break }
            for key in keys {
                let cat = category(key), at = kind(a[key]), bt = kind(b[key]), eq = equal(a[key], b[key])
                let index = cat + "/" + at + "/" + bt + "/" + (eq ? "equal" : "unequal")
                guard cells[index] != nil || cells.count < maxCells else { overflow = true; break }
                var cell = cells[index] ?? Cell(category: cat, leftType: at, rightType: bt, equal: eq)
                cell.segments += 1; cell.utf16 += end - offset; cells[index] = cell
                if !eq { unequal += 1 }
                if cat == "other_key" || at == "other_type" || bt == "other_type" { unknown += 1 }
            }
            if overflow { break }
            segments += 1; offset = end
        }
        return ["overflow": overflow, "length_equal": left.length == right.length,
            "string_equal": left.string == right.string, "attributed_equal": left.isEqual(to: right),
            "left_utf16_count": left.length, "right_utf16_count": right.length,
            "segments": segments, "compared_utf16_count": offset,
            "unequal_key_segments": unequal, "unknown_key_or_type_segments": unknown,
            "cells": cells.keys.sorted().compactMap { index -> [String: Any]? in
                guard let c = cells[index] else { return nil }
                return ["category": c.category, "left_type": c.leftType, "right_type": c.rightType,
                        "equal": c.equal, "segments": c.segments, "utf16_count": c.utf16]
            }]
    }
    static func normalized(_ value: NSAttributedString) -> NSAttributedString {
        // Disposable calibration storage ONLY. Never fix/edit the actual native
        // storage, never invoke another builder/view/layout/provider/lifecycle.
        // Attribute containers do not establish deep immutability of arbitrary
        // values. Isolate the known mutable paragraph objects before fixing.
        let isolated = NSMutableAttributedString(attributedString: value)
        value.enumerateAttribute(.paragraphStyle, in: NSRange(location: 0, length: value.length)) { v, r, _ in
            if let paragraph = v as? NSParagraphStyle {
                isolated.addAttribute(.paragraphStyle, value: paragraph.copy(), range: r)
            }
        }
        let storage = NSTextStorage()
        storage.setAttributedString(isolated)
        storage.ensureAttributesAreFixed(in: NSRange(location: 0, length: storage.length))
        return NSAttributedString(attributedString: storage)
    }
    static func oracleCalibration() -> [String: Any] {
        // Memory-only known-good/opposites; all values remain private in memory.
        let p = NSMutableParagraphStyle(), q = NSMutableParagraphStyle()
        q.headIndent = 11
        let good = NSAttributedString(string: "ab\n", attributes: [
            .font: NSFont.systemFont(ofSize: 13), .paragraphStyle: p, .foregroundColor: NSColor.red])
        let broken = NSMutableAttributedString(attributedString: good)
        broken.addAttribute(.paragraphStyle, value: q, range: NSRange(location: 1, length: 1))
        let fixed = normalized(broken)
        let wrong = NSMutableAttributedString(attributedString: normalized(good))
        wrong.addAttribute(.foregroundColor, value: NSColor.blue, range: NSRange(location: 0, length: 1))
        return [
                "immutable_copy_equal": good.isEqual(to: NSAttributedString(attributedString: good)),
                "consistent_normalization_equal": good.isEqual(to: normalized(good)),
                "paragraph_inconsistency_changes": !broken.isEqual(to: fixed),
                "paragraph_normalization_idempotent": fixed.isEqual(to: normalized(fixed)),
                "wrong_semantic_attribute_still_refused": !normalized(good).isEqual(to: normalized(wrong)),
                "copy_summary": compare(good, NSAttributedString(attributedString: good)),
                "paragraph_summary": compare(broken, fixed),
                "wrong_semantic_summary": compare(normalized(good), normalized(wrong))]
    }
    static func report(actual: NSAttributedString, expected: NSAttributedString) -> [String: Any] {
        guard max(actual.length, expected.length) <= 20000 else { return ["overflow": true] }
        let a = NSAttributedString(attributedString: actual)
        let e = NSAttributedString(attributedString: expected)
        let ae = compare(a, e)
        let cells = ae["cells"] as? [[String: Any]] ?? []
        guard ae["overflow"] as? Bool == false,
              ae["unknown_key_or_type_segments"] as? Int == 0,
              !cells.contains(where: { $0["category"] as? String == "attachment" }) else {
            return ["schema": "history-readoption-attribute-probe/1",
                    "normalization_eligible": false, "actual_vs_fresh": ae]
        }
        let n = normalized(e)
        return ["schema": "history-readoption-attribute-probe/1",
            "normalization_eligible": true,
            "actual_vs_fresh": ae, "fresh_vs_normalized": compare(e, n),
            "actual_vs_normalized": compare(a, n),
            "calibration": oracleCalibration()]
    }
}
