import AppKit
import XCTest
@testable import CommandemMenuBar

// AUTHOR ONLY. No test in this packet has been compiled or executed.
@MainActor
final class ChatHistoryViewportTests: XCTestCase {
    typealias Native = ChatHistoryViewport
    typealias Token = HistoryReadingWindow.Token
    private let presentation = UUID()

    private func id(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-0002-%012d", n))!
    }
    private func rows(_ values: Range<Int>) -> [TranscriptReaderOracle.Row] {
        values.map { .init(id: id($0), minY: Double($0 * 10), maxY: Double(($0 + 1) * 10)) }
    }
    private func snapshot(_ geometry: [TranscriptReaderOracle.Row]? = nil,
                          protected: Set<UUID> = [], origin: Double = 400,
                          height: Double = 350, documentMaxY: Double = 1000) throws -> Native.Snapshot {
        try Native.snapshot(rows: geometry ?? rows(40..<100), currentIDs: (40..<100).map(id),
            token: .init(presentation: presentation, publication: 3, interaction: 7),
            origin: origin, height: height, documentMinY: 0, documentMaxY: documentMaxY,
            protectedIDs: protected)
    }

    func testQualifiedCoverageAllowsDirectionalTrailingEviction() throws {
        let evidence = try snapshot().evidence
        XCTAssertEqual(evidence.anchorID, id(40))
        XCTAssertEqual(evidence.visibleIDs, Set((40..<75).map(id)))
        XCTAssertEqual(evidence.requiredCoverageIDs, Set((40..<76).map(id)))
        XCTAssertEqual(evidence.provenBelowViewport, Set((75..<100).map(id)))
        XCTAssertTrue(evidence.protectedIDs.isEmpty)
        XCTAssertTrue(evidence.provenAboveViewport.isEmpty)
        XCTAssertTrue(evidence.coverageComplete)
        let entries = (0..<100).map { HistoryReadingWindow.Entry(id: id($0), cost: 1) }
        let selected = try HistoryReadingWindow.select(ordered: entries, direction: .older,
            evidence: evidence, currentToken: evidence.token,
            hasUnloadedBefore: false, hasUnloadedAfter: false).get()
        XCTAssertEqual(selected.ids, (0..<60).map(id),
                       "Directional navigation retains the exact anchor while trailing visible rows stay cached.")
        XCTAssertEqual(selected.anchorID, id(40))
        XCTAssertEqual(selected.ids.count, HistoryReadingWindow.maximumPaintedRows)
    }

    func testProtectedSpanRefusesThroughActualSelector() throws {
        let evidence = try snapshot(protected: [id(99)]).evidence
        let entries = (0..<100).map { HistoryReadingWindow.Entry(id: id($0), cost: 1) }
        let result = HistoryReadingWindow.select(ordered: entries, direction: .older,
            evidence: evidence, currentToken: evidence.token,
            hasUnloadedBefore: false, hasUnloadedAfter: false)
        switch result {
        case .failure(let reason): XCTAssertEqual(reason, .noProgress)
        case .success: XCTFail("Unknown/selection-protected rows cannot be trimmed to expose older history.")
        }
    }

    func testUnmeasuredDuplicateAndUnorderedRowsRefuse() {
        XCTAssertThrowsError(try snapshot(Array(rows(40..<99))))
        XCTAssertThrowsError(try snapshot(rows(40..<99) + [rows(40..<41)[0]]))
        var changed = rows(40..<100)
        changed[0] = .init(id: id(40), minY: 500, maxY: 510)
        XCTAssertThrowsError(try snapshot(changed))
    }

    func testAliasedAndOverlappingDistinctSourceBlocksRefuse() {
        var aliased = rows(40..<100)
        // Production folded tool runs assign distinct UUIDs the same NSRange.
        aliased[1] = .init(id: id(41), minY: 400, maxY: 410)
        XCTAssertThrowsError(try snapshot(aliased)) { error in
            XCTAssertEqual(error as? Native.Failure, .geometry)
        }
        var overlapping = rows(40..<100)
        // Endpoints remain monotonic, so the old <=/<= guard accepted this.
        overlapping[1] = .init(id: id(41), minY: 405, maxY: 420)
        XCTAssertThrowsError(try snapshot(overlapping)) { error in
            XCTAssertEqual(error as? Native.Failure, .geometry)
        }
    }

    func testTouchingDistinctSourceBlocksQualifyWithoutInventedGap() throws {
        let geometry = rows(40..<100)
        for pair in zip(geometry, geometry.dropFirst()) {
            XCTAssertEqual(pair.0.maxY, pair.1.minY)
        }
        let frame = try snapshot(geometry)
        XCTAssertEqual(frame.evidence.currentIDs, (40..<100).map(id))
        XCTAssertEqual(frame.evidence.anchorID, id(40))
        XCTAssertEqual(frame.evidence.visibleIDs, Set((40..<75).map(id)))
        XCTAssertTrue(frame.evidence.coverageComplete)
    }

    func testMissingViewportCoverageAndUnknownProtectedIdentityRefuse() {
        XCTAssertThrowsError(try snapshot(origin: 800, height: 350, documentMaxY: 1000))
        XCTAssertThrowsError(try snapshot(protected: [id(999)]))
        XCTAssertThrowsError(try snapshot(origin: .infinity))
    }

    func testEveryTokenComponentAndRestoreSerialVetoesOldDelivery() {
        let expected = Token(presentation: presentation, publication: 4, interaction: 8)
        XCTAssertTrue(Native.deliveryMatches(expected: expected, current: expected,
                                              expectedSerial: 10, currentSerial: 10))
        let changed = [Token(presentation: UUID(), publication: 4, interaction: 8),
                       Token(presentation: presentation, publication: 5, interaction: 8),
                       Token(presentation: presentation, publication: 4, interaction: 9)]
        for token in changed {
            XCTAssertFalse(Native.deliveryMatches(expected: expected, current: token,
                                                   expectedSerial: 10, currentSerial: 10))
        }
        XCTAssertFalse(Native.deliveryMatches(expected: expected, current: nil,
                                               expectedSerial: 10, currentSerial: 10))
        XCTAssertFalse(Native.deliveryMatches(expected: expected, current: expected,
                                               expectedSerial: 10, currentSerial: 11))
    }

    func testClampReturningTrueDoesNotEstablishReadingAnchorPreservation() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 600))
        let document = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 650))
        scroll.documentView = document
        scroll.contentView.bounds.size = NSSize(width: 400, height: 600)
        let row = TranscriptReaderOracle.Row(id: id(1), minY: 100, maxY: 120)
        let anchor = TranscriptReaderOracle.Anchor(id: row.id, offset: 0)
        XCTAssertTrue(ReadingAnchor.restore(anchor, rows: [row], scroll: scroll),
                      "The old helper returns true because the UUID exists.")
        XCTAssertFalse(try TranscriptReaderOracle.preserves(anchor, rows: [row],
            origin: scroll.contentView.bounds.minY, height: scroll.contentView.bounds.height),
            "Clamping moved its intra-row offset: this must remain a failed criterion.")
    }

    // TEST-ONLY DIAGNOSTIC: reads frames without forcing layout or calling rowsNow.
    private func diagnosticGeometry(_ site: String, stage: String, scroll: NSScrollView,
                                    tv: NSTextView, rows: [TranscriptReaderOracle.Row],
                                    measurements: Int, reservations: Int, admitted: Int,
                                    failure: String = "none") {
        func rect(_ value: NSRect) -> [String: Double] {
            ["x": Double(value.origin.x), "y": Double(value.origin.y),
             "width": Double(value.width), "height": Double(value.height)]
        }
        let document = scroll.documentView
        let converted = document.map { tv.convert(tv.bounds, to: $0) }
        let nonoverlap = zip(rows, rows.dropFirst()).allSatisfy { $0.0.maxY <= $0.1.minY }
        let within = converted.map { frame in
            rows.allSatisfy { $0.minY >= Double(frame.minY) && $0.maxY <= Double(frame.maxY) }
        } ?? false
        var facts: [String: Any] = ["site": site, "stage": stage,
            "tv_bounds": rect(tv.bounds), "tv_frame": rect(tv.frame),
            "clip_bounds": rect(scroll.contentView.bounds),
            "document_is_tv": document === tv, "owned_scroll": tv.enclosingScrollView === scroll,
            "row_count": rows.count, "row_min_y": rows.map(\.minY).min() ?? -1,
            "row_max_y": rows.map(\.maxY).max() ?? -1,
            "rows_nonoverlapping": nonoverlap, "rows_within_native_frame": within,
            "measurements": measurements, "reservations": reservations, "admitted": admitted,
            "unavailable": failure]
        if let document { facts["document_bounds"] = rect(document.bounds) }
        if let converted { facts["converted_tv_frame"] = rect(converted) }
        if let data = try? JSONSerialization.data(withJSONObject: facts, options: [.sortedKeys]) {
            FileHandle.standardError.write(Data("HISTORY_VIEWPORT_GEOMETRY ".utf8) + data + Data("\n".utf8))
        } else {
            FileHandle.standardError.write(Data("HISTORY_VIEWPORT_GEOMETRY_ENCODING_INVALID\n".utf8))
        }
    }

    func testOnlyOwnedAdmittedNotificationMeasuresRowsAndDoesNotRecurse() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        tv.setFrameSize(NSSize(width: 400, height: 1000))
        scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
        let handle = Native()
        var measurements = 0, reservations = 0, admitted = 0
        let ids = (0..<60).map(id), geometry = rows(0..<60)
        let diagnosticSite = #function
        var diagnosticRequestRecorded = false, diagnosticFailureRecorded = false
        var callbacks = Native.Callbacks()
        callbacks.reserveIntent = { _ in
            if !diagnosticRequestRecorded {
                diagnosticRequestRecorded = true
                self.diagnosticGeometry(diagnosticSite, stage: "first_reserve_entry", scroll: scroll,
                    tv: tv, rows: geometry, measurements: measurements, reservations: reservations,
                    admitted: admitted)
            }
            reservations += 1; return true
        }
        callbacks.unavailable = { failure in
            if !diagnosticFailureRecorded {
                diagnosticFailureRecorded = true
                self.diagnosticGeometry(diagnosticSite, stage: "first_actual_unavailable", scroll: scroll,
                    tv: tv, rows: geometry, measurements: measurements, reservations: reservations,
                    admitted: admitted, failure: String(describing: failure))
            }
        }
        callbacks.admitted = { _, value in
            admitted += 1
            XCTAssertEqual(value.evidence.currentIDs, ids)
        }
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        handle.connect(tv, rowsNow: { measurements += 1; return geometry },
                       idsNow: { ids }, selectionIDsNow: { [] })
        let first = try handle.willReplace(nextIDs: ids, nextPublication: 0)
        handle.didReplace(first, publication: 0)
        XCTAssertEqual(measurements, 0, "Mount/initial publication cannot enumerate row geometry.")
        let other = NSScrollView()
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: other)
        XCTAssertEqual(reservations, 0)
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
        XCTAssertEqual(reservations, 1)
        XCTAssertEqual(admitted, 1)
        XCTAssertEqual(measurements, 1)
        handle.finishIntent()
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
        XCTAssertEqual(reservations, 1, "A completed page while still at the same threshold must not drain another.")
        XCTAssertEqual(measurements, 1)
        handle.disconnect(tv)
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
        XCTAssertEqual(reservations, 1, "Dismantle removes only this handle's observer.")
    }

    func testActualNativeFrameContainmentRefusesShortDocumentAndAdmitsExplicitSizedFixture() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
        let ids = (0..<60).map(id), geometry = rows(0..<60)
        let handle = Native()
        handle.activate(presentation: presentation, browsing: false,
                        isPresented: { true }, callbacks: .init())
        handle.connect(tv, rowsNow: { geometry }, idsNow: { ids }, selectionIDsNow: { [] })
        defer { handle.disconnect(tv) }
        handle.didReplace(try handle.willReplace(nextIDs: ids, nextPublication: 0), publication: 0)

        // Explicit same-view opposite: do not assume any implicit SDK sizing behavior.
        tv.setFrameSize(NSSize(width: 400, height: 300))
        let document = try XCTUnwrap(scroll.documentView)
        XCTAssertTrue(document === tv)
        XCTAssertTrue(tv.enclosingScrollView === scroll)
        let shortFrame = tv.convert(tv.bounds, to: document)
        XCTAssertEqual(shortFrame, NSRect(x: 0, y: 0, width: 400, height: 300))
        XCTAssertEqual(scroll.contentView.bounds, NSRect(x: 0, y: 0, width: 400, height: 300))
        XCTAssertFalse(geometry.allSatisfy {
            $0.minY >= Double(shortFrame.minY) && $0.maxY <= Double(shortFrame.maxY)
        })
        XCTAssertThrowsError(try handle.snapshotForAdoption()) { error in
            XCTAssertEqual(error as? Native.Failure, .geometry)
        }

        tv.setFrameSize(NSSize(width: 400, height: 1000))
        let longFrame = tv.convert(tv.bounds, to: document)
        XCTAssertEqual(longFrame, NSRect(x: 0, y: 0, width: 400, height: 1000))
        XCTAssertEqual(scroll.contentView.bounds, NSRect(x: 0, y: 0, width: 400, height: 300))
        XCTAssertTrue(geometry.allSatisfy {
            $0.minY >= Double(longFrame.minY) && $0.maxY <= Double(longFrame.maxY)
        })
        let admitted = try handle.snapshotForAdoption()
        XCTAssertEqual(admitted.evidence.currentIDs, ids)
        XCTAssertEqual(admitted.evidence.anchorID, id(0))
        XCTAssertEqual(admitted.evidence.visibleIDs, Set((0..<30).map(id)))
        XCTAssertTrue(admitted.evidence.coverageComplete)
    }

    func testNonadmittedIntentNeverEnumeratesTextKitRows() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        let handle = Native()
        var measurements = 0, reservations = 0
        var callbacks = Native.Callbacks()
        callbacks.reserveIntent = { _ in reservations += 1; return false }
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        handle.connect(tv, rowsNow: { measurements += 1; return self.rows(0..<60) },
                       idsNow: { (0..<60).map(self.id) }, selectionIDsNow: { [] })
        let initial = try handle.willReplace(nextIDs: (0..<60).map(id), nextPublication: 0)
        handle.didReplace(initial, publication: 0)
        handle.requestOlder()
        XCTAssertEqual(reservations, 1)
        XCTAssertEqual(measurements, 0)
        handle.requestNewer()
        XCTAssertEqual(reservations, 2, "Refused explicit newer intent uses the same reservation path.")
        XCTAssertEqual(measurements, 0, "A refused newer intent cannot enumerate TextKit rows.")
        handle.disconnect(tv)
    }

    func testExplicitNewerUsesOwnedIntentReservationAndSnapshotWithoutReentry() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        tv.setFrameSize(NSSize(width: 400, height: 1000))
        scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
        let handle = Native(), ids = (0..<60).map(id), geometry = rows(0..<60)
        var measurements = 0, reservations = 0, directions: [String] = []
        var admittedTokens: [Token] = []
        let diagnosticSite = #function
        var diagnosticRequestRecorded = false, diagnosticFailureRecorded = false
        var callbacks = Native.Callbacks()
        callbacks.reserveIntent = { _ in
            if !diagnosticRequestRecorded {
                diagnosticRequestRecorded = true
                self.diagnosticGeometry(diagnosticSite, stage: "first_reserve_entry", scroll: scroll,
                    tv: tv, rows: geometry, measurements: measurements, reservations: reservations,
                    admitted: admittedTokens.count)
            }
            reservations += 1; return true
        }
        callbacks.unavailable = { failure in
            if !diagnosticFailureRecorded {
                diagnosticFailureRecorded = true
                self.diagnosticGeometry(diagnosticSite, stage: "first_actual_unavailable", scroll: scroll,
                    tv: tv, rows: geometry, measurements: measurements, reservations: reservations,
                    admitted: admittedTokens.count, failure: String(describing: failure))
            }
        }
        callbacks.admitted = { direction, frame in
            switch direction { case .older: directions.append("older"); case .newer: directions.append("newer") }
            admittedTokens.append(frame.evidence.token)
            XCTAssertEqual(frame.evidence.currentIDs, ids)
        }
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        handle.connect(tv, rowsNow: { measurements += 1; return geometry },
                       idsNow: { ids }, selectionIDsNow: { [] })
        handle.didReplace(try handle.willReplace(nextIDs: ids, nextPublication: 0), publication: 0)
        let before = try XCTUnwrap(handle.currentToken)
        handle.requestNewer()
        XCTAssertEqual(directions, ["newer"])
        XCTAssertEqual(reservations, 1)
        XCTAssertEqual(measurements, 1)
        let newer = try XCTUnwrap(admittedTokens.first)
        XCTAssertEqual(newer.presentation, before.presentation)
        XCTAssertEqual(newer.publication, before.publication)
        XCTAssertEqual(newer.interaction, before.interaction + 1)
        handle.requestNewer()
        handle.requestOlder()
        XCTAssertEqual(handle.currentToken, newer, "An owned reservation blocks both directions before new user intent.")
        XCTAssertEqual(reservations, 1)
        XCTAssertEqual(measurements, 1)
        handle.finishIntent()
        handle.requestOlder()
        XCTAssertEqual(directions, ["newer", "older"])
        XCTAssertEqual(reservations, 2)
        XCTAssertEqual(measurements, 2)
        XCTAssertEqual(admittedTokens.last?.interaction, newer.interaction + 1)
        handle.finishIntent()
        handle.disconnect(tv)
    }

    func testPublicationMaySkipRetiredSerialButUserMotionVetoesItsOldSnapshot() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        tv.setFrameSize(NSSize(width: 400, height: 1000))
        scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
        let ids = (0..<60).map(id), geometry = rows(0..<60)
        let handle = Native()
        handle.activate(presentation: presentation, browsing: false,
                        isPresented: { true }, callbacks: .init())
        handle.connect(tv, rowsNow: { geometry }, idsNow: { ids }, selectionIDsNow: { [] })
        handle.didReplace(try handle.willReplace(nextIDs: ids, nextPublication: 0), publication: 0)
        diagnosticGeometry(#function, stage: "before_direct_snapshot", scroll: scroll,
            tv: tv, rows: geometry, measurements: 0, reservations: 0, admitted: 0)
        let snapshot = try handle.snapshotForAdoption()
        // Controller's monotonic sequence can skip refused target serials.
        XCTAssertNoThrow(try handle.preparePublication(snapshot, nextIDs: ids, nextPublication: 9))
        XCTAssertNotNil(try handle.willReplace(nextIDs: ids, nextPublication: 9))
        NotificationCenter.default.post(name: NSScrollView.didLiveScrollNotification, object: scroll)
        XCTAssertThrowsError(try handle.willReplace(nextIDs: ids, nextPublication: 9)) { error in
            XCTAssertEqual(error as? Native.Failure, .staleSnapshot)
        }
        XCTAssertEqual(handle.currentToken?.publication, 0,
                       "Pre-swap rejection never promotes the target native publication.")
        handle.disconnect(tv)
    }

    func testSourceRevisionAndFlagsInvalidateBothProductionKeys() {
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System", agentName: "Codex")
        var original = CommandemChat.ChatMessage(role: "history_activity", text: "same", historical: true)
        original.sourceID = "source-a"
        original.recordRevision = "revision-a"
        original.historyPartial = true
        original.historyActivityKind = "tool_call"
        original.toolInput = "AAAA"
        var changed = original
        changed.recordRevision = "revision-b"
        changed.toolInput = "BBBB"
        XCTAssertEqual(original.id, changed.id)
        XCTAssertEqual(original.text.count, changed.text.count)
        XCTAssertEqual(original.toolInput.count, changed.toolInput.count)
        XCTAssertNotEqual(TranscriptDoc.docKey([original], style: style, newMarker: nil),
                          TranscriptDoc.docKey([changed], style: style, newMarker: nil))
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(original, style: style),
                          TranscriptDoc.fragmentKey(changed, style: style))
        var errorFlag = original
        errorFlag.historyReportedError = true
        XCTAssertNotEqual(TranscriptDoc.docKey([original], style: style, newMarker: nil),
                          TranscriptDoc.docKey([errorFlag], style: style, newMarker: nil))
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(original, style: style),
                          TranscriptDoc.fragmentKey(errorFlag, style: style))
    }

    func testAbsentLegacySeamAllowsOnlyWhileCurrentHandleStaysAbsent() {
        XCTAssertTrue(Native.legacyDeliveryAllowed(captured: nil, current: nil, lease: nil))
        let first = Native(), second = Native()
        first.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: .init())
        let lease = first.legacyDeliveryLease()
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: nil, current: first, lease: nil))
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: first, current: nil, lease: lease))
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: first, current: second, lease: lease))
    }

    func testUnchangedLegacyLeasePermitsButHistoryTakeoverRefuses() throws {
        let handle = Native()
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: .init())
        let lease = try XCTUnwrap(handle.legacyDeliveryLease())
        XCTAssertTrue(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: lease))
        handle.activate(presentation: presentation, browsing: true, isPresented: { true }, callbacks: .init())
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: lease))
    }

    func testNavigationUserMotionAndDeactivateReactivateVetoLegacyLease() throws {
        let handle = Native()
        var presented = true
        handle.activate(presentation: presentation, browsing: false, isPresented: { presented }, callbacks: .init())
        let original = try XCTUnwrap(handle.legacyDeliveryLease())
        handle.invalidateNavigation()
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: original))
        let beforeUserIntent = try XCTUnwrap(handle.legacyDeliveryLease())
        handle.requestOlder() // explicit owner intent; admission refuses before geometry
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: beforeUserIntent))
        let beforeDeactivate = try XCTUnwrap(handle.legacyDeliveryLease())
        handle.deactivate()
        handle.activate(presentation: presentation, browsing: false, isPresented: { presented }, callbacks: .init())
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: beforeDeactivate))
        let scoped = try XCTUnwrap(handle.legacyDeliveryLease())
        presented = false
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: scoped))
    }

    func testRestoreSerialPublicationAndDisconnectEachVetoLegacyDelivery() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        scroll.documentView = tv
        let handle = Native(), ids = (0..<60).map(id)
        handle.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: .init())
        handle.connect(tv, rowsNow: { self.rows(0..<60) }, idsNow: { ids }, selectionIDsNow: { [] })
        handle.didReplace(try handle.willReplace(nextIDs: ids, nextPublication: 0), publication: 0)
        let beforeSerial = try XCTUnwrap(handle.legacyDeliveryLease())
        let mutation = try handle.willReplace(nextIDs: ids, nextPublication: 1)
        XCTAssertEqual(handle.currentToken?.publication, 0, "No storage commit/publication yet.")
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: beforeSerial),
                       "The restore serial alone must veto a queued old pass.")
        let beforePublication = try XCTUnwrap(handle.legacyDeliveryLease())
        handle.didReplace(mutation, publication: 1)
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: beforePublication))
        let beforeDisconnect = try XCTUnwrap(handle.legacyDeliveryLease())
        handle.disconnect(tv)
        XCTAssertFalse(Native.legacyDeliveryAllowed(captured: handle, current: handle, lease: beforeDisconnect))
    }
}
